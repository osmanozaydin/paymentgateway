// Package paytr, PayTR ödeme kuruluşu bağdaştırıcısıdır (Direkt API).
//
// İmza (paytr_token): base64(HMAC-SHA256(alanlar + merchant_salt, merchant_key)).
// 3D (3D Pay): kart bilgisi müşterinin tarayıcısından https://www.paytr.com/odeme adresine POST edilir; PayTR 3D'yi ve
// tahsilatı kendisi tamamlar, müşteriyi merchant_ok_url / merchant_fail_url'e yönlendirir. Tarayıcı dönüşü imzasız olduğundan
// sonuç her zaman PayTR durum sorgusuyla (ya da imzalı "Bildirim URL" çağrısıyla) doğrulanır.
package paytr

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "paytr", Name: "PayTR", Group: vpos.GroupPSP, Family: "paytr", Description: "PayTR ödeme kuruluşu (Direkt API)",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantId", Label: "Mağaza No (merchant_id)", Required: true},
			{Key: "merchantKey", Label: "Mağaza Parola (merchant_key)", Secret: true, Required: true, Type: "password"},
			{Key: "merchantSalt", Label: "Mağaza Gizli Anahtar (merchant_salt)", Secret: true, Required: true, Type: "password"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"PayTR mağaza paneli → Ayarlar → Bildirim URL alanına https://api.paymentgateway.com.tr/v1/notify/paytr adresini girin.",
			"3D'siz (non_3d / sync_mode) satış için PayTR'den ayrıca yetki almanız gerekir.",
			"Ön provizyon ve puan işlemleri desteklenmez; iptal, tam tutar iadesi olarak yapılır.",
		},
		DocsURL: "https://dev.paytr.com", ThreeDModels: []string{"3d_pay"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#1a4db3",
	}
}

// ConfirmsAsync: tahsilat 3D sırasında PayTR'de tamamlanır.
func (a *Adapter) ConfirmsAsync() bool { return true }

const baseURL = "https://www.paytr.com"

var currencies = map[vpos.Currency]string{vpos.TRY: "TL", vpos.USD: "USD", vpos.EUR: "EUR", vpos.GBP: "GBP"}

type creds struct{ id, key, salt string }

func credsOf(env *vpos.Env) (creds, error) {
	var c creds
	var err error
	if c.id, err = env.Creds.Req("merchantId"); err != nil {
		return c, err
	}
	if c.key, err = env.Creds.Req("merchantKey"); err != nil {
		return c, err
	}
	c.salt, err = env.Creds.Req("merchantSalt")
	return c, err
}

// Token paytr_token: base64(HMAC-SHA256(parçalar + salt, key)).
func Token(key, salt string, parts ...string) string {
	return vpos.HMACSHA256B64(key, strings.Join(parts, "")+salt)
}

// NotifyHash bildirim imzası: base64(HMAC-SHA256(merchant_oid + salt + status + total_amount, key)).
func NotifyHash(key, salt string, form map[string]string) string {
	return vpos.HMACSHA256B64(key, form["merchant_oid"]+salt+form["status"]+form["total_amount"])
}

func testMode(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "1"
	}
	return "0"
}

func installment(n int) string {
	if n > 1 {
		return strconv.Itoa(n)
	}
	return "0"
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// basket PayTR Direkt API sepet biçimi: htmlentities(JSON [[ad, fiyat, adet]]).
func basket(req *vpos.PaymentRequest) string {
	b, _ := json.Marshal([][]any{{nz(vpos.ASCIIFold(req.Description), "Odeme"), vpos.Decimal(req.Amount), 1}})
	return html.EscapeString(string(b))
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.IsPreauth():
		return &vpos.ConfigError{Msg: "PayTR ön provizyonu desteklemiyor"}
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "PayTR puanla ödemeyi desteklemiyor"}
	case currencies[req.Currency] == "":
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

// directFields Direkt API ödeme alanları ve imzası.
func directFields(env *vpos.Env, c creds, req *vpos.PaymentRequest, non3D bool) map[string]string {
	n3 := "0"
	if non3D {
		n3 = "1"
	}
	f := map[string]string{
		"merchant_id": c.id, "user_ip": nz(req.Customer.IP, "127.0.0.1"), "merchant_oid": req.OrderID, "email": nz(vpos.ASCIIFold(req.Customer.Email), "musteri@example.com"),
		"payment_amount": vpos.Decimal(req.Amount), "payment_type": "card", "installment_count": installment(req.Installment), "currency": currencies[req.Currency],
		"test_mode": testMode(env), "non_3d": n3, "client_lang": "tr", "user_basket": basket(req),
		"user_name": nz(vpos.ASCIIFold(nz(req.Customer.Name, req.Card.Holder)), "Musteri"), "user_address": "Adres belirtilmedi",
		"user_phone": nz(vpos.DigitsOnly(req.Customer.Phone), "05000000000"),
		"cc_owner": nz(vpos.ASCIIFold(req.Card.Holder), "KART SAHIBI"), "card_number": req.Card.Number, "expiry_month": req.Card.MM(), "expiry_year": req.Card.YY(), "cvv": req.Card.CVV,
	}
	f["paytr_token"] = Token(c.key, c.salt, f["merchant_id"], f["user_ip"], f["merchant_oid"], f["email"], f["payment_amount"], f["payment_type"],
		f["installment_count"], f["currency"], f["test_mode"], f["non_3d"])
	return f
}

func (a *Adapter) post(ctx context.Context, env *vpos.Env, path string, form map[string]string) (map[string]any, error) {
	v := url.Values{}
	for k, val := range form {
		v.Set(k, val)
	}
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: baseURL + path, Body: []byte(v.Encode()), Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("PayTR HTTP %d", res.Status)
	}
	return vpos.ParseJSON(res.Body)
}

// Sale 3D'siz senkron satış (sync_mode=1; PayTR yetkisi gerekir).
func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	f := directFields(env, c, req, true)
	f["sync_mode"] = "1"
	m, err := a.post(ctx, env, "/odeme", f)
	if err != nil {
		return vpos.FromError(err)
	}
	r := vpos.TxResult{Code: nz(vpos.JStr(m, "failed_reason_code"), vpos.JStr(m, "status")), Message: nz(vpos.JStr(m, "failed_reason_msg"), vpos.JStr(m, "msg")),
		OrderID: req.OrderID, Installment: req.Installment, Refs: map[string]string{}, Raw: vpos.Redact(m)}
	switch vpos.JStr(m, "status") {
	case "success":
		return vpos.Approved(r)
	case "wait_callback":
		r.Status, r.Pending = vpos.StatusPending, true
		return &r
	case "failed":
		return vpos.Declined(nz(r.Message, "İşlem reddedildi"), r.Code, r)
	}
	// "error": istek/yetki hatası (ör. sync_mode yetkisi yok) — para çekilmemiştir.
	return vpos.Failure(vpos.ErrConfig, nz(vpos.JStr(m, "reason"), nz(r.Message, "PayTR isteği reddetti")), nz(r.Code, "PAYTR_ERROR"), r)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	f := directFields(env, c, &req.PaymentRequest, false)
	f["merchant_ok_url"] = withQuery(req.CallbackURL, "r=ok")
	f["merchant_fail_url"] = withQuery(req.CallbackURL, "r=fail")
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: baseURL + "/odeme", Method: "POST", Fields: f}, State: map[string]string{}}, nil
}

func withQuery(u, q string) string {
	if strings.Contains(u, "?") {
		return u + "&" + q
	}
	return u + "?" + q
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, _ map[string]string) *vpos.TxResult {
	if cb["r"] == "fail" {
		return vpos.Failure(vpos.Err3DSFailed, nz(cb["fail_message"], "Ödeme PayTR'de tamamlanamadı"), "PAYTR_FAIL", vpos.TxResult{Raw: vpos.RedactStrings(cb)})
	}
	// Başarılı dönüş imzasızdır: sonuç PayTR'de sorgulanarak doğrulanır.
	sr := a.Search(ctx, env, &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: req.OrderID, Currency: req.Currency, OriginalAmount: req.Amount}})
	if sr.Found && sr.State == vpos.SearchApproved {
		if sr.Amount > 0 && sr.Amount != req.Amount {
			return &vpos.TxResult{Status: vpos.StatusPending, Pending: true, Code: "AMOUNT_MISMATCH", Message: "PayTR'deki tutar ödeme tutarından farklı; manuel inceleme gerekli", Raw: sr.Raw}
		}
		return vpos.Approved(vpos.TxResult{AuthCode: sr.AuthCode, OrderID: req.OrderID, Installment: req.Installment, Message: "PayTR sorgusu ile doğrulandı", Refs: map[string]string{}, Raw: sr.Raw})
	}
	// Henüz görünmüyor: PayTR sonucu bildirimle iletir; ödeme "pending" kalır ve mutabakatla kesinleşir.
	return &vpos.TxResult{Status: vpos.StatusPending, Pending: true, Code: "VERIFYING", Message: "Ödeme sonucu PayTR'den bekleniyor", Raw: sr.Raw}
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	amt := vpos.Decimal(req.Amount)
	m, err := a.post(ctx, env, "/odeme/iade", map[string]string{"merchant_id": c.id, "merchant_oid": req.OrderID, "return_amount": amt,
		"paytr_token": Token(c.key, c.salt, c.id, req.OrderID, amt)})
	if err != nil {
		return vpos.FromError(err)
	}
	r := vpos.TxResult{Code: vpos.JStr(m, "err_no"), Message: vpos.JStr(m, "err_msg"), RRN: vpos.JStr(m, "reference_no"), Raw: vpos.Redact(m)}
	if vpos.JStr(m, "status") == "success" {
		return vpos.Approved(r)
	}
	return vpos.Declined(nz(r.Message, "İade reddedildi"), nz(r.Code, vpos.JStr(m, "status")), r)
}

// Cancel PayTR'de ayrı iptal servisi yoktur: tam tutar iadesi yapılır (aynı gün içinde iptal olarak işlenir).
func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.Refund(ctx, env, &vpos.RefundRequest{FollowUp: req.FollowUp, Amount: req.OriginalAmount})
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	c, err := credsOf(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	m, err := a.post(ctx, env, "/odeme/durum-sorgu", map[string]string{"merchant_id": c.id, "merchant_oid": req.OrderID, "paytr_token": Token(c.key, c.salt, c.id, req.OrderID)})
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	// "status" sorgunun başarısıdır; ödeme bilgisi dönmüşse ödeme tamamlanmıştır.
	if vpos.JStr(m, "status") != "success" {
		sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: vpos.JStr(m, "err_no"), Message: vpos.JStr(m, "err_msg"), Raw: vpos.Redact(m)}
		if vpos.LooksLikeAuthError(sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	total := vpos.ParseMinor(vpos.JStr(m, "payment_total"))
	amount := vpos.ParseMinor(vpos.JStr(m, "payment_amount"))
	if total <= 0 && vpos.JStr(m, "auth_code") == "" {
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Message: "Tamamlanmış ödeme bulunamadı", Raw: vpos.Redact(m)}
	}
	var refunded int64
	if arr, ok := m["returns"].([]any); ok {
		for _, e := range arr {
			if r, ok := e.(map[string]any); ok {
				refunded += vpos.ParseMinor(nz(vpos.JStr(r, "return_amount"), vpos.JStr(r, "refund_amount")))
			}
		}
	}
	sr := &vpos.SearchResult{Found: true, State: vpos.SearchApproved, Amount: amount, Refunded: refunded, AuthCode: vpos.JStr(m, "auth_code"), Raw: vpos.Redact(m)}
	switch {
	case refunded > 0 && refunded >= amount:
		sr.State = vpos.SearchRefunded
	case refunded > 0:
		sr.State = vpos.SearchPartiallyRefunded
	}
	return sr
}

// ---- Bildirim URL ----

func (a *Adapter) NotifyOrderID(form map[string]string) string { return form["merchant_oid"] }
func (a *Adapter) NotifyReply() string                         { return "OK" }

func (a *Adapter) VerifyNotify(env *vpos.Env, form map[string]string) (*vpos.NotifyResult, bool) {
	c, err := credsOf(env)
	if err != nil || form["hash"] == "" {
		return nil, false
	}
	if !vpos.SafeEqual(NotifyHash(c.key, c.salt, form), form["hash"]) {
		return nil, false
	}
	return &vpos.NotifyResult{
		OrderID: form["merchant_oid"], Approved: form["status"] == "success", Amount: vpos.ParseMinorInt(form["total_amount"]),
		Code: form["failed_reason_code"], Message: form["failed_reason_msg"], Raw: vpos.RedactStrings(form),
	}, true
}
