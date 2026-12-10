package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"paymentgateway/pkg/httpx"
)

// Cloudflare Turnstile (bot doğrulaması). Site anahtarı formlara gömülür; gizli anahtarla sunucu tarafında doğrulanır.
// Belgeler: https://developers.cloudflare.com/turnstile/get-started/server-side-validation/
const (
	turnstileScript    = "https://challenges.cloudflare.com/turnstile/v0/api.js"
	turnstileOrigin    = "https://challenges.cloudflare.com"
	turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	turnstileField     = "cf-turnstile-response"
)

type turnstile struct {
	siteKey, secret string
	verifyURL       string
	client          *http.Client
}

func newTurnstile(siteKey, secret string) *turnstile {
	if siteKey == "" || secret == "" {
		return nil // yapılandırılmamış: doğrulama kapalı
	}
	return &turnstile{siteKey: siteKey, secret: secret, verifyURL: turnstileVerifyURL, client: &http.Client{Timeout: 8 * time.Second}}
}

// verify formdaki Turnstile yanıtını Cloudflare'e doğrulatır. Ağ hatasında da false döner (fail-closed):
// doğrulanamayan istek bot kaydı olabilir; kullanıcı formu tekrar gönderebilir.
func (t *turnstile) verify(ctx context.Context, token, ip string) (bool, []string) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 2048 {
		return false, []string{"missing-input-response"}
	}
	form := url.Values{"secret": {t.secret}, "response": {token}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return false, []string{"request-error"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := t.client.Do(req)
	if err != nil {
		return false, []string{"network-error"}
	}
	defer res.Body.Close()
	var out struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 1<<16)).Decode(&out); err != nil {
		return false, []string{"bad-response"}
	}
	return out.Success, out.ErrorCodes
}

// humanCheck Turnstile açıksa formu doğrular. false dönerse çağıran formu hata mesajıyla yeniden göstermelidir.
func (m *Module) humanCheck(r *http.Request) bool {
	if m.ts == nil {
		return true
	}
	ip := httpx.ClientIPFrom(r.Context())
	ok, codes := m.ts.verify(r.Context(), r.PostFormValue(turnstileField), ip)
	if !ok {
		m.log.Warn("turnstile doğrulaması başarısız", "path", r.URL.Path, "ip", ip, "codes", codes)
	}
	return ok
}

// turnstileForms Turnstile widget'ının gösterildiği (ve POST'ta doğrulandığı) şablonlar.
var turnstileForms = map[string]bool{"register": true, "forgot": true}

const humanCheckFailed = "Robot olmadığınız doğrulanamadı. Lütfen doğrulamayı tamamlayıp tekrar deneyin."
