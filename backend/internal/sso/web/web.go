// Package web, SSO'nun kullanıcıya dönük ekranlarını (giriş, kayıt, MFA, hesap seçimi, parola, davet) sunar.
package web

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"

	"paymentgateway/internal/sso/identity"
	"paymentgateway/internal/sso/oidc"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/httpx"
)

//go:embed templates.html
var tplSource string

var tpl = template.Must(template.New("t").Parse(tplSource))

type Panel struct{ Name, URL string }

type Config struct {
	SecureCookie    bool
	RequireStaffMFA bool
	PanelURL        string // müşteri paneli
	AdminURL        string // yönetim paneli
	// Cloudflare Turnstile anahtarları; ikisi de doluysa kayıt ve parola sıfırlama formlarında bot doğrulaması yapılır.
	TurnstileSiteKey, TurnstileSecretKey string
	// RegisterPerHour aynı IP'den saatte en fazla kaç hesap açılabileceği (0 = sınırsız).
	RegisterPerHour int
	// RequireEmailVerification açıksa yeni kayıtlara doğrulama e-postası gider; doğrulanana dek panele geçilemez.
	RequireEmailVerification bool
}

type Module struct {
	ids        *identity.Service
	prov       *oidc.Provider
	cfg        Config
	log        *slog.Logger
	limiter    *httpx.Limiter
	regLimiter *httpx.Limiter // nil = kayıt sınırı kapalı
	ts         *turnstile     // nil = Turnstile kapalı
}

func NewModule(ids *identity.Service, prov *oidc.Provider, cfg Config, log *slog.Logger) *Module {
	m := &Module{ids: ids, prov: prov, cfg: cfg, log: log, limiter: httpx.NewLimiter(0.5, 10), // IP başına ~30/dk, burst 10
		ts: newTurnstile(cfg.TurnstileSiteKey, cfg.TurnstileSecretKey)}
	if cfg.RegisterPerHour > 0 {
		m.regLimiter = httpx.NewLimiter(float64(cfg.RegisterPerHour)/3600, cfg.RegisterPerHour)
	}
	return m
}

// view tüm şablonların ortak veri modeli.
func (m *Module) Name() string { return "web" }

type view struct {
	Title, Nonce, CSRF, ReturnTo, ReturnToEnc string
	Wide                                      bool
	Error, Info                               string
	Fields                                    map[string]string
	Email, Name, Company                      string
	Memberships                               []membershipView
	Token, TenantName, RoleLabel, InviteEmail string
	Existing                                  bool
	User                                      *identity.User
	Panels                                    []Panel
	Forced                                    bool
	Codes                                     []string
	QR                                        template.URL
	Secret                                    string
	Heading, Message, LinkURL, LinkText       string
	TurnstileSiteKey                          string // boş değilse formda Turnstile widget'ı gösterilir
}

type membershipView struct{ TenantID, TenantName, RoleLabel string }

var roleLabels = map[string]string{"owner": "Hesap sahibi", "admin": "Yönetici", "developer": "Geliştirici", "finance": "Finans", "viewer": "Görüntüleyici"}

func (m *Module) render(w http.ResponseWriter, r *http.Request, status int, name string, v *view) {
	nonce := cryptox.RandomToken(12)
	v.Nonce = nonce
	if v.CSRF == "" {
		v.CSRF = m.csrfToken(w, r)
	}
	if v.Fields == nil {
		v.Fields = map[string]string{}
	}
	v.ReturnToEnc = url.QueryEscape(v.ReturnTo)
	csp := "default-src 'none'; style-src 'nonce-" + nonce + "'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'"
	if m.ts != nil && turnstileForms[name] {
		v.TurnstileSiteKey = m.ts.siteKey
		csp += "; script-src 'nonce-" + nonce + "' " + turnstileOrigin + "; frame-src " + turnstileOrigin + "; connect-src " + turnstileOrigin
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", csp)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	if err := tpl.ExecuteTemplate(w, name, v); err != nil {
		m.log.Error("şablon hatası", "tpl", name, "err", err)
	}
}

func (m *Module) message(w http.ResponseWriter, r *http.Request, status int, title, heading, msg, linkURL, linkText string) {
	m.render(w, r, status, "message", &view{Title: title, Heading: heading, Message: msg, LinkURL: linkURL, LinkText: linkText})
}

// ---------- CSRF (double-submit cookie) ----------

const csrfCookie = "pgw_csrf"

func (m *Module) csrfToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) >= 20 {
		return c.Value
	}
	tok := cryptox.RandomToken(24)
	http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: tok, Path: "/", HttpOnly: true, Secure: m.cfg.SecureCookie, SameSite: http.SameSiteLaxMode, MaxAge: 3600 * 12})
	return tok
}

func (m *Module) csrfOK(r *http.Request) bool {
	c, err := r.Cookie(csrfCookie)
	if err != nil || len(c.Value) < 20 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(r.PostFormValue("csrf"))) == 1
}

// safeReturn yalnızca site içi göreli yollara izin verir (open redirect koruması).
func safeReturn(s string) string {
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\\\r\n") {
		return ""
	}
	return s
}

func (m *Module) setSessionCookie(w http.ResponseWriter, raw string) {
	http.SetCookie(w, &http.Cookie{Name: oidc.SessionCookie, Value: raw, Path: "/", HttpOnly: true, Secure: m.cfg.SecureCookie, SameSite: http.SameSiteLaxMode, MaxAge: int(identity.SessionTTL.Seconds())})
}

func (m *Module) session(r *http.Request) (*identity.Session, *identity.User) {
	c, err := r.Cookie(oidc.SessionCookie)
	if err != nil {
		return nil, nil
	}
	s, u, err := m.ids.SessionUser(r.Context(), c.Value)
	if err != nil {
		m.log.Error("oturum okunamadı", "err", err)
		return nil, nil
	}
	return s, u
}

func (m *Module) throttle(w http.ResponseWriter, r *http.Request) bool {
	if !m.limiter.Allow(httpx.ClientIPFrom(r.Context())) {
		m.message(w, r, http.StatusTooManyRequests, "Çok fazla deneme", "Çok fazla deneme", "Lütfen kısa bir süre bekleyip tekrar deneyin.", "", "")
		return false
	}
	return true
}

func errMsg(err error) string {
	he := httpx.AsError(err)
	if he.Status >= 500 {
		return "Beklenmeyen bir hata oluştu. Lütfen tekrar deneyin."
	}
	return he.Message
}

func fieldErrs(err error) map[string]string {
	he := httpx.AsError(err)
	if d, ok := he.Details.(map[string]string); ok {
		return d
	}
	return nil
}

// Routes ekran rotaları.
func (m *Module) Routes(r *httpx.Router) {
	r.GET("/", func(w http.ResponseWriter, req *http.Request) error { http.Redirect(w, req, "/account", http.StatusFound); return nil })
	r.GET("/healthz", func(w http.ResponseWriter, _ *http.Request) error { httpx.JSON(w, 200, map[string]string{"status": "ok"}); return nil })

	r.GET("/login", m.loginGet)
	r.POST("/login", m.loginPost)
	r.GET("/register", m.registerGet)
	r.POST("/register", m.registerPost)
	r.GET("/verify-email", m.verifyEmailGet)
	r.POST("/verify-email/resend", m.verifyEmailResendPost)
	r.GET("/mfa", m.mfaGet)
	r.POST("/mfa", m.mfaPost)
	r.GET("/select-tenant", m.tenantGet)
	r.POST("/select-tenant", m.tenantPost)
	r.GET("/forgot", func(w http.ResponseWriter, req *http.Request) error {
		m.render(w, req, 200, "forgot", &view{Title: "Parolamı unuttum"})
		return nil
	})
	r.POST("/forgot", m.forgotPost)
	r.GET("/reset", func(w http.ResponseWriter, req *http.Request) error {
		m.render(w, req, 200, "reset", &view{Title: "Yeni parola", Token: req.URL.Query().Get("token")})
		return nil
	})
	r.POST("/reset", m.resetPost)
	r.GET("/invite", m.inviteGet)
	r.POST("/invite", m.invitePost)
	r.GET("/account", m.accountGet)
	r.GET("/account/password", m.passwordGet)
	r.POST("/account/password", m.passwordPost)
	r.GET("/account/mfa", m.mfaSetupGet)
	r.POST("/account/mfa", m.mfaSetupPost)
	r.POST("/account/mfa/disable", m.mfaDisablePost)
}

// ---------- Giriş / kayıt ----------

func (m *Module) loginGet(w http.ResponseWriter, r *http.Request) error {
	v := &view{Title: "Giriş yap", ReturnTo: safeReturn(r.URL.Query().Get("return_to"))}
	if r.URL.Query().Get("loggedout") == "1" {
		v.Info = "Çıkış yaptınız."
	}
	if r.URL.Query().Get("reset") == "1" {
		v.Info = "Parolanız güncellendi. Yeni parolanızla giriş yapabilirsiniz."
	}
	if r.URL.Query().Get("invited") == "1" {
		v.Info = "Davet kabul edildi. Giriş yapabilirsiniz."
	}
	// Zaten oturumu varsa doğrudan devam et.
	if _, u := m.session(r); u != nil && v.ReturnTo != "" {
		http.Redirect(w, r, v.ReturnTo, http.StatusFound)
		return nil
	}
	m.render(w, r, 200, "login", v)
	return nil
}

func (m *Module) startSession(w http.ResponseWriter, r *http.Request, u *identity.User, mfaVerified bool) error {
	if c, err := r.Cookie(oidc.SessionCookie); err == nil {
		m.ids.RevokeSession(r.Context(), c.Value) // oturum sabitlemeye (fixation) karşı eskiyi kapat
	}
	raw, err := m.ids.CreateSession(r.Context(), u, httpx.ClientIPFrom(r.Context()), r.UserAgent(), mfaVerified)
	if err != nil {
		return err
	}
	m.setSessionCookie(w, raw)
	return nil
}

func (m *Module) loginPost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	if err := r.ParseForm(); err != nil || !m.csrfOK(r) {
		m.message(w, r, 400, "Geçersiz istek", "Oturum süresi doldu", "Lütfen sayfayı yenileyip tekrar deneyin.", "/login", "Girişe dön")
		return nil
	}
	v := &view{Title: "Giriş yap", ReturnTo: safeReturn(r.PostFormValue("return_to")), Email: r.PostFormValue("email")}
	u, err := m.ids.Authenticate(r.Context(), r.PostFormValue("email"), r.PostFormValue("password"), httpx.ClientIPFrom(r.Context()), r.UserAgent())
	if err != nil {
		v.Error = errMsg(err)
		m.render(w, r, httpx.AsError(err).Status, "login", v)
		return nil
	}
	if err := m.startSession(w, r, u, !u.TOTPEnabled); err != nil {
		return err
	}
	next := v.ReturnTo
	if next == "" {
		next = "/account"
	}
	if u.TOTPEnabled {
		next = "/mfa?return_to=" + url.QueryEscape(next)
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
	return nil
}

func (m *Module) registerGet(w http.ResponseWriter, r *http.Request) error {
	m.render(w, r, 200, "register", &view{Title: "Hesap oluştur", ReturnTo: safeReturn(r.URL.Query().Get("return_to"))})
	return nil
}

func (m *Module) registerPost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	if err := r.ParseForm(); err != nil || !m.csrfOK(r) {
		m.message(w, r, 400, "Geçersiz istek", "Oturum süresi doldu", "Lütfen sayfayı yenileyip tekrar deneyin.", "/register", "Kayıt sayfası")
		return nil
	}
	v := &view{Title: "Hesap oluştur", ReturnTo: safeReturn(r.PostFormValue("return_to")), Email: r.PostFormValue("email"), Name: r.PostFormValue("name"), Company: r.PostFormValue("company")}
	ip := httpx.ClientIPFrom(r.Context())
	// IP başına saatlik hesap sınırı: yalnızca başarılı kayıtlar sayılır (Peek → kayıt → Allow).
	if m.regLimiter != nil && !m.regLimiter.Peek(ip) {
		m.log.Warn("kayıt sınırı aşıldı", "ip", ip)
		v.Error = "Bu ağdan kısa sürede çok fazla hesap oluşturuldu. Lütfen daha sonra tekrar deneyin."
		m.render(w, r, http.StatusTooManyRequests, "register", v)
		return nil
	}
	if r.PostFormValue("terms") != "1" {
		v.Error = "Devam etmek için koşulları kabul etmelisiniz."
		m.render(w, r, 422, "register", v)
		return nil
	}
	if !m.humanCheck(r) {
		v.Error = humanCheckFailed
		m.render(w, r, 422, "register", v)
		return nil
	}
	u, _, err := m.ids.Register(r.Context(), identity.RegisterInput{Email: v.Email, Password: r.PostFormValue("password"), Name: v.Name, Company: v.Company})
	if err != nil {
		v.Fields = fieldErrs(err)
		if v.Fields == nil {
			v.Error = errMsg(err)
		}
		m.render(w, r, httpx.AsError(err).Status, "register", v)
		return nil
	}
	if m.regLimiter != nil {
		m.regLimiter.Allow(ip)
	}
	if err := m.startSession(w, r, u, true); err != nil {
		return err
	}
	next := v.ReturnTo
	if next == "" {
		next = "/account"
	}
	if m.cfg.RequireEmailVerification {
		if err := m.ids.SendEmailVerification(r.Context(), u, ip); err != nil {
			m.log.Error("doğrulama e-postası gönderilemedi", "user", u.ID, "err", err)
		}
		next = "/verify-email?return_to=" + url.QueryEscape(next)
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
	return nil
}

// ---------- E-posta doğrulama ----------

// verifyEmailGet iki iş görür: ?token= ile gelinirse bağlantıyı doğrular; aksi halde oturumdaki kullanıcıya
// "e-postanızı doğrulayın" ekranını (yeniden gönder düğmesiyle) gösterir.
func (m *Module) verifyEmailGet(w http.ResponseWriter, r *http.Request) error {
	if token := r.URL.Query().Get("token"); token != "" {
		if !m.throttle(w, r) {
			return nil
		}
		if _, err := m.ids.VerifyEmail(r.Context(), token, httpx.ClientIPFrom(r.Context())); err != nil {
			he := httpx.AsError(err)
			if he.Status >= 500 {
				return err
			}
			m.message(w, r, he.Status, "Bağlantı geçersiz", "Bağlantı geçersiz", he.Message+" Giriş yaparak yeni bir doğrulama bağlantısı isteyebilirsiniz.", "/verify-email", "Yeni bağlantı iste")
			return nil
		}
		link, text := "/login", "Giriş yap"
		if m.cfg.PanelURL != "" {
			link, text = m.cfg.PanelURL, "Müşteri paneline git"
		}
		m.message(w, r, 200, "E-posta doğrulandı", "E-posta adresiniz doğrulandı", "Hesabınız etkinleştirildi. Artık panele giriş yapabilirsiniz.", link, text)
		return nil
	}
	s, u := m.session(r)
	if s == nil || u == nil {
		http.Redirect(w, r, "/login?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil
	}
	ret := safeReturn(r.URL.Query().Get("return_to"))
	if u.EmailVerified {
		if ret == "" {
			ret = "/account"
		}
		http.Redirect(w, r, ret, http.StatusFound)
		return nil
	}
	v := &view{Title: "E-postanızı doğrulayın", Email: u.Email, ReturnTo: ret}
	if r.URL.Query().Get("sent") == "1" {
		v.Info = "Doğrulama bağlantısı yeniden gönderildi."
	}
	if !m.ids.MailConfigured() {
		v.Error = "E-posta servisi şu anda kullanılamıyor. Lütfen destek ekibiyle iletişime geçin."
	}
	m.render(w, r, 200, "verify_email", v)
	return nil
}

func (m *Module) verifyEmailResendPost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	s, u := m.session(r)
	if s == nil || u == nil || r.ParseForm() != nil || !m.csrfOK(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil
	}
	ret := safeReturn(r.PostFormValue("return_to"))
	if err := m.ids.SendEmailVerification(r.Context(), u, httpx.ClientIPFrom(r.Context())); err != nil {
		he := httpx.AsError(err)
		if he.Status >= 500 {
			return err
		}
		m.render(w, r, he.Status, "verify_email", &view{Title: "E-postanızı doğrulayın", Email: u.Email, ReturnTo: ret, Error: he.Message})
		return nil
	}
	http.Redirect(w, r, "/verify-email?sent=1&return_to="+url.QueryEscape(ret), http.StatusSeeOther)
	return nil
}

// ---------- MFA ----------

func (m *Module) mfaGet(w http.ResponseWriter, r *http.Request) error {
	if s, u := m.session(r); s == nil || u == nil {
		http.Redirect(w, r, "/login", http.StatusFound)
		return nil
	}
	m.render(w, r, 200, "mfa", &view{Title: "İki adımlı doğrulama", ReturnTo: safeReturn(r.URL.Query().Get("return_to"))})
	return nil
}

func (m *Module) mfaPost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	s, u := m.session(r)
	if s == nil || u == nil || r.ParseForm() != nil || !m.csrfOK(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil
	}
	v := &view{Title: "İki adımlı doğrulama", ReturnTo: safeReturn(r.PostFormValue("return_to"))}
	if u.LockedUntil != nil && time.Now().Before(*u.LockedUntil) {
		v.Error = "Çok fazla hatalı deneme. Lütfen daha sonra tekrar deneyin."
		m.render(w, r, 429, "mfa", v)
		return nil
	}
	if !m.ids.VerifyMFA(r.Context(), u, r.PostFormValue("code")) {
		_, _ = m.ids.Repo().RegisterFailure(r.Context(), u.ID, identity.MaxFailedAttempts, identity.LockDuration)
		v.Error = "Kod hatalı veya süresi dolmuş."
		m.render(w, r, 401, "mfa", v)
		return nil
	}
	_ = m.ids.Repo().UnlockUser(r.Context(), u.ID)
	if err := m.ids.MarkMFAVerified(r.Context(), s); err != nil {
		return err
	}
	next := v.ReturnTo
	if next == "" {
		next = "/account"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
	return nil
}

// ---------- Hesap seçimi ----------

func (m *Module) memberships(ctx context.Context, userID string) ([]membershipView, error) {
	ms, err := m.ids.Repo().MembershipsOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]membershipView, len(ms))
	for i, x := range ms {
		out[i] = membershipView{TenantID: x.TenantID, TenantName: x.TenantName, RoleLabel: roleLabels[x.Role]}
	}
	return out, nil
}

func (m *Module) tenantGet(w http.ResponseWriter, r *http.Request) error {
	s, u := m.session(r)
	if s == nil || u == nil {
		http.Redirect(w, r, "/login?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil
	}
	ms, err := m.memberships(r.Context(), u.ID)
	if err != nil {
		return err
	}
	m.render(w, r, 200, "select_tenant", &view{Title: "Hesap seçin", ReturnTo: safeReturn(r.URL.Query().Get("return_to")), Memberships: ms})
	return nil
}

func (m *Module) tenantPost(w http.ResponseWriter, r *http.Request) error {
	s, u := m.session(r)
	if s == nil || u == nil || r.ParseForm() != nil || !m.csrfOK(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil
	}
	if err := m.ids.SetActiveTenant(r.Context(), s, r.PostFormValue("tenant_id")); err != nil {
		m.message(w, r, 403, "Erişim engellendi", "Erişim engellendi", errMsg(err), "/account", "Hesabım")
		return nil
	}
	next := safeReturn(r.PostFormValue("return_to"))
	if next == "" {
		next = "/account"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
	return nil
}

// ---------- Parola sıfırlama ----------

func (m *Module) forgotPost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	if r.ParseForm() != nil || !m.csrfOK(r) {
		m.message(w, r, 400, "Geçersiz istek", "Oturum süresi doldu", "Lütfen sayfayı yenileyip tekrar deneyin.", "/forgot", "Tekrar dene")
		return nil
	}
	if !m.humanCheck(r) {
		m.render(w, r, 422, "forgot", &view{Title: "Parolamı unuttum", Error: humanCheckFailed})
		return nil
	}
	if err := m.ids.RequestPasswordReset(r.Context(), r.PostFormValue("email"), httpx.ClientIPFrom(r.Context())); err != nil {
		m.log.Error("parola sıfırlama isteği", "err", err)
	}
	info := "E-posta adresi kayıtlıysa sıfırlama bağlantısı gönderildi."
	if !m.ids.MailConfigured() {
		info = "E-posta servisi henüz yapılandırılmadı. Lütfen destek ekibiyle iletişime geçin."
	}
	m.render(w, r, 200, "forgot", &view{Title: "Parolamı unuttum", Info: info})
	return nil
}

func (m *Module) resetPost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	if r.ParseForm() != nil || !m.csrfOK(r) {
		m.message(w, r, 400, "Geçersiz istek", "Oturum süresi doldu", "Lütfen bağlantıyı yeniden açın.", "/forgot", "Yeni bağlantı iste")
		return nil
	}
	token := r.PostFormValue("token")
	if err := m.ids.ResetPassword(r.Context(), token, r.PostFormValue("password")); err != nil {
		he := httpx.AsError(err)
		if he.Status == 400 { // belirteç geçersiz
			m.message(w, r, 400, "Bağlantı geçersiz", "Bağlantı geçersiz", he.Message, "/forgot", "Yeni bağlantı iste")
			return nil
		}
		m.message(w, r, he.Status, "Parola reddedildi", "Parola kabul edilmedi", errMsgFields(err)+" Lütfen yeni bir sıfırlama bağlantısı isteyin.", "/forgot", "Yeni bağlantı iste")
		return nil
	}
	http.Redirect(w, r, "/login?reset=1", http.StatusSeeOther)
	return nil
}

func errMsgFields(err error) string {
	for _, v := range fieldErrs(err) {
		return v + "."
	}
	return errMsg(err)
}

// ---------- Davet ----------

func (m *Module) inviteGet(w http.ResponseWriter, r *http.Request) error {
	token := r.URL.Query().Get("token")
	inv, t, err := m.ids.InvitationByToken(r.Context(), token)
	if err != nil {
		m.message(w, r, 400, "Davet geçersiz", "Davet geçersiz", errMsg(err), "/login", "Girişe git")
		return nil
	}
	_, uerr := m.ids.Repo().UserByEmail(r.Context(), inv.Email)
	m.render(w, r, 200, "invite", &view{Title: "Davet", Token: token, TenantName: t.Name, RoleLabel: roleLabels[inv.Role], InviteEmail: inv.Email, Existing: uerr == nil})
	return nil
}

func (m *Module) invitePost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	if r.ParseForm() != nil || !m.csrfOK(r) {
		m.message(w, r, 400, "Geçersiz istek", "Oturum süresi doldu", "Lütfen davet bağlantısını yeniden açın.", "", "")
		return nil
	}
	token := r.PostFormValue("token")
	if _, err := m.ids.AcceptInvite(r.Context(), token, r.PostFormValue("name"), r.PostFormValue("password")); err != nil {
		inv, t, ierr := m.ids.InvitationByToken(r.Context(), token)
		if ierr != nil {
			m.message(w, r, 400, "Davet geçersiz", "Davet geçersiz", errMsg(ierr), "/login", "Girişe git")
			return nil
		}
		_, uerr := m.ids.Repo().UserByEmail(r.Context(), inv.Email)
		m.render(w, r, httpx.AsError(err).Status, "invite", &view{Title: "Davet", Token: token, TenantName: t.Name, RoleLabel: roleLabels[inv.Role], InviteEmail: inv.Email, Existing: uerr == nil, Error: errMsgFields(err)})
		return nil
	}
	http.Redirect(w, r, "/login?invited=1", http.StatusSeeOther)
	return nil
}

// ---------- Hesabım ----------

func (m *Module) requireSession(w http.ResponseWriter, r *http.Request) (*identity.Session, *identity.User) {
	s, u := m.session(r)
	if s == nil || u == nil {
		http.Redirect(w, r, "/login?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil, nil
	}
	if u.TOTPEnabled && !s.MFAVerified {
		http.Redirect(w, r, "/mfa?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil, nil
	}
	if m.cfg.RequireEmailVerification && !u.EmailVerified {
		http.Redirect(w, r, "/verify-email?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil, nil
	}
	return s, u
}

func (m *Module) accountGet(w http.ResponseWriter, r *http.Request) error {
	_, u := m.requireSession(w, r)
	if u == nil {
		return nil
	}
	ms, err := m.memberships(r.Context(), u.ID)
	if err != nil {
		return err
	}
	var panels []Panel
	if len(ms) > 0 && m.cfg.PanelURL != "" {
		panels = append(panels, Panel{"Müşteri paneline git", m.cfg.PanelURL})
	}
	if u.IsStaff() && m.cfg.AdminURL != "" {
		panels = append(panels, Panel{"Yönetim paneline git", m.cfg.AdminURL})
	}
	m.render(w, r, 200, "account", &view{Title: "Hesabım", User: u, Memberships: ms, Panels: panels})
	return nil
}

func (m *Module) passwordGet(w http.ResponseWriter, r *http.Request) error {
	_, u := m.session(r)
	if u == nil {
		http.Redirect(w, r, "/login?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil
	}
	m.render(w, r, 200, "password", &view{Title: "Parolayı değiştir", Forced: u.MustChangePassword, ReturnTo: safeReturn(r.URL.Query().Get("return_to"))})
	return nil
}

func (m *Module) passwordPost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	s, u := m.session(r)
	if s == nil || u == nil || r.ParseForm() != nil || !m.csrfOK(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil
	}
	v := &view{Title: "Parolayı değiştir", Forced: u.MustChangePassword, ReturnTo: safeReturn(r.PostFormValue("return_to"))}
	if err := m.ids.ChangePassword(r.Context(), u, r.PostFormValue("current"), r.PostFormValue("password")); err != nil {
		v.Error = errMsgFields(err)
		m.render(w, r, httpx.AsError(err).Status, "password", v)
		return nil
	}
	_ = m.prov.RevokeAllForUser(r.Context(), u.ID) // konsol oturumları da sonlanır
	fresh, _ := m.ids.Repo().UserByID(r.Context(), u.ID)
	if fresh == nil {
		fresh = u
	}
	if err := m.startSession(w, r, fresh, true); err != nil { // mevcut cihazda oturum açık kalsın
		return err
	}
	next := v.ReturnTo
	if next == "" {
		next = "/account"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
	return nil
}

func (m *Module) mfaSetupGet(w http.ResponseWriter, r *http.Request) error {
	s, u := m.session(r)
	if s == nil || u == nil {
		http.Redirect(w, r, "/login?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil
	}
	v := &view{Title: "İki adımlı doğrulama", User: u, ReturnTo: safeReturn(r.URL.Query().Get("return_to")), Forced: u.IsStaff() && !u.TOTPEnabled && m.cfg.RequireStaffMFA}
	if !u.TOTPEnabled {
		secret, uri, err := m.ids.BeginMFAEnroll(r.Context(), u)
		if err != nil {
			return err
		}
		v.Secret, v.QR = secret, qrDataURI(uri)
	}
	m.render(w, r, 200, "mfa_setup", v)
	return nil
}

func qrDataURI(content string) template.URL {
	png, err := qrcode.Encode(content, qrcode.Medium, 220)
	if err != nil {
		return ""
	}
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))
}

func (m *Module) mfaSetupPost(w http.ResponseWriter, r *http.Request) error {
	if !m.throttle(w, r) {
		return nil
	}
	s, u := m.session(r)
	if s == nil || u == nil || r.ParseForm() != nil || !m.csrfOK(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil
	}
	v := &view{Title: "İki adımlı doğrulama", User: u, ReturnTo: safeReturn(r.PostFormValue("return_to"))}
	codes, err := m.ids.ConfirmMFAEnroll(r.Context(), u, r.PostFormValue("code"))
	if err != nil {
		v.Error = errMsgFields(err)
		v.Forced = u.IsStaff() && m.cfg.RequireStaffMFA
		secret, uri, e2 := m.ids.BeginMFAEnroll(r.Context(), u)
		if e2 == nil {
			v.Secret, v.QR = secret, qrDataURI(uri)
		}
		m.render(w, r, httpx.AsError(err).Status, "mfa_setup", v)
		return nil
	}
	_ = m.ids.MarkMFAVerified(r.Context(), s)
	v.Codes = codes
	v.User = &identity.User{TOTPEnabled: true}
	m.render(w, r, 200, "mfa_setup", v)
	return nil
}

func (m *Module) mfaDisablePost(w http.ResponseWriter, r *http.Request) error {
	s, u := m.session(r)
	if s == nil || u == nil || r.ParseForm() != nil || !m.csrfOK(r) {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil
	}
	if u.IsStaff() && m.cfg.RequireStaffMFA {
		m.message(w, r, 403, "İzin verilmiyor", "İzin verilmiyor", "Platform personeli için iki adımlı doğrulama kapatılamaz.", "/account", "Geri")
		return nil
	}
	if err := m.ids.DisableMFA(r.Context(), u, r.PostFormValue("password")); err != nil {
		m.render(w, r, 422, "mfa_setup", &view{Title: "İki adımlı doğrulama", User: u, Error: errMsgFields(err)})
		return nil
	}
	http.Redirect(w, r, "/account", http.StatusSeeOther)
	return nil
}
