// Package odeal, Ödeal Sanal POS bağdaştırıcısıdır.
//
// Kimlik: POST {auth}/token {clientId, clientSecret, grantType: client_credentials, scope: vpos} → accessToken (≈30 dk).
// Yeni token alındığında eskisi geçersizleşir; bu yüzden token süreç içinde hesap başına önbelleklenir, 401'de bir kez yenilenir.
// Ödeme: POST {gateway}/vpos/init-with-card (3D'siz) ve /vpos/init-3d (threeDFormHtml döner).
// 3D sonucu returnUrl'e imzasız JSON olarak bildirilir; bu nedenle dönüşteki veriye güvenilmez, sonuç /vpos/check-status ile doğrulanır.
// İptal /vpos/cancel, iade /vpos/refund, sorgu /vpos/check-status (externalId = sipariş no).
//
// Kaynak: https://docs.odeal.com/sanalpos/tr/guide/sanal-pos-nedir (OpenAPI: Ödeal Virtual POS API)
package odeal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"paymentgateway/internal/vpos"
)

type token struct {
	value string
	until time.Time
}

type Adapter struct {
	mu     sync.Mutex
	tokens map[string]token
}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "odeal", Name: "Ödeal", Group: vpos.GroupPSP, Family: "odeal", Description: "Ödeal Sanal POS (ödeme kuruluşu)",
		CredentialFields: []vpos.CredentialField{
			{Key: "clientId", Label: "Client ID", Required: true},
			{Key: "clientSecret", Label: "Client Secret", Secret: true, Required: true, Type: "password"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Test ve canlı ortam için ayrı clientId / clientSecret verilir.",
			"3D sonucu Ödeal'in imzasız bildirimiyle değil, durum sorgusu (check-status) ile doğrulanır.",
			"İptal yalnızca gün sonu alınmamış işlemlerde yapılabilir; sonrası için iade kullanılır.",
			"Aynı Ödeal hesabını başka bir sistemle birlikte kullanmayın: her yeni token önceki token'ı geçersiz kılar.",
		},
		DocsURL: "https://docs.odeal.com/sanalpos/tr/guide/sanal-pos-nedir", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY}, Color: "#5b2be0",
	}
}

func urls(env *vpos.Env) (auth, gw string) {
	if env.Environment == vpos.EnvTest {
		return "https://auth-sandbox.odeal.com/api/v1", "https://api-stg.odeal.com"
	}
	return "https://auth.odeal.com/api/v1", "https://api.odeal.com"
}

func (a *Adapter) accessToken(ctx context.Context, env *vpos.Env, renew bool) (string, error) {
	id, err := env.Creds.Req("clientId")
	if err != nil {
		return "", err
	}
	secret, err := env.Creds.Req("clientSecret")
	if err != nil {
		return "", err
	}
	authURL, _ := urls(env)
	key := string(env.Environment) + "|" + id + "|" + vpos.SHA256Hex(secret)
	a.mu.Lock()
	defer a.mu.Unlock()
	if t, ok := a.tokens[key]; ok && !renew && time.Now().Before(t.until) {
		return t.value, nil
	}
	body, _ := json.Marshal(map[string]string{"clientId": id, "clientSecret": secret, "grantType": "client_credentials", "scope": "vpos"})
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: authURL + "/token", Body: body, Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}})
	if err != nil {
		return "", err
	}
	m, _ := vpos.ParseJSON(res.Body)
	tok := vpos.JStr(m, "accessToken")
	if tok == "" {
		if res.Status == 400 || res.Status == 401 || res.Status == 403 {
			return "", &vpos.ConfigError{Msg: "Ödeal kimlik bilgileri (clientId / clientSecret) hatalı"}
		}
		return "", fmt.Errorf("Ödeal token alınamadı (HTTP %d)", res.Status)
	}
	ttl := 25 * time.Minute
	if n := vpos.ParseMinorInt(vpos.JStr(m, "expiresIn")); n > 120 {
		ttl = time.Duration(n-60) * time.Second
	}
	if a.tokens == nil {
		a.tokens = map[string]token{}
	}
	a.tokens[key] = token{value: tok, until: time.Now().Add(ttl)}
	return tok, nil
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, path string, body any) (map[string]any, error) {
	payload, _ := json.Marshal(body)
	_, gw := urls(env)
	for attempt := 0; ; attempt++ {
		tok, err := a.accessToken(ctx, env, attempt > 0)
		if err != nil {
			return nil, err
		}
		res, err := env.Do(ctx, vpos.HTTPRequest{URL: gw + path, Body: payload, Headers: map[string]string{
			"Content-Type": "application/json", "Accept": "application/json", "Authorization": "Bearer " + tok, "X-ODEAL-AGENT": "PaymentGateway/1.0"}})
		if err != nil {
			return nil, err
		}
		if res.Status == 401 && attempt == 0 {
			continue
		}
		if res.Status == 401 || res.Status == 403 {
			return nil, &vpos.ConfigError{Msg: "Ödeal yetkilendirmesi reddetti"}
		}
		if res.Status >= 500 {
			return nil, fmt.Errorf("Ödeal HTTP %d", res.Status)
		}
		return vpos.ParseJSON(res.Body)
	}
}

func msgOf(m map[string]any) string {
	return nzs(vpos.JStr(m, "result", "message"), nzs(vpos.JStr(m, "error", "message"), vpos.JStr(m, "message")))
}

func classify(m map[string]any, r vpos.TxResult) *vpos.TxResult {
	r.Raw = vpos.Redact(m)
	if vpos.JStr(m, "result", "success") == "true" {
		return vpos.Approved(r)
	}
	msg := msgOf(m)
	r.Code, r.Message = nzs(vpos.JStr(m, "error", "code"), "DECLINED"), msg
	switch {
	case msg == "":
		return vpos.Failure(vpos.ErrTechnical, "Ödeal'den yanıt alınamadı", "NO_RESULT", r)
	case vpos.LooksLikeAuthError(msg):
		return vpos.Failure(vpos.ErrConfig, msg, r.Code, r)
	case vpos.JStr(m, "result", "force3DPayment") == "true":
		return vpos.Declined("Ödeal bu işlem için 3D Secure zorunlu tutuyor: "+msg, "FORCE_3D", r)
	}
	return vpos.Declined(msg, r.Code, r)
}

func nzs(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// phone Ödeal 5XXXXXXXXX biçimini ister; uymayan numara gönderilmez.
func phone(p string) string {
	d := vpos.DigitsOnly(p)
	d = strings.TrimPrefix(d, "90")
	d = strings.TrimPrefix(d, "0")
	if len(d) == 10 && d[0] == '5' {
		return d
	}
	return ""
}

func body(req *vpos.PaymentRequest) map[string]any {
	y := req.Card.ExpYear
	if len(y) == 4 {
		y = y[2:]
	}
	mm := req.Card.ExpMonth
	if len(mm) == 1 {
		mm = "0" + mm
	}
	b := map[string]any{
		"amount": json.Number(vpos.Decimal(req.Amount)), "installment": max(req.Installment, 1), "externalId": req.OrderID, "currency": string(req.Currency),
		"card": map[string]string{"cardNumber": req.Card.Number, "cardHolderName": req.Card.Holder, "month": mm, "year": y, "cvv": req.Card.CVV},
	}
	if p := phone(req.Customer.Phone); p != "" {
		b["phone"] = p
	}
	return b
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Ödeal puanla ödemeyi desteklemiyor"}
	case req.IsPreauth():
		return &vpos.ConfigError{Msg: "Ödeal ön provizyonu desteklemiyor"}
	case req.Currency != vpos.TRY:
		return &vpos.ConfigError{Msg: "Ödeal yalnızca TRY destekler"}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func refs(m map[string]any, req *vpos.PaymentRequest) map[string]string {
	return map[string]string{"id": vpos.JStr(m, "result", "id"), "externalId": req.OrderID}
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, "/vpos/init-with-card", body(req))
	if err != nil {
		return vpos.FromError(err)
	}
	return classify(m, vpos.TxResult{ProviderTxID: vpos.JStr(m, "result", "id"), OrderID: req.OrderID, Installment: req.Installment, Refs: refs(m, req)})
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	b := body(&req.PaymentRequest)
	b["returnUrl"], b["successRedirectUrl"], b["failureRedirectUrl"] = req.CallbackURL, req.CallbackURL, req.CallbackURL
	if req.Customer.Name != "" || req.Customer.Email != "" {
		b["buyer"] = map[string]string{"buyerName": req.Customer.Name, "buyerMail": req.Customer.Email}
	}
	m, err := a.call(ctx, env, "/vpos/init-3d", b)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	html := vpos.JStr(m, "result", "threeDFormHtml")
	if vpos.JStr(m, "result", "success") != "true" || html == "" {
		r := classify(m, vpos.TxResult{})
		if r.Approved() {
			r = vpos.Failure(vpos.ErrTechnical, "Ödeal 3D sayfası alınamadı", "NO_3DS_HTML", *r)
		}
		return nil, r
	}
	if !strings.Contains(html, "<") {
		if dec, err := base64.StdEncoding.DecodeString(html); err == nil {
			html = string(dec)
		}
	}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: html}, State: map[string]string{"id": vpos.JStr(m, "result", "id")}}, nil
}

// Complete3DS dönüş verisi imzasız olduğundan yalnızca durum sorgusunun sonucuna göre karar verir.
func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	m, err := a.call(ctx, env, "/vpos/check-status", map[string]string{"externalId": req.OrderID})
	if err != nil {
		r := vpos.FromError(err)
		if r.ErrorKind != vpos.ErrConfig {
			r.Ambiguous = true
		}
		return r
	}
	r := vpos.TxResult{OrderID: req.OrderID, Installment: req.Installment, ProviderTxID: nzs(state["id"], vpos.JStr(m, "result", "order", "id")),
		AuthCode: vpos.JStr(m, "result", "order", "auth_code"), RRN: vpos.JStr(m, "result", "order", "reference_id"),
		Refs: map[string]string{"id": state["id"], "externalId": req.OrderID}, Raw: map[string]any{"status": vpos.Redact(m), "3d": vpos.RedactStrings(cb)}}
	switch st := strings.ToUpper(vpos.JStr(m, "result", "payment_status")); st {
	case "COMPLETED":
		return vpos.Approved(r)
	case "PENDING":
		r.Pending, r.Message = true, "Ödeal işlemi beklemede"
		return &r
	case "FAILED", "CANCELLED", "NOTFOUND":
		return vpos.Failure(vpos.Err3DSFailed, nzs(cb["reason"], "3D ödeme tamamlanmadı ("+st+")"), "STATUS_"+st, r)
	default:
		r.Ambiguous, r.Status, r.ErrorKind, r.Message = true, vpos.StatusError, vpos.ErrTechnical, "Ödeal durumu belirsiz: "+st
		return &r
	}
}

func idBody(f vpos.FollowUp) map[string]any {
	if f.Refs["externalId"] != "" || f.Refs["id"] == "" {
		return map[string]any{"externalId": nzs(f.Refs["externalId"], f.OrderID)}
	}
	return map[string]any{"id": json.Number(f.Refs["id"])}
}

func (a *Adapter) op(ctx context.Context, env *vpos.Env, path string, b map[string]any) *vpos.TxResult {
	m, err := a.call(ctx, env, path, b)
	if err != nil {
		return vpos.FromError(err)
	}
	return classify(m, vpos.TxResult{Refs: map[string]string{}})
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.op(ctx, env, "/vpos/cancel", idBody(req.FollowUp))
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	b := idBody(req.FollowUp)
	b["amount"], b["reasonType"] = json.Number(vpos.Decimal(req.Amount)), "REQUESTEDBYCUSTOMER"
	return a.op(ctx, env, "/vpos/refund", b)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	b := idBody(req.FollowUp)
	if id, ok := b["id"].(json.Number); ok {
		b["id"] = string(id) // check-status id'yi metin olarak alır
	}
	m, err := a.call(ctx, env, "/vpos/check-status", b)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	sr := &vpos.SearchResult{State: vpos.SearchUnknown, AuthCode: vpos.JStr(m, "result", "order", "auth_code"), RRN: vpos.JStr(m, "result", "order", "reference_id"),
		Message: msgOf(m), Raw: vpos.Redact(m)}
	switch strings.ToUpper(strings.ReplaceAll(vpos.JStr(m, "result", "payment_status"), "_", " ")) {
	case "COMPLETED":
		sr.Found, sr.State = true, vpos.SearchApproved
	case "FAILED":
		sr.Found, sr.State = true, vpos.SearchDeclined
	case "CANCELLED":
		sr.Found, sr.State = true, vpos.SearchCancelled
	case "REFUND":
		sr.Found, sr.State = true, vpos.SearchRefunded
	case "PARTIAL REFUND":
		sr.Found, sr.State = true, vpos.SearchPartiallyRefunded
	case "PENDING":
		sr.Found, sr.State = true, vpos.SearchPending
	case "NOTFOUND":
	default:
		if vpos.LooksLikeAuthError(sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
	}
	return sr
}
