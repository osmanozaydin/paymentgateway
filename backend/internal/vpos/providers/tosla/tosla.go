// Package tosla, Tosla (AKÖde A.Ş.) sanal POS bağdaştırıcısıdır (JSON API).
//
// İstek imzası: base64(SHA512(apiPass + clientId + apiUser + rnd + timeSpan)); timeSpan Türkiye saatiyle "yyyyMMddHHmmss".
// 3D (3D Pay): threeDPayment ile oturum (ThreeDSessionId) açılır → kart bilgisi müşterinin tarayıcısından ProcessCardForm'a
// POST edilir → Tosla 3D'yi ve tahsilatı tamamlayıp callbackUrl'e imzalı sonuçla döner (Hash, HashParameters).
package tosla

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "tosla", Name: "Tosla", Group: vpos.GroupPSP, Family: "tosla", Description: "Tosla (AKÖde Elektronik Para) sanal POS",
		CredentialFields: []vpos.CredentialField{
			{Key: "clientId", Label: "Client ID", Required: true, Placeholder: "1000000494"},
			{Key: "apiUser", Label: "API Kullanıcı Adı", Required: true},
			{Key: "apiPass", Label: "API Şifresi", Secret: true, Required: true, Type: "password"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Ön provizyon yalnızca 3D ile yapılabilir.",
			"Puan işlemleri desteklenmez.",
		},
		DocsURL: "https://tosla.com/isim-icin", ThreeDModels: []string{"3d_pay"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#ff4f5a",
	}
}

// ConfirmsAsync: tahsilat 3D sırasında Tosla'da tamamlanır.
func (a *Adapter) ConfirmsAsync() bool { return true }

func baseURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://prepentegrasyon.tosla.com/api/Payment/"
	}
	return "https://entegrasyon.tosla.com/api/Payment/"
}

type creds struct{ clientID, apiUser, apiPass string }

func credsOf(env *vpos.Env) (creds, error) {
	var c creds
	var err error
	if c.clientID, err = env.Creds.Req("clientId"); err != nil {
		return c, err
	}
	if c.apiUser, err = env.Creds.Req("apiUser"); err != nil {
		return c, err
	}
	c.apiPass, err = env.Creds.Req("apiPass")
	return c, err
}

// Hash istek imzası.
func Hash(apiPass, clientID, apiUser, rnd, timeSpan string) string {
	return vpos.SHA512B64(apiPass + clientID + apiUser + rnd + timeSpan)
}

// CallbackHash 3D dönüş imzası: base64(SHA512(apiPass + HashParameters'ta sayılan alanların değerleri)).
func CallbackHash(c creds, cb map[string]string) string {
	data := map[string]string{}
	for k, v := range cb {
		data[k] = v
	}
	data["ClientId"], data["ApiUser"] = c.clientID, c.apiUser
	var b strings.Builder
	b.WriteString(c.apiPass)
	for _, p := range strings.Split(cb["HashParameters"], ",") {
		b.WriteString(data[strings.TrimSpace(p)])
	}
	return vpos.SHA512B64(b.String())
}

var istanbul = func() *time.Location {
	if l, err := time.LoadLocation("Europe/Istanbul"); err == nil {
		return l
	}
	return time.FixedZone("TRT", 3*3600)
}()

func (c creds) signed(env *vpos.Env, extra map[string]any) map[string]any {
	rnd := vpos.RandomAlnum(24)
	ts := time.Unix(0, env.NowUnixNano()).In(istanbul).Format("20060102150405")
	b := map[string]any{"clientId": c.clientID, "apiUser": c.apiUser, "rnd": rnd, "timeSpan": ts, "hash": Hash(c.apiPass, c.clientID, c.apiUser, rnd, ts)}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

var currencyNum = map[vpos.Currency]int{vpos.TRY: 949, vpos.USD: 840, vpos.EUR: 978, vpos.GBP: 826}

func installment(n int) int {
	if n > 1 {
		return n
	}
	return 0
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, op string, body map[string]any) (map[string]any, error) {
	raw, _ := json.Marshal(body)
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: baseURL(env) + op, Body: raw, Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("Tosla HTTP %d", res.Status)
	}
	return vpos.ParseJSON(res.Body)
}

func code(m map[string]any) int {
	n, err := strconv.Atoi(vpos.JStr(m, "Code"))
	if err != nil {
		return -1
	}
	return n
}

func txResult(m map[string]any) vpos.TxResult {
	return vpos.TxResult{
		Code: nz(vpos.JStr(m, "BankResponseCode"), vpos.JStr(m, "Code")), Message: nz(vpos.JStr(m, "BankResponseMessage"), vpos.JStr(m, "Message")),
		AuthCode: vpos.JStr(m, "AuthCode"), RRN: vpos.JStr(m, "HostReferenceNumber"), ProviderTxID: vpos.JStr(m, "TransactionId"), OrderID: vpos.JStr(m, "OrderId"),
		Refs: map[string]string{}, Raw: vpos.Redact(m),
	}
}

// opResult iptal/iade/kapama: API kodu 0 ise başarılı; banka kodu dönmüşse "00" olmalı.
func opResult(m map[string]any) *vpos.TxResult {
	r := txResult(m)
	bank := vpos.JStr(m, "BankResponseCode")
	if code(m) == 0 && (bank == "" || bank == "00") {
		return vpos.Approved(r)
	}
	return vpos.Declined(nz(r.Message, "İşlem reddedildi"), r.Code, r)
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Tosla puanla ödemeyi desteklemiyor"}
	case currencyNum[req.Currency] == 0:
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if req.IsPreauth() {
		return vpos.FromError(&vpos.ConfigError{Msg: "Tosla'da ön provizyon yalnızca 3D ile yapılabilir"})
	}
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, "Payment", c.signed(env, map[string]any{
		"orderId": req.OrderID, "amount": req.Amount, "currency": currencyNum[req.Currency], "installmentCount": installment(req.Installment),
		"cardHolderName": nz(vpos.ASCIIFold(req.Card.Holder), "KART SAHIBI"), "cardNo": req.Card.Number, "expireDate": req.Card.MM() + req.Card.YY(), "cvv": req.Card.CVV,
	}))
	if err != nil {
		return vpos.FromError(err)
	}
	r := txResult(m)
	r.Installment = req.Installment
	if vpos.JStr(m, "BankResponseCode") == "00" {
		return vpos.Approved(r)
	}
	if vpos.JStr(m, "BankResponseCode") == "" && code(m) != 0 {
		// Banka koduna ulaşılamadan reddedildi (yetki / kimlik bilgisi / istek hatası): para çekilmemiştir.
		return vpos.Failure(vpos.ErrConfig, nz(r.Message, "Tosla isteği reddetti"), nz(r.Code, "TOSLA_ERROR"), r)
	}
	return vpos.Declined(nz(r.Message, "İşlem reddedildi"), r.Code, r)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	op := "threeDPayment"
	if req.IsPreauth() {
		op = "threeDPreAuth"
	}
	m, err := a.call(ctx, env, op, c.signed(env, map[string]any{
		"callbackUrl": req.CallbackURL, "orderId": req.OrderID, "amount": req.Amount, "currency": currencyNum[req.Currency], "installmentCount": installment(req.Installment),
	}))
	if err != nil {
		return nil, vpos.FromError(err)
	}
	session := vpos.JStr(m, "ThreeDSessionId")
	if code(m) != 0 || session == "" {
		r := txResult(m)
		return nil, vpos.Failure(vpos.ErrConfig, nz(r.Message, "Tosla 3D oturumu açılamadı"), nz(r.Code, "NO_SESSION"), r)
	}
	return &vpos.ThreeDSBegin{
		Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: baseURL(env) + "ProcessCardForm", Method: "POST", Fields: map[string]string{
			"ThreeDSessionId": session, "CardHolderName": nz(vpos.ASCIIFold(req.Card.Holder), "KART SAHIBI"), "CardNo": req.Card.Number,
			"ExpireDate": req.Card.MM() + "/" + req.Card.YY(), "Cvv": req.Card.CVV,
		}},
		State: map[string]string{"session": session},
	}, nil
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, _ map[string]string) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if cb["OrderId"] != "" && cb["OrderId"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	status := cb["RequestStatus"]
	ok := cb["MdStatus"] == "1" && cb["BankResponseCode"] == "00" && (status == "1" || status == "5")
	if !ok {
		if cb["MdStatus"] != "1" {
			return vpos.Failure(vpos.Err3DSFailed, nz(cb["BankResponseMessage"], "3D doğrulama başarısız"), "MD_"+nz(cb["MdStatus"], "NA"), vpos.TxResult{Raw: raw})
		}
		return vpos.Declined(nz(cb["BankResponseMessage"], "İşlem reddedildi"), nz(cb["BankResponseCode"], "DECLINED"), vpos.TxResult{Raw: raw})
	}
	if cb["Hash"] == "" || cb["HashParameters"] == "" || !vpos.SafeEqual(CallbackHash(c, cb), cb["Hash"]) {
		// İmza doğrulanamadı: sonuca güvenmek yerine Tosla'da sorgula.
		sr := a.Search(ctx, env, &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: req.OrderID, Currency: req.Currency, OriginalAmount: req.Amount}})
		if sr.Found && (sr.State == vpos.SearchApproved || sr.State == vpos.SearchPreauth) && sr.Amount == req.Amount {
			return vpos.Approved(vpos.TxResult{AuthCode: sr.AuthCode, OrderID: req.OrderID, Installment: req.Installment, Message: "Tosla sorgusu ile doğrulandı", Refs: map[string]string{}, Raw: sr.Raw})
		}
		return vpos.Failure(vpos.Err3DSFailed, "3D dönüş imzası geçersiz", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
	}
	return vpos.Approved(vpos.TxResult{Code: "00", AuthCode: cb["AuthCode"], RRN: cb["HostReferenceNumber"], ProviderTxID: cb["TransactionId"], OrderID: req.OrderID,
		Installment: req.Installment, Refs: map[string]string{}, Raw: raw})
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, "postAuth", c.signed(env, map[string]any{"orderId": req.OrderID, "amount": req.Amount}))
	if err != nil {
		return vpos.FromError(err)
	}
	return opResult(m)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, "void", c.signed(env, map[string]any{"orderId": req.OrderID}))
	if err != nil {
		return vpos.FromError(err)
	}
	return opResult(m)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, "refund", c.signed(env, map[string]any{"orderId": req.OrderID, "amount": req.Amount}))
	if err != nil {
		return vpos.FromError(err)
	}
	return opResult(m)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	c, err := credsOf(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	m, err := a.call(ctx, env, "inquiry", c.signed(env, map[string]any{"orderId": req.OrderID}))
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	if code(m) != 0 {
		sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: vpos.JStr(m, "Code"), Message: vpos.JStr(m, "Message"), Raw: vpos.Redact(m)}
		if vpos.LooksLikeAuthError(sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	sr := &vpos.SearchResult{Found: true, Code: vpos.JStr(m, "BankResponseCode"), Message: vpos.JStr(m, "BankResponseMessage"), AuthCode: vpos.JStr(m, "AuthCode"),
		Amount: vpos.ParseMinorInt(vpos.JStr(m, "Amount")), Refunded: vpos.ParseMinorInt(vpos.JStr(m, "RefundedAmount")), Raw: vpos.Redact(m)}
	// RequestStatus: 0 hata, 1 tamamlandı, 2 iptal, 3 kısmi iade, 4 iade, 5 ön provizyon.
	switch vpos.JStr(m, "RequestStatus") {
	case "1":
		sr.State = vpos.SearchApproved
	case "2":
		sr.State = vpos.SearchCancelled
	case "3":
		sr.State = vpos.SearchPartiallyRefunded
	case "4":
		sr.State = vpos.SearchRefunded
	case "5":
		sr.State = vpos.SearchPreauth
	case "0":
		sr.State = vpos.SearchDeclined
	default:
		sr.State = vpos.SearchUnknown
	}
	return sr
}
