// Package adyen, Adyen Checkout API (v71) bağdaştırıcısıdır (uluslararası kart tahsilatı).
//
// Kimlik: "X-API-Key" başlığı + merchantAccount. Test: checkout-test.adyen.com; canlı: {önek}-checkout-live.adyenpayments.com/checkout.
// Ödeme: POST /payments (paymentMethod.type=scheme, şifresiz kart alanları). 3D: authenticationData.attemptAuthentication=always,
// sonuç "RedirectShopper" ise action (GET yönlendirme ya da POST form) müşteriye uygulanır; dönüşteki redirectResult (ya da MD/PaRes)
// POST /payments/details ile Adyen'e iletilir ve kesin sonuç oradan alınır.
// Ön provizyon: additionalData.manualCapture=true → /payments/{psp}/captures. İptal: /reversals (yakalanmamışsa iptal, yakalanmışsa iade).
// İade: /refunds. Değişiklik (modification) istekleri asenkrondur: Adyen "received" döner, kesin sonuç webhook ile bildirilir.
//
// ÖNEMLİ: Şifresiz kart verisi göndermek için Adyen hesabınızda "raw card data" yetkisi (PCI DSS SAQ D) açılmalıdır.
//
// Kaynak: https://docs.adyen.com/api-explorer/Checkout/71/overview
package adyen

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "adyen", Name: "Adyen", Group: vpos.GroupIntl, Family: "adyen", Description: "Adyen (uluslararası kart tahsilatı)",
		CredentialFields: []vpos.CredentialField{
			{Key: "apiKey", Label: "API anahtarı (X-API-Key)", Secret: true, Required: true, Type: "password"},
			{Key: "merchantAccount", Label: "Merchant account", Required: true, Placeholder: "SirketECOM"},
			{Key: "liveUrlPrefix", Label: "Canlı URL öneki", Help: "Yalnızca canlı ortam: Customer Area → Developers → API URLs'teki önek (ör. 1797a841fbb37ca7-AdyenDemo)."},
			{Key: "clientKey", Label: "Client key (test_ / live_)", Placeholder: "test_…",
				Help: "Google Pay ve Apple Pay için gerekli: Customer Area → Developers → API credentials → Client settings. Ödeme sayfasının adresini (https://api.paymentgateway.com.tr) izin verilen kaynaklara ekleyin."},
			{Key: "liveRegion", Label: "Canlı bölge", Type: "select", Default: "live", Options: []vpos.FieldOption{
				{Value: "live", Label: "Avrupa (live)"}, {Value: "live-us", Label: "ABD (live-us)"}, {Value: "live-au", Label: "Avustralya (live-au)"},
				{Value: "live-apse", Label: "Asya-Pasifik (live-apse)"}, {Value: "live-in", Label: "Hindistan (live-in)"}},
				Help: "Yalnızca canlı ortamda cüzdan bileşeninin bağlanacağı Adyen bölgesi."},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapWallet},
		Notes: []string{
			"Google Pay ve Apple Pay: client key girildiğinde ödeme sayfasında Adyen'in cüzdan bileşenleriyle gösterilir. Apple Pay için ödeme sayfasının alan adı Adyen Customer Area'da Apple Pay alan adı olarak kaydedilmelidir.",
			"Şifresiz kart verisiyle ödeme için Adyen hesabınızda ham kart verisi (raw card data) yetkisi açılmalıdır.",
			"Ön provizyon kapama, iptal ve iade Adyen'de asenkrondur: istek kabul edildiğinde onaylı sayılır, nadir görülen sonradan ret Adyen panelinde/webhook'ta görünür.",
			"Adyen'de işlem sorgulama API'si olmadığından belirsiz kalan ödemeler Adyen panelinden kontrol edilmelidir.",
			"Türk kartlarında taksit, Adyen hesabınızda taksit özelliği açıksa kullanılabilir.",
		},
		DocsURL: "https://docs.adyen.com/api-explorer/Checkout/71/overview", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.USD, vpos.EUR, vpos.GBP, vpos.TRY}, Color: "#0abf53",
	}
}

var prefixRe = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func baseURL(env *vpos.Env) (string, error) {
	if env.Environment == vpos.EnvTest {
		return "https://checkout-test.adyen.com/v71", nil
	}
	p := strings.TrimSpace(env.Creds["liveUrlPrefix"])
	if p == "" || !prefixRe.MatchString(p) {
		return "", &vpos.ConfigError{Msg: "Adyen canlı ortamı için geçerli bir 'Canlı URL öneki' girilmeli"}
	}
	return "https://" + p + "-checkout-live.adyenpayments.com/checkout/v71", nil
}

func call(ctx context.Context, env *vpos.Env, path string, body map[string]any, idem string) (map[string]any, error) {
	key, err := env.Creds.Req("apiKey")
	if err != nil {
		return nil, err
	}
	base, err := baseURL(env)
	if err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(body)
	h := map[string]string{"Content-Type": "application/json", "Accept": "application/json", "X-API-Key": key}
	if idem != "" {
		h["Idempotency-Key"] = idem
	}
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: base + path, Body: payload, Headers: h})
	if err != nil {
		return nil, err
	}
	m, perr := vpos.ParseJSON(res.Body)
	switch {
	case res.Status == 401 || res.Status == 403:
		return nil, &vpos.ConfigError{Msg: "Adyen API anahtarı geçersiz veya yetkisiz: " + vpos.JStr(m, "message")}
	case res.Status == 429 || res.Status >= 500:
		return nil, fmt.Errorf("Adyen HTTP %d", res.Status)
	case perr != nil:
		return nil, perr
	}
	return m, nil
}

func nzs(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func merchant(env *vpos.Env) (string, error) { return env.Creds.Req("merchantAccount") }

// apiError Adyen'in doğrulama hatası (errorCode/message) yanıtıdır.
func apiError(m map[string]any) *vpos.TxResult {
	if vpos.JStr(m, "errorCode") == "" && vpos.JStr(m, "errorType") == "" {
		return nil
	}
	r := vpos.TxResult{Code: vpos.JStr(m, "errorCode"), Message: vpos.JStr(m, "message"), Raw: vpos.Redact(m)}
	switch {
	case vpos.JStr(m, "errorType") == "security" || strings.Contains(strings.ToLower(r.Message), "not allowed") || strings.Contains(strings.ToLower(r.Message), "merchant account"):
		return vpos.Failure(vpos.ErrConfig, nzs(r.Message, "Adyen yetki hatası"), r.Code, r)
	case strings.Contains(strings.ToLower(r.Message), "card"):
		return vpos.Declined(nzs(r.Message, "Kart bilgisi geçersiz"), r.Code, r)
	}
	return vpos.Failure(vpos.ErrInvalidRequest, nzs(r.Message, "Adyen isteği reddetti"), r.Code, r)
}

func payResult(m map[string]any, orderID, kind string, inst int) *vpos.TxResult {
	if e := apiError(m); e != nil {
		return e
	}
	psp := vpos.JStr(m, "pspReference")
	r := vpos.TxResult{ProviderTxID: psp, OrderID: orderID, Installment: inst, AuthCode: vpos.JStr(m, "additionalData", "authCode"),
		Raw: vpos.Redact(m), Refs: map[string]string{"pspReference": psp, "orderId": orderID, "kind": kind}}
	switch rc := vpos.JStr(m, "resultCode"); rc {
	case "Authorised":
		return vpos.Approved(r)
	case "Pending", "Received":
		r.Pending, r.Message = true, "Adyen ödemeyi işliyor"
		return &r
	case "Refused":
		return vpos.Declined(nzs(vpos.JStr(m, "refusalReason"), "Kart reddedildi"), nzs(vpos.JStr(m, "refusalReasonCode"), "Refused"), r)
	case "Cancelled":
		return vpos.Declined("Ödeme iptal edildi", rc, r)
	case "RedirectShopper", "IdentifyShopper", "ChallengeShopper":
		return vpos.Failure(vpos.Err3DSFailed, "Kart 3D Secure doğrulaması istiyor", rc, r)
	case "":
		return vpos.Failure(vpos.ErrTechnical, "Adyen'den yanıt alınamadı", "NO_RESULT", r)
	default: // Error
		return vpos.Failure(vpos.ErrTechnical, nzs(vpos.JStr(m, "refusalReason"), "Adyen işlemi tamamlayamadı"), rc, r)
	}
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Adyen puanla ödemeyi desteklemiyor"}
	case req.Currency != vpos.USD && req.Currency != vpos.EUR && req.Currency != vpos.GBP && req.Currency != vpos.TRY:
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	case req.Wallet != nil && (len(req.Wallet.Token) < 20 || len(req.Wallet.Token) > 20000):
		return &vpos.ConfigError{Msg: "Adyen cüzdan jetonu geçersiz"}
	case req.Wallet != nil && req.Wallet.Type != vpos.WalletGooglePay && req.Wallet.Type != vpos.WalletApplePay:
		return &vpos.ConfigError{Msg: "Desteklenmeyen cüzdan: " + string(req.Wallet.Type)}
	}
	return nil
}

// walletMethod cüzdan jetonunu Adyen paymentMethod nesnesine çevirir.
func walletMethod(w *vpos.WalletToken) map[string]any {
	if w.Type == vpos.WalletApplePay {
		return map[string]any{"type": "applepay", "applePayToken": w.Token}
	}
	return map[string]any{"type": "googlepay", "googlePayToken": w.Token}
}

func payBody(env *vpos.Env, req *vpos.PaymentRequest, mAcc string, secure bool, returnURL string) map[string]any {
	mm := req.Card.ExpMonth
	if len(mm) == 1 {
		mm = "0" + mm
	}
	yy := req.Card.ExpYear
	if len(yy) == 2 {
		yy = "20" + yy
	}
	auth := "never"
	if secure {
		auth = "always"
	}
	b := map[string]any{
		"merchantAccount": mAcc, "reference": req.OrderID, "channel": "Web",
		"amount":             map[string]any{"currency": string(req.Currency), "value": req.Amount},
		"paymentMethod":      map[string]any{"type": "scheme", "number": req.Card.Number, "expiryMonth": mm, "expiryYear": yy, "cvc": req.Card.CVV, "holderName": req.Card.Holder},
		"authenticationData": map[string]any{"attemptAuthentication": auth},
		"returnUrl":          nzs(returnURL, "https://localhost/return"),
	}
	if req.Wallet != nil {
		// Cüzdan: kart alanları yerine jeton; doğrulama cihazda yapılır, ek 3D'ye yalnızca banka isterse yönlendirilir.
		b["paymentMethod"] = walletMethod(req.Wallet)
		delete(b, "authenticationData")
	}
	if req.Customer.IP != "" {
		b["shopperIP"] = req.Customer.IP
	}
	if req.Customer.Email != "" {
		b["shopperEmail"] = req.Customer.Email
	}
	if req.Installment > 1 {
		b["installments"] = map[string]any{"value": req.Installment}
	}
	if req.IsPreauth() {
		b["additionalData"] = map[string]string{"manualCapture": "true"}
	}
	return b
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	mAcc, err := merchant(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := call(ctx, env, "/payments", payBody(env, req, mAcc, false, ""), "pay-"+req.OrderID)
	if err != nil {
		return vpos.FromError(err)
	}
	return payResult(m, req.OrderID, req.Kind, req.Installment)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	mAcc, err := merchant(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	m, err := call(ctx, env, "/payments", payBody(env, &req.PaymentRequest, mAcc, true, req.CallbackURL), "pay3d-"+req.OrderID)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if e := apiError(m); e != nil {
		return nil, e
	}
	state := map[string]string{"pspReference": vpos.JStr(m, "pspReference")}
	switch vpos.JStr(m, "resultCode") {
	case "RedirectShopper":
		act := vpos.JMap(m, "action")
		u := vpos.JStr(act, "url")
		if u == "" {
			return nil, vpos.Failure(vpos.ErrTechnical, "Adyen 3D yönlendirme adresi vermedi", "NO_REDIRECT", vpos.TxResult{Raw: vpos.Redact(m)})
		}
		if strings.EqualFold(vpos.JStr(act, "method"), "POST") {
			fields := map[string]string{}
			for k, v := range vpos.JMap(act, "data") {
				fields[k] = fmt.Sprint(v)
			}
			return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: u, Method: "POST", Fields: fields}, State: state}, nil
		}
		return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSRedirect, URL: u}, State: state}, nil
	case "Authorised", "Pending", "Received":
		// 3D gerekmeden sonuçlandı (muafiyet): sonuç /payments/details yerine bu yanıttan; müşteri dönüş adresine gönderilir.
		state["final"] = vpos.JStr(m, "resultCode")
		return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSRedirect, URL: req.CallbackURL}, State: state}, nil
	}
	return nil, payResult(m, req.OrderID, req.Kind, req.Installment)
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	raw := vpos.RedactStrings(cb)
	if f := state["final"]; f != "" {
		// Begin3DS anında sonuçlanmıştı; sunucu tarafında saklanan sonuç kullanılır (dönüş parametrelerine güvenilmez).
		r := vpos.TxResult{ProviderTxID: state["pspReference"], OrderID: req.OrderID, Installment: req.Installment, Raw: map[string]any{"3d": raw},
			Refs: map[string]string{"pspReference": state["pspReference"], "orderId": req.OrderID, "kind": req.Kind}}
		if f == "Authorised" {
			return vpos.Approved(r)
		}
		r.Pending, r.Message = true, "Adyen ödemeyi işliyor"
		return &r
	}
	details := map[string]any{}
	switch {
	case cb["redirectResult"] != "":
		details["redirectResult"] = cb["redirectResult"]
	case cb["MD"] != "" && cb["PaRes"] != "":
		details["MD"], details["PaRes"] = cb["MD"], cb["PaRes"]
	default:
		return vpos.Failure(vpos.Err3DSFailed, "Adyen 3D dönüşünde sonuç verisi yok", "NO_REDIRECT_RESULT", vpos.TxResult{Raw: raw})
	}
	m, err := call(ctx, env, "/payments/details", map[string]any{"details": details}, "")
	if err != nil {
		r := vpos.FromError(err)
		if r.ErrorKind != vpos.ErrConfig {
			r.Ambiguous = true
		}
		return r
	}
	if ref := vpos.JStr(m, "merchantReference"); ref != "" && ref != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "3D sonucu bu ödemeye ait değil", "REFERENCE_MISMATCH", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	if v := vpos.JStr(m, "amount", "value"); v != "" && vpos.ParseMinorInt(v) != req.Amount {
		return vpos.Failure(vpos.Err3DSFailed, "3D sonucundaki tutar ödeme tutarından farklı", "AMOUNT_MISMATCH", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	if psp := vpos.JStr(m, "pspReference"); state["pspReference"] != "" && psp != "" && psp != state["pspReference"] {
		return vpos.Failure(vpos.Err3DSFailed, "3D sonucu bu ödemeye ait değil", "PSP_MISMATCH", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	r := payResult(m, req.OrderID, req.Kind, req.Installment)
	if r.ErrorKind == vpos.Err3DSFailed && r.Code == "RedirectShopper" {
		r.Message = "3D doğrulama tamamlanmadı"
	}
	r.Raw = map[string]any{"3d": raw, "details": r.Raw}
	return r
}

func (a *Adapter) modify(ctx context.Context, env *vpos.Env, f vpos.FollowUp, op string, amount int64, withAmount bool) *vpos.TxResult {
	psp := f.Refs["pspReference"]
	if psp == "" {
		return vpos.Failure(vpos.ErrInvalidRequest, "Adyen pspReference bulunamadı", "NO_PSP", vpos.TxResult{})
	}
	mAcc, err := merchant(env)
	if err != nil {
		return vpos.FromError(err)
	}
	ref := nzs(f.Refs["orderId"], f.OrderID) + "-" + op + "-" + vpos.RandomAlnum(6)
	b := map[string]any{"merchantAccount": mAcc, "reference": ref}
	if withAmount {
		cur := f.Currency
		if cur == "" {
			cur = vpos.TRY
		}
		b["amount"] = map[string]any{"currency": string(cur), "value": amount}
	}
	m, err := call(ctx, env, "/payments/"+psp+"/"+op, b, ref)
	if err != nil {
		return vpos.FromError(err)
	}
	if e := apiError(m); e != nil {
		if e.ErrorKind == vpos.ErrInvalidRequest {
			e.Status, e.ErrorKind = vpos.StatusDeclined, vpos.ErrDeclined
		}
		return e
	}
	r := vpos.TxResult{ProviderTxID: vpos.JStr(m, "pspReference"), Raw: vpos.Redact(m), Refs: map[string]string{}}
	if strings.EqualFold(vpos.JStr(m, "status"), "received") {
		r.Message = "Adyen isteği kabul etti; kesin sonuç webhook ile bildirilir"
		return vpos.Approved(r)
	}
	return vpos.Failure(vpos.ErrTechnical, "Adyen isteği kabul etmedi ("+vpos.JStr(m, "status")+")", nzs(vpos.JStr(m, "status"), "UNKNOWN"), r)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	return a.modify(ctx, env, req.FollowUp, "captures", req.Amount, true)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.modify(ctx, env, req.FollowUp, "reversals", 0, false)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	return a.modify(ctx, env, req.FollowUp, "refunds", req.Amount, true)
}

var clientKeyRe = regexp.MustCompile(`^(test|live)_[A-Za-z0-9]{10,64}$`)

// WalletConfig Adyen Web cüzdan bileşenleri (Google Pay, Apple Pay) için client key'i ve bu ödeme için
// Adyen'in döndüğü cüzdan yöntemlerini (POST /paymentMethods) verir. Yanıtta gizli bilgi yoktur.
func (a *Adapter) WalletConfig(ctx context.Context, env *vpos.Env, q vpos.WalletQuery) (*vpos.WalletConfig, error) {
	ck := strings.TrimSpace(env.Creds["clientKey"])
	if ck == "" {
		return nil, vpos.ErrWalletOff
	}
	if !clientKeyRe.MatchString(ck) || strings.HasPrefix(ck, "test_") != (env.Environment == vpos.EnvTest) {
		return nil, &vpos.ConfigError{Msg: "Adyen client key test_/live_ ile başlamalı ve hesabın ortamıyla uyuşmalı"}
	}
	mAcc, err := merchant(env)
	if err != nil {
		return nil, err
	}
	country := strings.ToUpper(nzs(q.Country, "TR"))
	m, err := call(ctx, env, "/paymentMethods", map[string]any{
		"merchantAccount": mAcc, "channel": "Web", "countryCode": country, "shopperLocale": nzs(q.Lang, "tr-TR"),
		"amount": map[string]any{"currency": string(q.Currency), "value": q.Amount},
	}, "")
	if err != nil {
		return nil, err
	}
	if e := apiError(m); e != nil {
		return nil, &vpos.ConfigError{Msg: "Adyen ödeme yöntemleri okunamadı: " + e.Message}
	}
	var methods []any
	var types []vpos.WalletType
	for _, pm := range vpos.JList(m, "paymentMethods") {
		switch vpos.JStr(pm, "type") {
		case "googlepay", "paywithgoogle":
			methods, types = append(methods, pm), append(types, vpos.WalletGooglePay)
		case "applepay":
			methods, types = append(methods, pm), append(types, vpos.WalletApplePay)
		}
	}
	if len(types) == 0 {
		return nil, vpos.ErrWalletOff
	}
	envName := "test"
	if env.Environment != vpos.EnvTest {
		envName = nzs(env.Creds["liveRegion"], "live")
		if !regexp.MustCompile(`^live(-[a-z]+)?$`).MatchString(envName) {
			envName = "live"
		}
	}
	return &vpos.WalletConfig{Provider: "adyen", Types: types, Public: map[string]any{
		"clientKey": ck, "environment": envName, "countryCode": country, "paymentMethodsResponse": map[string]any{"paymentMethods": methods},
	}}, nil
}
