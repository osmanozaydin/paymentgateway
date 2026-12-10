// Package paynet, Paynet (Paynet Ödeme Hizmetleri A.Ş.) sanal POS bağdaştırıcısıdır (JSON API).
//
// Kimlik doğrulama: "Authorization: Basic <secret key>" başlığı (sck_...). İstek imzası yoktur.
// 3D: /v2/transaction/tds_initial bir yönlendirme adresi (post_url) ve session_id/token_id döndürür → müşteri bankada
// doğrular → Paynet müşteriyi return_url'e döndürür → /v2/transaction/tds_charge ile (sunucudan sunucuya, gizli anahtarla)
// tahsilat tamamlanır. Dönüşteki form alanlarına güvenilmez; sonuç her zaman tds_charge yanıtından okunur.
//
// Tutarlar: ödeme uçlarında ondalık (12.50), iade/kapama uçlarında kuruş cinsinden metin ("1250").
// Kaynak: https://doc.paynet.com.tr
package paynet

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
		Code: "paynet", Name: "Paynet", Group: vpos.GroupPSP, Family: "paynet", Description: "Paynet Ödeme Hizmetleri sanal POS",
		CredentialFields: []vpos.CredentialField{
			{Key: "secretKey", Label: "Gizli anahtar (secret key)", Secret: true, Required: true, Type: "password", Placeholder: "sck_...", Help: "Paynet panel → Ayarlar → API anahtarları. Test ve canlı anahtarlar farklıdır."},
			{Key: "domain", Label: "Mağaza alan adı", Required: true, Placeholder: "magazam.com", Help: "Paynet'te tanımlı satış yapılan alan adı (domain)."},
			{Key: "ratioCode", Label: "Oran kodu (ratio_code)", Help: "Paynet'te birden fazla oran tablonuz varsa kullanılacak tablo kodu. Boş bırakılabilir."},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Yalnızca TL ile ödeme desteklenir.",
			"Paynet sabit IP ister: sunucu çıkış IP'nizi Paynet'e bildirin.",
			"Aynı gün içindeki işlemler kısmi iade edilemez; tam iade (iptal) kullanılır.",
			"Puan işlemleri desteklenmez.",
		},
		DocsURL: "https://doc.paynet.com.tr", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY}, Color: "#e30613",
	}
}

func baseURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://pts-api.paynet.com.tr"
	}
	return "https://api.paynet.com.tr"
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, path string, body map[string]any) (map[string]any, error) {
	key, err := env.Creds.Req("secretKey")
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(body)
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: baseURL(env) + path, Body: raw, Headers: map[string]string{
		"Authorization": "Basic " + key, "Content-Type": "application/json; charset=UTF-8", "Accept": "application/json; charset=UTF-8",
	}})
	if err != nil {
		return nil, err
	}
	if res.Status == 401 || res.Status == 403 {
		return nil, &vpos.ConfigError{Msg: "Paynet gizli anahtarı reddetti (HTTP " + fmt.Sprint(res.Status) + ")"}
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("Paynet HTTP %d", res.Status)
	}
	return vpos.ParseJSON(res.Body)
}

// Paynet sonuç kodları (code): 0 başarılı, 100 daha önce başarılı olmuş aynı istek; 2/3/4/7 yetki; 8/10 sistem.
func codeOf(m map[string]any) string { return vpos.JStr(m, "code") }

func message(m map[string]any) string {
	return nz(vpos.JStr(m, "bank_error_message"), nz(vpos.JStr(m, "bank_error_short_desc"), nz(vpos.JStr(m, "paynet_error_message"), vpos.JStr(m, "message"))))
}

func txResult(m map[string]any, kind string, installment int) vpos.TxResult {
	return vpos.TxResult{
		Code: nz(vpos.JStr(m, "bank_error_id"), codeOf(m)), Message: message(m), AuthCode: vpos.JStr(m, "bank_authorization_code"),
		RRN: vpos.JStr(m, "bank_reference_code"), ProviderTxID: vpos.JStr(m, "xact_id"), OrderID: vpos.JStr(m, "reference_no"),
		MaskedCard: vpos.JStr(m, "card_no_masked"), Installment: installment,
		Refs: map[string]string{"kind": kind, "xactId": vpos.JStr(m, "xact_id"), "xact": vpos.JStr(m, "id")}, Raw: vpos.Redact(m),
	}
}

// result ödeme yanıtını sonuca çevirir.
func result(m map[string]any, kind string, installment int) *vpos.TxResult {
	r := txResult(m, kind, installment)
	code := codeOf(m)
	if vpos.JStr(m, "is_succeed") == "true" && (code == "0" || code == "100") {
		return vpos.Approved(r)
	}
	switch code {
	case "2", "3", "4", "7":
		return vpos.Failure(vpos.ErrConfig, nz(r.Message, "Paynet yetki hatası"), "PAYNET_"+code, r)
	case "8", "10":
		f := vpos.Failure(vpos.ErrTechnical, nz(r.Message, "Paynet sistem hatası"), "PAYNET_"+code, r)
		f.Retryable, f.Ambiguous = false, true
		return f
	case "16":
		return vpos.Failure(vpos.Err3DSFailed, nz(r.Message, "3D doğrulama başarısız"), "PAYNET_16", r)
	}
	return vpos.Declined(nz(r.Message, "İşlem reddedildi"), nz(r.Code, "DECLINED"), r)
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Paynet puanla ödemeyi desteklemiyor"}
	case req.Currency != vpos.TRY:
		return &vpos.ConfigError{Msg: "Paynet yalnızca TL destekler"}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func txType(req *vpos.PaymentRequest) int {
	if req.IsPreauth() {
		return 3
	}
	return 1
}

func paymentBody(env *vpos.Env, req *vpos.PaymentRequest) (map[string]any, error) {
	domain, err := env.Creds.Req("domain")
	if err != nil {
		return nil, err
	}
	b := map[string]any{
		"amount": json.Number(vpos.Decimal(req.Amount)), "reference_no": req.OrderID, "domain": domain,
		"card_holder": nz(vpos.ASCIIFold(req.Card.Holder), "KART SAHIBI"), "pan": req.Card.Number,
		"month": json.Number(req.Card.MM()), "year": json.Number(req.Card.ExpYear), "cvc": req.Card.CVV,
		"instalment": req.Installment, "transaction_type": txType(req), "description": vpos.ASCIIFold(req.Description),
		"card_holder_mail": req.Customer.Email, "card_holder_phone": req.Customer.Phone,
	}
	if rc := env.Creds.Opt("ratioCode", ""); rc != "" {
		b["ratio_code"] = rc
	}
	return b, nil
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	body, err := paymentBody(env, req)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, "/v2/transaction/payment", body)
	if err != nil {
		return vpos.FromError(err)
	}
	return result(m, req.Kind, req.Installment)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	body, err := paymentBody(env, &req.PaymentRequest)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	body["return_url"] = req.CallbackURL
	m, err := a.call(ctx, env, "/v2/transaction/tds_initial", body)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	session, token := vpos.JStr(m, "session_id"), vpos.JStr(m, "token_id")
	if codeOf(m) != "0" || session == "" || token == "" {
		r := result(m, req.Kind, req.Installment)
		if r.Approved() {
			r = vpos.Failure(vpos.ErrConfig, "Paynet 3D oturumu açılamadı", "NO_SESSION", *r)
		}
		return nil, r
	}
	init := vpos.ThreeDSInit{Kind: vpos.ThreeDSRedirect, URL: vpos.JStr(m, "post_url")}
	if init.URL == "" {
		init = vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: vpos.JStr(m, "html_content")}
	}
	return &vpos.ThreeDSBegin{Init: init, State: map[string]string{"session": session, "token": token, "kind": req.Kind}}, nil
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	session, token := state["session"], state["token"]
	if session == "" || token == "" {
		return vpos.Failure(vpos.Err3DSFailed, "3D oturum bilgisi bulunamadı", "NO_SESSION", vpos.TxResult{Raw: vpos.RedactStrings(cb)})
	}
	if s := cb["session_id"]; s != "" && s != session {
		return vpos.Failure(vpos.Err3DSFailed, "3D dönüşündeki oturum eşleşmiyor", "SESSION_MISMATCH", vpos.TxResult{Raw: vpos.RedactStrings(cb)})
	}
	m, err := a.call(ctx, env, "/v2/transaction/tds_charge", map[string]any{"session_id": session, "token_id": token, "transaction_type": txType(&req.PaymentRequest)})
	if err != nil {
		return vpos.FromError(err)
	}
	r := result(m, req.Kind, req.Installment)
	if r.Approved() {
		if got := vpos.ParseMinor(vpos.JStr(m, "amount")); got != 0 && got != req.Amount {
			return vpos.Failure(vpos.Err3DSFailed, "Paynet'in onayladığı tutar ödeme tutarıyla eşleşmiyor", "AMOUNT_MISMATCH", *r)
		}
	}
	return r
}

func followRef(f vpos.FollowUp) map[string]any {
	b := map[string]any{"reference_no": f.OrderID}
	if id := f.Refs["xactId"]; id != "" {
		b["xact_id"] = id
	}
	if id := f.Refs["xact"]; id != "" {
		b["xact"] = id
	}
	return b
}

// opResult iade/iptal/kapama yanıtı: code 0 (veya 100) başarılı.
func opResult(m map[string]any, okMsg string) *vpos.TxResult {
	r := vpos.TxResult{Code: codeOf(m), Message: nz(message(m), okMsg), Refs: map[string]string{}, Raw: vpos.Redact(m)}
	switch codeOf(m) {
	case "0", "100":
		return vpos.Approved(r)
	case "2", "3", "4", "7":
		return vpos.Failure(vpos.ErrConfig, nz(message(m), "Paynet yetki hatası"), "PAYNET_"+codeOf(m), r)
	case "8", "10":
		f := vpos.Failure(vpos.ErrTechnical, nz(message(m), "Paynet sistem hatası"), "PAYNET_"+codeOf(m), r)
		f.Retryable, f.Ambiguous = false, true
		return f
	}
	return vpos.Declined(nz(message(m), "İşlem reddedildi"), nz(r.Code, "DECLINED"), r)
}

func needXact(f vpos.FollowUp) error {
	if f.Refs["xactId"] == "" {
		return &vpos.ConfigError{Msg: "Paynet işlem numarası (xact_id) kayıtlı değil; işlem Paynet panelinden yapılmalı"}
	}
	return nil
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	b := followRef(req.FollowUp)
	b["amount"] = vpos.MinorStr(req.Amount)
	m, err := a.call(ctx, env, "/v1/transaction/capture", b)
	if err != nil {
		return vpos.FromError(err)
	}
	return opResult(m, "Ön provizyon kapatıldı")
}

// Cancel: ön provizyonda provizyon iptali, satışta tam iade (Paynet'te ayrı bir gün içi iptal ucu yoktur).
func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	if err := needXact(req.FollowUp); err != nil {
		return vpos.FromError(err)
	}
	path, body := "/v1/transaction/reversed_request", map[string]any{"xact_id": req.Refs["xactId"], "amount": "0"}
	if req.Refs["kind"] == "preauth" {
		path, body = "/v1/transaction/preauth_reversal", map[string]any{"xact_id": req.Refs["xactId"]}
	}
	m, err := a.call(ctx, env, path, body)
	if err != nil {
		return vpos.FromError(err)
	}
	return opResult(m, "İşlem iptal edildi")
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	if err := needXact(req.FollowUp); err != nil {
		return vpos.FromError(err)
	}
	amt := vpos.MinorStr(req.Amount)
	if req.Amount >= req.OriginalAmount {
		amt = "0" // tam iade
	}
	m, err := a.call(ctx, env, "/v1/transaction/reversed_request", map[string]any{"xact_id": req.Refs["xactId"], "amount": amt})
	if err != nil {
		return vpos.FromError(err)
	}
	return opResult(m, "İade edildi")
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	m, err := a.call(ctx, env, "/v1/transaction/check", followRef(req.FollowUp))
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	list := vpos.JList(m, "Data")
	if len(list) == 0 {
		list = vpos.JList(m, "data")
	}
	if len(list) == 0 {
		sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: codeOf(m), Message: message(m), Raw: vpos.Redact(m)}
		if c := codeOf(m); c == "2" || c == "3" || c == "4" || c == "7" {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	t := list[0]
	sr := &vpos.SearchResult{Found: true, Amount: vpos.ParseMinor(vpos.JStr(t, "amount")), Code: codeOf(t), Message: message(t), AuthCode: vpos.JStr(t, "bank_authorization_code"), Raw: vpos.Redact(m)}
	switch {
	case vpos.JStr(t, "is_succeed") != "true":
		sr.State = vpos.SearchDeclined
	case vpos.JStr(t, "transaction_type") == "3":
		sr.State = vpos.SearchPreauth
	default:
		sr.State = vpos.SearchApproved
	}
	return sr
}
