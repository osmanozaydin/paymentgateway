// Package moka, Moka United (Moka Ödeme ve Elektronik Para A.Ş.) sanal POS bağdaştırıcısıdır (JSON API).
//
// Kimlik doğrulama her isteğin gövdesindeki PaymentDealerAuthentication nesnesiyle yapılır:
// CheckKey = hex(SHA256(DealerCode + "MK" + Username + "PD" + Password)).
// 3D (3D Pay): DoDirectPaymentThreeD bir 3D adresi (Data.Url) ve CodeForHash döndürür → müşteri yönlendirilir →
// Moka tahsilatı tamamlayıp RedirectUrl'e hashValue, resultCode, resultMessage, trxCode, OtherTrxCode ile POST eder.
// hashValue = SHA256(UPPER(CodeForHash) + "T") başarı, SHA256(UPPER(CodeForHash) + "F") başarısızlık.
//
// Kaynak: https://developer.mokaunited.com
package moka

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "moka", Name: "Moka United", Group: vpos.GroupPSP, Family: "moka", Description: "Moka United (Moka Ödeme ve Elektronik Para) sanal POS",
		CredentialFields: []vpos.CredentialField{
			{Key: "dealerCode", Label: "Bayi kodu (DealerCode)", Required: true, Placeholder: "1731"},
			{Key: "username", Label: "API kullanıcı adı (Username)", Required: true},
			{Key: "password", Label: "API şifresi (Password)", Secret: true, Required: true, Type: "password"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"İptal yalnızca işlem günü saat 22:00'ye kadar yapılabilir; sonrasında iade kullanılır.",
			"İade, Moka'da iade talebi olarak açılır ve Moka tarafından işlenir.",
			"Yabancı para birimlerinde taksit yapılamaz.",
			"Puan işlemleri desteklenmez.",
		},
		DocsURL: "https://developer.mokaunited.com", ThreeDModels: []string{"3d_pay"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#00a0df",
	}
}

// ConfirmsAsync: 3D ile tahsilat Moka'da tamamlanır; sonuç dönmezse işlem sorguyla kesinleştirilir.
func (a *Adapter) ConfirmsAsync() bool { return true }

func baseURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://service.refmokaunited.com/PaymentDealer/"
	}
	return "https://service.mokaunited.com/PaymentDealer/"
}

type creds struct{ dealer, user, pass string }

func credsOf(env *vpos.Env) (creds, error) {
	var c creds
	var err error
	if c.dealer, err = env.Creds.Req("dealerCode"); err != nil {
		return c, err
	}
	if c.user, err = env.Creds.Req("username"); err != nil {
		return c, err
	}
	c.pass, err = env.Creds.Req("password")
	return c, err
}

// CheckKey kimlik doğrulama özeti.
func CheckKey(dealer, user, pass string) string {
	return vpos.SHA256Hex(dealer + "MK" + user + "PD" + pass)
}

// CallbackHash 3D dönüşündeki hashValue'nun beklenen değeri (ok=true başarı, false başarısızlık).
func CallbackHash(codeForHash string, ok bool) string {
	s := "F"
	if ok {
		s = "T"
	}
	return vpos.SHA256Hex(strings.ToUpper(codeForHash) + s)
}

func (c creds) auth() map[string]any {
	return map[string]any{"DealerCode": c.dealer, "Username": c.user, "Password": c.pass, "CheckKey": CheckKey(c.dealer, c.user, c.pass)}
}

var currencies = map[vpos.Currency]string{vpos.TRY: "TL", vpos.USD: "USD", vpos.EUR: "EUR", vpos.GBP: "GBP"}

// amount Moka tutarı ondalık sayıdır (27.50).
func amount(minor int64) json.Number { return json.Number(vpos.Decimal(minor)) }

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, op string, c creds, req map[string]any) (map[string]any, error) {
	raw, _ := json.Marshal(map[string]any{"PaymentDealerAuthentication": c.auth(), "PaymentDealerRequest": req})
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: baseURL(env) + op, Body: raw, Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("Moka HTTP %d", res.Status)
	}
	return vpos.ParseJSON(res.Body)
}

// serviceError üst seviye ResultCode "Success" değilse (istek bankaya ulaşmadan reddedildi) bir sonuç döndürür.
func serviceError(m map[string]any) *vpos.TxResult {
	rc := vpos.JStr(m, "ResultCode")
	if rc == "Success" {
		return nil
	}
	r := vpos.TxResult{Code: nz(rc, "MOKA_ERROR"), Raw: vpos.Redact(m)}
	msg := nz(vpos.JStr(m, "ResultMessage"), rc)
	switch {
	case rc == "EX":
		// Moka tarafında beklenmeyen hata: işlem gerçekleşmiş olabilir, sorgulanmalı.
		f := vpos.Failure(vpos.ErrTechnical, nz(vpos.JStr(m, "Exception"), "Moka servis hatası"), "EX", r)
		f.Retryable, f.Ambiguous = false, true
		return f
	case strings.Contains(rc, "Authentication") || strings.Contains(rc, "InvalidAccount") || strings.Contains(rc, "CheckKey"):
		return vpos.Failure(vpos.ErrConfig, "Moka kimlik bilgileri hatalı: "+msg, rc, r)
	default:
		return vpos.Failure(vpos.ErrInvalidRequest, "Moka isteği reddetti: "+msg, rc, r)
	}
}

func installment(n int) int {
	if n > 1 {
		return n
	}
	return 1
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Moka puanla ödemeyi desteklemiyor"}
	case currencies[req.Currency] == "":
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment > 1 && req.Currency != vpos.TRY:
		return &vpos.ConfigError{Msg: "Moka'da yabancı para biriminde taksit yapılamaz"}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func paymentBody(req *vpos.PaymentRequest) map[string]any {
	preauth := 0
	if req.IsPreauth() {
		preauth = 1
	}
	return map[string]any{
		"CardHolderFullName": nz(vpos.ASCIIFold(req.Card.Holder), "KART SAHIBI"), "CardNumber": req.Card.Number,
		"ExpMonth": req.Card.MM(), "ExpYear": req.Card.ExpYear, "CvcNumber": req.Card.CVV,
		"Amount": amount(req.Amount), "Currency": currencies[req.Currency], "InstallmentNumber": installment(req.Installment),
		"ClientIP": nz(req.Customer.IP, "127.0.0.1"), "OtherTrxCode": req.OrderID, "IsPreAuth": preauth, "IsPoolPayment": 0,
		"Software": "PaymentGateway", "Description": vpos.ASCIIFold(req.Description),
	}
}

func refsOf(kind, vposOrderID string) map[string]string {
	return map[string]string{"kind": kind, "virtualPosOrderId": vposOrderID}
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, "DoDirectPayment", c, paymentBody(req))
	if err != nil {
		return vpos.FromError(err)
	}
	if f := serviceError(m); f != nil {
		return f
	}
	d := vpos.JMap(m, "Data")
	r := vpos.TxResult{Code: vpos.JStr(d, "ResultCode"), Message: vpos.JStr(d, "ResultMessage"), OrderID: req.OrderID,
		ProviderTxID: vpos.JStr(d, "VirtualPosOrderId"), Installment: req.Installment, Refs: refsOf(req.Kind, vpos.JStr(d, "VirtualPosOrderId")), Raw: vpos.Redact(m)}
	if vpos.JStr(d, "IsSuccessful") == "true" {
		r.Code = nz(r.Code, "00")
		return vpos.Approved(r)
	}
	return vpos.Declined(nz(r.Message, "İşlem reddedildi"), nz(r.Code, "DECLINED"), r)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	body := paymentBody(&req.PaymentRequest)
	body["ReturnHash"], body["RedirectUrl"], body["RedirectType"] = 1, req.CallbackURL, 0
	m, err := a.call(ctx, env, "DoDirectPaymentThreeD", c, body)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if f := serviceError(m); f != nil {
		return nil, f
	}
	d := vpos.JMap(m, "Data")
	u, code := vpos.JStr(d, "Url"), vpos.JStr(d, "CodeForHash")
	if u == "" || code == "" {
		return nil, vpos.Failure(vpos.ErrConfig, "Moka 3D oturumu açılamadı", "NO_3D_URL", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	return &vpos.ThreeDSBegin{
		Init:  vpos.ThreeDSInit{Kind: vpos.ThreeDSRedirect, URL: u},
		State: map[string]string{"codeForHash": code, "kind": req.Kind},
	}, nil
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	raw := vpos.RedactStrings(cb)
	if cb["OtherTrxCode"] != "" && cb["OtherTrxCode"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	code := state["codeForHash"]
	h := cb["hashValue"]
	switch {
	case code != "" && h != "" && vpos.SafeEqualFold(h, CallbackHash(code, true)):
		return vpos.Approved(vpos.TxResult{Code: "00", Message: cb["resultMessage"], OrderID: req.OrderID, ProviderTxID: cb["trxCode"],
			Installment: req.Installment, Refs: refsOf(req.Kind, cb["trxCode"]), Raw: raw})
	case code != "" && h != "" && vpos.SafeEqualFold(h, CallbackHash(code, false)):
		msg := nz(cb["resultMessage"], "3D ödeme başarısız")
		if strings.Contains(strings.ToLower(cb["resultCode"]), "3d") || strings.Contains(strings.ToLower(msg), "3d") {
			return vpos.Failure(vpos.Err3DSFailed, msg, nz(cb["resultCode"], "3D_FAILED"), vpos.TxResult{Raw: raw})
		}
		return vpos.Declined(msg, nz(cb["resultCode"], "DECLINED"), vpos.TxResult{Raw: raw})
	}
	// İmza doğrulanamadı: dönüşe güvenmek yerine Moka'da sorgula.
	sr := a.Search(ctx, env, &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: req.OrderID, Currency: req.Currency, OriginalAmount: req.Amount}})
	if sr.Found && (sr.State == vpos.SearchApproved || sr.State == vpos.SearchPreauth) && sr.Amount == req.Amount {
		return vpos.Approved(vpos.TxResult{OrderID: req.OrderID, Installment: req.Installment, Message: "Moka sorgusu ile doğrulandı", Refs: refsOf(req.Kind, ""), Raw: sr.Raw})
	}
	return vpos.Failure(vpos.Err3DSFailed, "3D dönüş imzası geçersiz", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
}

// follow takip işlemlerinin ortak gövdesi: Moka sipariş no varsa onunla, yoksa bizim sipariş no (OtherTrxCode) ile.
func follow(f vpos.FollowUp) map[string]any {
	b := map[string]any{"OtherTrxCode": f.OrderID, "ClientIP": nz(f.CustomerIP, "127.0.0.1")}
	if id := f.Refs["virtualPosOrderId"]; id != "" {
		b["VirtualPosOrderId"] = id
	}
	return b
}

func (a *Adapter) op(ctx context.Context, env *vpos.Env, op string, body map[string]any, okMsg string) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, op, c, body)
	if err != nil {
		return vpos.FromError(err)
	}
	if f := serviceError(m); f != nil {
		if f.ErrorKind == vpos.ErrInvalidRequest {
			// Takip işleminde servis reddi (ör. tutar/işlem bulunamadı) para hareketi yaratmaz.
			return vpos.Declined(f.Message, f.Code, *f)
		}
		return f
	}
	d := vpos.JMap(m, "Data")
	r := vpos.TxResult{Code: vpos.JStr(d, "ResultCode"), Message: nz(vpos.JStr(d, "ResultMessage"), okMsg), ProviderTxID: vpos.JStr(d, "RefundRequestId"), Refs: map[string]string{}, Raw: vpos.Redact(m)}
	if vpos.JStr(d, "IsSuccessful") == "true" {
		return vpos.Approved(r)
	}
	return vpos.Declined(nz(vpos.JStr(d, "ResultMessage"), "İşlem reddedildi"), nz(r.Code, "DECLINED"), r)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	b := follow(req.FollowUp)
	b["Amount"] = amount(req.Amount)
	return a.op(ctx, env, "DoCapture", b, "Ön provizyon kapatıldı")
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	b := follow(req.FollowUp)
	b["VoidRefundReason"] = 2
	return a.op(ctx, env, "DoVoid", b, "İşlem iptal edildi")
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	b := follow(req.FollowUp)
	b["Amount"] = amount(req.Amount)
	return a.op(ctx, env, "DoCreateRefundRequest", b, "İade talebi oluşturuldu")
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	c, err := credsOf(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	body := map[string]any{"OtherTrxCode": req.OrderID}
	if id := req.Refs["virtualPosOrderId"]; id != "" {
		body["PaymentId"] = id
	}
	m, err := a.call(ctx, env, "GetDealerPaymentTrxDetailList", c, body)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	if f := serviceError(m); f != nil {
		sr := &vpos.SearchResult{State: vpos.SearchUnknown, Code: f.Code, Message: f.Message, Raw: vpos.Redact(m)}
		if f.ErrorKind == vpos.ErrConfig {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	d := vpos.JMap(m, "Data")
	pd := vpos.JMap(d, "PaymentDetail")
	if vpos.JStr(d, "IsSuccessful") != "true" || len(pd) == 0 {
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Message: vpos.JStr(d, "ResultMessage"), Raw: vpos.Redact(m)}
	}
	sr := &vpos.SearchResult{Found: true, Amount: vpos.ParseMinor(vpos.JStr(pd, "Amount")), Refunded: vpos.ParseMinor(vpos.JStr(pd, "RefAmount")), Raw: vpos.Redact(m)}
	// TrxStatus: 0 bekliyor, 1 başarılı, 2 başarısız. PaymentStatus: 0 bekliyor, 1 ön provizyon, 2 ödeme, 3 iptal, 4 tam iade.
	switch trx, ps := vpos.JStr(pd, "TrxStatus"), vpos.JStr(pd, "PaymentStatus"); {
	case trx == "2":
		sr.State = vpos.SearchDeclined
	case trx == "0" || ps == "0":
		sr.State = vpos.SearchPending
	case ps == "1":
		sr.State = vpos.SearchPreauth
	case ps == "2" && sr.Refunded > 0:
		sr.State = vpos.SearchPartiallyRefunded
	case ps == "2":
		sr.State = vpos.SearchApproved
	case ps == "3":
		sr.State = vpos.SearchCancelled
	case ps == "4":
		sr.State = vpos.SearchRefunded
	default:
		sr.State = vpos.SearchUnknown
	}
	return sr
}
