// Package stripe, Stripe PaymentIntents API bağdaştırıcısıdır (uluslararası kart tahsilatı).
//
// Kimlik: "Authorization: Bearer sk_test_…/sk_live_…"; ortam anahtarın önekiyle belirlenir, uç nokta tektir (api.stripe.com).
// Ödeme: POST /v1/payment_intents (confirm=true, payment_method_data[type]=card, kart bilgisi sunucudan).
// 3D: payment_method_options[card][request_three_d_secure]=any ve return_url ile; durum requires_action olursa
// next_action.redirect_to_url.url adresine yönlendirilir. Dönüşte sonuç, dönüş parametrelerine değil
// GET /v1/payment_intents/{id} yanıtına göre belirlenir. 3D'siz satışta error_on_requires_action=true kullanılır.
// Ön provizyon: capture_method=manual → /capture. İptal: /cancel (yakalanmamış) ya da tam iade. İade: POST /v1/refunds.
//
// ÖNEMLİ: Stripe, kart numarasının doğrudan API'ye gönderilmesini varsayılan olarak kapalı tutar; hesabınızda
// "raw card data" erişiminin açılması (PCI DSS SAQ D) gerekir.
//
// Kaynak: https://docs.stripe.com/api/payment_intents
package stripe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"paymentgateway/internal/vpos"
)

const api = "https://api.stripe.com"

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "stripe", Name: "Stripe", Group: vpos.GroupIntl, Family: "stripe", Description: "Stripe (uluslararası kart tahsilatı)",
		CredentialFields: []vpos.CredentialField{
			{Key: "secretKey", Label: "Gizli anahtar (sk_test_ / sk_live_)", Secret: true, Required: true, Type: "password",
				Help: "Kısıtlı anahtar (rk_) kullanacaksanız PaymentIntents ve Refunds için yazma yetkisi verin."},
			{Key: "statementDescriptor", Label: "Ekstre açıklaması (isteğe bağlı)", Help: "Kart ekstresinde görünecek kısa metin (en fazla 22 karakter)."},
			{Key: "publishableKey", Label: "Yayınlanabilir anahtar (pk_test_ / pk_live_)", Placeholder: "pk_test_…",
				Help: "Google Pay ve Apple Pay için gerekli. Girildiğinde barındırılan ödeme sayfasında cüzdan düğmeleri gösterilir; ödeme sayfasının alan adı Stripe hesabınıza otomatik kaydedilir."},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch, vpos.CapWallet},
		Notes: []string{
			"Google Pay ve Apple Pay: yayınlanabilir anahtar girildiğinde ödeme sayfasında gösterilir; kendi sitenizde Stripe.js ile aldığınız pm_… kimliğini API'ye wallet.token olarak da gönderebilirsiniz.",
			"Stripe Türkiye'de üye işyeri kabul etmez; hesabın Stripe'ın desteklediği bir ülkedeki şirket adına açılmış olması gerekir.",
			"Kart numarasının API'ye doğrudan gönderilmesi için Stripe hesabınızda ham kart verisi (raw card data) erişimi açılmalıdır.",
			"Taksit desteklenmez; tutarlar tek çekim olarak işlenir.",
			"Yakalanmış (capture edilmiş) bir ödemenin iptali, Stripe'ta tam iade olarak yapılır.",
		},
		DocsURL: "https://docs.stripe.com/api/payment_intents", ThreeDModels: []string{"3d"}, MaxInstallment: 1,
		Currencies: []vpos.Currency{vpos.USD, vpos.EUR, vpos.GBP, vpos.TRY}, Color: "#635bff",
	}
}

func secret(env *vpos.Env) (string, error) {
	k, err := env.Creds.Req("secretKey")
	if err != nil {
		return "", err
	}
	live := strings.HasPrefix(k, "sk_live_") || strings.HasPrefix(k, "rk_live_")
	test := strings.HasPrefix(k, "sk_test_") || strings.HasPrefix(k, "rk_test_")
	switch {
	case !live && !test:
		return "", &vpos.ConfigError{Msg: "Stripe anahtarı sk_test_, sk_live_, rk_test_ veya rk_live_ ile başlamalı"}
	case live && env.Environment == vpos.EnvTest:
		return "", &vpos.ConfigError{Msg: "Test ortamında canlı (live) Stripe anahtarı kullanılamaz"}
	case test && env.Environment != vpos.EnvTest:
		return "", &vpos.ConfigError{Msg: "Canlı ortamda test Stripe anahtarı kullanılamaz"}
	}
	return k, nil
}

// call Stripe'a form-urlencoded istek gönderir. idem boş değilse Idempotency-Key olarak kullanılır.
func call(ctx context.Context, env *vpos.Env, method, path string, form map[string]string, idem string) (map[string]any, error) {
	k, err := secret(env)
	if err != nil {
		return nil, err
	}
	h := map[string]string{"Authorization": "Bearer " + k, "Stripe-Version": "2024-06-20"}
	var body []byte
	if form != nil {
		body = []byte(vpos.FormEncode(form))
		h["Content-Type"] = "application/x-www-form-urlencoded"
	}
	if idem != "" {
		h["Idempotency-Key"] = idem
	}
	res, err := env.Do(ctx, vpos.HTTPRequest{Method: method, URL: api + path, Body: body, Headers: h})
	if err != nil {
		return nil, err
	}
	m, perr := vpos.ParseJSON(res.Body)
	switch {
	case res.Status == 401 || res.Status == 403:
		return nil, &vpos.ConfigError{Msg: "Stripe anahtarı geçersiz veya yetkisiz: " + vpos.JStr(m, "error", "message")}
	case res.Status == 429 || res.Status >= 500:
		return nil, fmt.Errorf("Stripe HTTP %d", res.Status)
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

// errResult Stripe hata nesnesini sınıflandırır.
func errResult(m map[string]any) *vpos.TxResult {
	e := vpos.JMap(m, "error")
	typ, code, decline, msg := vpos.JStr(e, "type"), vpos.JStr(e, "code"), vpos.JStr(e, "decline_code"), vpos.JStr(e, "message")
	r := vpos.TxResult{Raw: vpos.Redact(m), Code: nzs(decline, nzs(code, typ)), Message: msg, ProviderTxID: vpos.JStr(e, "payment_intent", "id")}
	switch {
	case typ == "card_error" && code == "authentication_required":
		return vpos.Failure(vpos.Err3DSFailed, nzs(msg, "Kart 3D Secure doğrulaması istiyor"), "authentication_required", r)
	case typ == "card_error":
		return vpos.Declined(nzs(msg, "Kart reddedildi"), r.Code, r)
	case typ == "authentication_error" || code == "api_key_expired":
		return vpos.Failure(vpos.ErrConfig, msg, r.Code, r)
	case strings.Contains(msg, "raw card data") || strings.Contains(msg, "Sending credit card numbers directly"):
		return vpos.Failure(vpos.ErrConfig, "Stripe hesabınızda ham kart verisi erişimi kapalı: "+msg, "raw_card_data_disabled", r)
	case typ == "idempotency_error":
		return vpos.Failure(vpos.ErrInvalidRequest, msg, r.Code, r)
	}
	return vpos.Failure(vpos.ErrInvalidRequest, nzs(msg, "Stripe isteği reddetti"), r.Code, r)
}

func charge(pi map[string]any) map[string]any {
	if c := vpos.JMap(pi, "latest_charge"); len(c) > 0 {
		return c
	}
	return nil
}

// piResult PaymentIntent durumunu standart sonuca çevirir.
func piResult(pi map[string]any, orderID string, kind string) *vpos.TxResult {
	id := vpos.JStr(pi, "id")
	r := vpos.TxResult{ProviderTxID: id, OrderID: orderID, Installment: 1, Raw: vpos.Redact(pi),
		Refs: map[string]string{"paymentIntent": id, "orderId": orderID, "kind": kind}}
	if c := charge(pi); c != nil {
		r.Refs["charge"] = vpos.JStr(c, "id")
		r.AuthCode = vpos.JStr(c, "payment_method_details", "card", "network_transaction_id")
	}
	switch st := vpos.JStr(pi, "status"); st {
	case "succeeded", "requires_capture":
		return vpos.Approved(r)
	case "processing":
		r.Pending, r.Message = true, "Stripe ödemeyi işliyor"
		return &r
	case "requires_action":
		return vpos.Failure(vpos.Err3DSFailed, "Kart 3D Secure doğrulaması istiyor", "requires_action", r)
	default:
		le := vpos.JMap(pi, "last_payment_error")
		msg := nzs(vpos.JStr(le, "message"), "Ödeme tamamlanmadı ("+st+")")
		code := nzs(vpos.JStr(le, "decline_code"), nzs(vpos.JStr(le, "code"), st))
		if vpos.JStr(le, "type") == "card_error" || st == "requires_payment_method" || st == "canceled" {
			return vpos.Declined(msg, code, r)
		}
		return vpos.Failure(vpos.ErrTechnical, msg, code, r)
	}
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Stripe puanla ödemeyi desteklemiyor"}
	case req.Installment > 1:
		return &vpos.ConfigError{Msg: "Stripe taksitli ödemeyi desteklemiyor"}
	case req.Wallet != nil && !walletTokenRe.MatchString(req.Wallet.Token):
		return &vpos.ConfigError{Msg: "Stripe cüzdan jetonu pm_… ya da tok_… biçiminde olmalı"}
	case req.Currency != vpos.USD && req.Currency != vpos.EUR && req.Currency != vpos.GBP && req.Currency != vpos.TRY:
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	}
	return nil
}

func piForm(env *vpos.Env, req *vpos.PaymentRequest) map[string]string {
	f := map[string]string{
		"amount": strconv.FormatInt(req.Amount, 10), "currency": strings.ToLower(string(req.Currency)), "confirm": "true",
		"payment_method_types[]": "card",
		"metadata[order_id]":     req.OrderID,
		"description":            "Order " + req.OrderID,
	}
	switch {
	case req.Wallet != nil && strings.HasPrefix(req.Wallet.Token, "pm_"):
		// Stripe.js'in cüzdandan ürettiği ödeme yöntemi (Payment Request / Express Checkout).
		f["payment_method"] = req.Wallet.Token
		f["metadata[wallet]"] = string(req.Wallet.Type)
	case req.Wallet != nil:
		// Google Pay API'nin "stripe" ağ geçidiyle ürettiği kart jetonu (tok_…).
		f["payment_method_data[type]"] = "card"
		f["payment_method_data[card][token]"] = req.Wallet.Token
		f["metadata[wallet]"] = string(req.Wallet.Type)
	default:
		f["payment_method_data[type]"] = "card"
		f["payment_method_data[card][number]"] = req.Card.Number
		f["payment_method_data[card][exp_month]"] = strings.TrimLeft(req.Card.ExpMonth, "0")
		f["payment_method_data[card][exp_year]"] = req.Card.ExpYear
		f["payment_method_data[card][cvc]"] = req.Card.CVV
		f["payment_method_data[billing_details][name]"] = req.Card.Holder
	}
	if req.Customer.Email != "" {
		f["receipt_email"] = req.Customer.Email
		if f["payment_method_data[type]"] != "" {
			f["payment_method_data[billing_details][email]"] = req.Customer.Email
		}
	}
	if req.IsPreauth() {
		f["capture_method"] = "manual"
	}
	if d := strings.TrimSpace(env.Creds["statementDescriptor"]); d != "" {
		f["statement_descriptor_suffix"] = d
	}
	return f
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	f := piForm(env, req)
	f["error_on_requires_action"] = "true"
	m, err := call(ctx, env, "POST", "/v1/payment_intents", f, "pi-"+req.OrderID)
	if err != nil {
		return vpos.FromError(err)
	}
	if hasErr(m) {
		return errResult(m)
	}
	return piResult(m, req.OrderID, req.Kind)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	f := piForm(env, &req.PaymentRequest)
	f["return_url"] = req.CallbackURL
	f["payment_method_options[card][request_three_d_secure]"] = "any"
	if req.Wallet != nil {
		// Cüzdan ödemesi cihazda zaten doğrulanır; ek 3D yalnızca banka isterse yapılır.
		f["payment_method_options[card][request_three_d_secure]"] = "automatic"
	}
	m, err := call(ctx, env, "POST", "/v1/payment_intents", f, "pi3d-"+req.OrderID)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if hasErr(m) {
		return nil, errResult(m)
	}
	id := vpos.JStr(m, "id")
	state := map[string]string{"paymentIntent": id}
	if vpos.JStr(m, "status") == "requires_action" {
		u := vpos.JStr(m, "next_action", "redirect_to_url", "url")
		if u == "" {
			return nil, vpos.Failure(vpos.ErrTechnical, "Stripe 3D yönlendirme adresi vermedi ("+vpos.JStr(m, "next_action", "type")+")", "NO_REDIRECT", vpos.TxResult{Raw: vpos.Redact(m)})
		}
		return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSRedirect, URL: u}, State: state}, nil
	}
	// Kart 3D gerektirmedi (sürtünmesiz/muaf): sonuç zaten belli; müşteri doğrudan dönüş adresine gönderilir.
	if r := piResult(m, req.OrderID, req.Kind); !r.Approved() && !r.Pending {
		return nil, r
	}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSRedirect, URL: req.CallbackURL}, State: state}, nil
}

// Complete3DS dönüş adresindeki payment_intent parametresine güvenmez; Begin3DS'te saklanan kimlikle Stripe'tan okur.
func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	id := state["paymentIntent"]
	if id == "" {
		return vpos.Failure(vpos.Err3DSFailed, "Stripe ödeme kimliği bulunamadı", "NO_PI", vpos.TxResult{})
	}
	if p := cb["payment_intent"]; p != "" && p != id {
		return vpos.Failure(vpos.Err3DSFailed, "3D dönüşü bu ödemeye ait değil", "PI_MISMATCH", vpos.TxResult{Raw: vpos.RedactStrings(cb)})
	}
	m, err := call(ctx, env, "GET", "/v1/payment_intents/"+id+"?expand[]=latest_charge", nil, "")
	if err != nil {
		r := vpos.FromError(err)
		if r.ErrorKind != vpos.ErrConfig {
			r.Ambiguous = true
		}
		return r
	}
	if hasErr(m) {
		return errResult(m)
	}
	if vpos.JStr(m, "metadata", "order_id") != req.OrderID || vpos.ParseMinorInt(vpos.JStr(m, "amount")) != req.Amount ||
		!strings.EqualFold(vpos.JStr(m, "currency"), string(req.Currency)) {
		return vpos.Failure(vpos.Err3DSFailed, "Stripe ödemesi bu siparişle eşleşmiyor", "PI_MISMATCH", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	return piResult(m, req.OrderID, req.Kind)
}

func piOf(f vpos.FollowUp) string { return f.Refs["paymentIntent"] }

func (a *Adapter) post(ctx context.Context, env *vpos.Env, path string, form map[string]string, idem string) *vpos.TxResult {
	m, err := call(ctx, env, "POST", path, form, idem)
	if err != nil {
		return vpos.FromError(err)
	}
	if hasErr(m) {
		r := errResult(m)
		if r.ErrorKind == vpos.ErrInvalidRequest {
			r.Status, r.ErrorKind = vpos.StatusDeclined, vpos.ErrDeclined
		}
		return r
	}
	r := vpos.TxResult{ProviderTxID: vpos.JStr(m, "id"), Raw: vpos.Redact(m), Refs: map[string]string{}}
	switch vpos.JStr(m, "status") {
	case "succeeded", "canceled", "requires_capture":
		return vpos.Approved(r)
	case "pending":
		r.Pending, r.Message = true, "Stripe iadeyi işliyor"
		return vpos.Approved(r)
	}
	return vpos.Declined(nzs(vpos.JStr(m, "failure_reason"), "Stripe işlemi tamamlamadı ("+vpos.JStr(m, "status")+")"), vpos.JStr(m, "status"), r)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	id := piOf(req.FollowUp)
	if id == "" {
		return vpos.Failure(vpos.ErrInvalidRequest, "Stripe ödeme kimliği bulunamadı", "NO_PI", vpos.TxResult{})
	}
	return a.post(ctx, env, "/v1/payment_intents/"+id+"/capture", map[string]string{"amount_to_capture": strconv.FormatInt(req.Amount, 10)}, "cap-"+id)
}

// Cancel yakalanmamış ödemeyi iptal eder; yakalanmışsa tam iade yapar (Stripe'ta "void" yoktur).
func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	id := piOf(req.FollowUp)
	if id == "" {
		return vpos.Failure(vpos.ErrInvalidRequest, "Stripe ödeme kimliği bulunamadı", "NO_PI", vpos.TxResult{})
	}
	m, err := call(ctx, env, "GET", "/v1/payment_intents/"+id, nil, "")
	if err != nil {
		return vpos.FromError(err)
	}
	if vpos.JStr(m, "status") == "succeeded" {
		return a.post(ctx, env, "/v1/refunds", map[string]string{"payment_intent": id, "reason": "requested_by_customer"}, "void-"+id)
	}
	return a.post(ctx, env, "/v1/payment_intents/"+id+"/cancel", map[string]string{}, "cancel-"+id)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	id := piOf(req.FollowUp)
	if id == "" {
		return vpos.Failure(vpos.ErrInvalidRequest, "Stripe ödeme kimliği bulunamadı", "NO_PI", vpos.TxResult{})
	}
	return a.post(ctx, env, "/v1/refunds", map[string]string{"payment_intent": id, "amount": strconv.FormatInt(req.Amount, 10), "reason": "requested_by_customer"}, "")
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	var pi map[string]any
	if id := piOf(req.FollowUp); id != "" {
		m, err := call(ctx, env, "GET", "/v1/payment_intents/"+id+"?expand[]=latest_charge", nil, "")
		if err != nil {
			r := vpos.FromError(err)
			return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
		}
		pi = m
	} else {
		q := "metadata['order_id']:'" + strings.ReplaceAll(req.FollowUp.OrderID, "'", "") + "'"
		m, err := call(ctx, env, "GET", "/v1/payment_intents/search?query="+url.QueryEscape(q)+"&expand[]=data.latest_charge", nil, "")
		if err != nil {
			r := vpos.FromError(err)
			return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
		}
		if l := vpos.JList(m, "data"); len(l) > 0 {
			pi = l[0]
		} else {
			return &vpos.SearchResult{State: vpos.SearchUnknown, Raw: vpos.Redact(m)}
		}
	}
	if hasErr(pi) {
		return &vpos.SearchResult{State: vpos.SearchUnknown, Message: vpos.JStr(pi, "error", "message"), Raw: vpos.Redact(pi)}
	}
	sr := &vpos.SearchResult{Found: true, State: vpos.SearchUnknown, Amount: vpos.ParseMinorInt(vpos.JStr(pi, "amount")), Raw: vpos.Redact(pi)}
	c := charge(pi)
	if c != nil {
		sr.Refunded = vpos.ParseMinorInt(vpos.JStr(c, "amount_refunded"))
	}
	switch vpos.JStr(pi, "status") {
	case "succeeded":
		switch {
		case sr.Refunded > 0 && sr.Refunded >= sr.Amount:
			sr.State = vpos.SearchRefunded
		case sr.Refunded > 0:
			sr.State = vpos.SearchPartiallyRefunded
		default:
			sr.State = vpos.SearchApproved
		}
	case "requires_capture":
		sr.State = vpos.SearchPreauth
	case "canceled":
		sr.State = vpos.SearchCancelled
	case "processing", "requires_action", "requires_confirmation":
		sr.State = vpos.SearchPending
	case "requires_payment_method":
		sr.State = vpos.SearchDeclined
	}
	return sr
}

func hasErr(m map[string]any) bool { _, ok := m["error"].(map[string]any); return ok }

var walletTokenRe = regexp.MustCompile(`^(pm|tok)_[A-Za-z0-9_]{6,200}$`)

// walletCache hesap (anahtar özeti) başına Stripe hesabının ülkesini ve kaydedilen ödeme alan adlarını tutar.
var (
	walletMu    sync.Mutex
	walletCache = map[string]walletEntry{}
)

type walletEntry struct {
	country string
	domains map[string]bool
	expires time.Time
}

func publishable(env *vpos.Env) (string, error) {
	pk := strings.TrimSpace(env.Creds["publishableKey"])
	if pk == "" {
		return "", vpos.ErrWalletOff
	}
	live, test := strings.HasPrefix(pk, "pk_live_"), strings.HasPrefix(pk, "pk_test_")
	switch {
	case !live && !test:
		return "", &vpos.ConfigError{Msg: "Stripe yayınlanabilir anahtarı pk_test_ ya da pk_live_ ile başlamalı"}
	case live && env.Environment == vpos.EnvTest, test && env.Environment != vpos.EnvTest:
		return "", &vpos.ConfigError{Msg: "Stripe yayınlanabilir anahtarı hesabın ortamıyla (test/canlı) uyuşmuyor"}
	}
	return pk, nil
}

// WalletConfig Stripe.js Payment Request düğmesi için yayınlanabilir anahtarı ve hesap ülkesini döner.
// Ödeme sayfasının alan adını Stripe hesabına "payment method domain" olarak kaydeder (Apple Pay için gerekir).
func (a *Adapter) WalletConfig(ctx context.Context, env *vpos.Env, q vpos.WalletQuery) (*vpos.WalletConfig, error) {
	pk, err := publishable(env)
	if err != nil {
		return nil, err
	}
	sk, err := secret(env)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(sk))
	key := hex.EncodeToString(sum[:8])
	walletMu.Lock()
	e, ok := walletCache[key]
	walletMu.Unlock()
	if !ok || time.Now().After(e.expires) {
		m, err := call(ctx, env, "GET", "/v1/account", nil, "")
		if err != nil {
			return nil, err
		}
		if hasErr(m) {
			return nil, &vpos.ConfigError{Msg: "Stripe hesap bilgisi okunamadı: " + vpos.JStr(m, "error", "message")}
		}
		e = walletEntry{country: strings.ToUpper(vpos.JStr(m, "country")), domains: map[string]bool{}, expires: time.Now().Add(time.Hour)}
	}
	if d := strings.ToLower(strings.TrimSpace(q.Domain)); d != "" && !e.domains[d] {
		if err := registerDomain(ctx, env, d); err == nil {
			e.domains[d] = true
		} // kayıt başarısızsa Apple Pay görünmez; Google Pay yine çalışır
	}
	walletMu.Lock()
	walletCache[key] = e
	walletMu.Unlock()
	country := e.country
	if country == "" {
		country = "US"
	}
	return &vpos.WalletConfig{Provider: "stripe", Types: []vpos.WalletType{vpos.WalletGooglePay, vpos.WalletApplePay},
		Public: map[string]any{"publishableKey": pk, "country": country}}, nil
}

// registerDomain alan adını Stripe hesabına ödeme yöntemi alan adı olarak kaydeder (zaten kayıtlıysa dokunmaz).
func registerDomain(ctx context.Context, env *vpos.Env, domain string) error {
	m, err := call(ctx, env, "GET", "/v1/payment_method_domains?domain_name="+url.QueryEscape(domain), nil, "")
	if err != nil {
		return err
	}
	if l := vpos.JList(m, "data"); len(l) > 0 {
		if vpos.JStr(l[0], "enabled") == "false" {
			_, err = call(ctx, env, "POST", "/v1/payment_method_domains/"+vpos.JStr(l[0], "id"), map[string]string{"enabled": "true"}, "")
		}
		return err
	}
	m, err = call(ctx, env, "POST", "/v1/payment_method_domains", map[string]string{"domain_name": domain}, "pmd-"+domain)
	if err == nil && hasErr(m) {
		err = fmt.Errorf("stripe alan adı kaydı: %s", vpos.JStr(m, "error", "message"))
	}
	return err
}
