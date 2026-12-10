// Package oidc, SSO'nun OpenID Connect sağlayıcısıdır: authorization code + PKCE (S256), refresh token rotasyonu
// (yeniden kullanım tespitiyle), ES256 imzalı JWT'ler, JWKS, userinfo ve RP-initiated logout.
package oidc

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"paymentgateway/internal/sso/identity"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const (
	SessionCookie = "pgw_sid"
	AccessTTL     = 10 * time.Minute
	RefreshTTL    = 14 * 24 * time.Hour
	CodeTTL       = 60 * time.Second
)

// Ekran yolları (web modülü uygular).
const (
	PathLogin        = "/login"
	PathMFA          = "/mfa"
	PathSelectTenant = "/select-tenant"
	PathChangePw     = "/account/password"
	PathMFASetup     = "/account/mfa"
	PathVerifyEmail  = "/verify-email"
)

type Client struct {
	ClientID       string   `db:"client_id" json:"clientId"`
	Name           string   `db:"name" json:"name"`
	SecretHash     string   `db:"secret_hash" json:"-"`
	RedirectURIs   []string `db:"redirect_uris" json:"redirectUris"`
	PostLogoutURIs []string `db:"post_logout_uris" json:"postLogoutUris"`
	Requires       string   `db:"requires" json:"requires"` // any | tenant | staff
}

// Config OIDC sağlayıcı ayarları.
type Config struct {
	Issuer          string
	Audience        []string // erişim token'ı audience listesi
	RequireStaffMFA bool
	SecureCookie    bool
	// AdminURL yönetim paneli; üye işyeri olmayan personel müşteri paneline gelirse buraya yönlendirilir.
	AdminURL string
	// RequireEmailVerification açıksa e-postası doğrulanmamış kullanıcıya token verilmez (yeni kayıtlar önce bağlantıya tıklamalı).
	RequireEmailVerification bool
}

// Provider OpenID Connect sağlayıcısıdır.
type Provider struct {
	cfg  Config
	db   *dbx.DB
	ids  *identity.Service
	keys *Keys
	log  *slog.Logger
}

func NewProvider(cfg Config, db *dbx.DB, ids *identity.Service, keys *Keys, log *slog.Logger) *Provider {
	return &Provider{cfg: cfg, db: db, ids: ids, keys: keys, log: log}
}

func (p *Provider) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

// ---------- İstemci kayıt defteri ----------

// UpsertClient istemciyi oluşturur/günceller. secret boşsa mevcut sır korunur (yeni istemcide public olur).
func (p *Provider) UpsertClient(ctx context.Context, c Client, secret string) error {
	hash := c.SecretHash
	if secret != "" {
		hash = cryptox.SHA256Hex(secret)
	}
	if c.RedirectURIs == nil {
		c.RedirectURIs = []string{}
	}
	if c.PostLogoutURIs == nil {
		c.PostLogoutURIs = []string{}
	}
	_, err := p.db.Exec(ctx, `insert into oidc_clients (client_id, name, secret_hash, redirect_uris, post_logout_uris, requires) values ($1,$2,$3,$4,$5,$6)
		on conflict (client_id) do update set name = excluded.name, redirect_uris = excluded.redirect_uris, post_logout_uris = excluded.post_logout_uris, requires = excluded.requires,
		secret_hash = case when $3 <> '' then $3 else oidc_clients.secret_hash end, updated_at = now()`,
		c.ClientID, c.Name, hash, c.RedirectURIs, c.PostLogoutURIs, c.Requires)
	return err
}

func (p *Provider) client(ctx context.Context, id string) (*Client, error) {
	return dbx.One[Client](ctx, p.db, `select client_id, name, secret_hash, redirect_uris, post_logout_uris, requires from oidc_clients where client_id = $1`, id)
}

// ---------- Claims / token üretimi ----------

type claims struct {
	jwt.RegisteredClaims
	Azp           string   `json:"azp,omitempty"`
	Nonce         string   `json:"nonce,omitempty"`
	AuthTime      int64    `json:"auth_time,omitempty"`
	AMR           []string `json:"amr,omitempty"`
	Email         string   `json:"email,omitempty"`
	EmailVerified *bool    `json:"email_verified,omitempty"`
	Name          string   `json:"name,omitempty"`
	Roles         []string `json:"roles,omitempty"`
	TenantID      string   `json:"tid,omitempty"`
	TenantName    string   `json:"tname,omitempty"`
	TenantRole    string   `json:"trole,omitempty"`
	Scope         string   `json:"scope,omitempty"`
	SID           string   `json:"sid,omitempty"`
}

// Subject kullanıcı + aktif kiracı bağlamıdır.
type subject struct {
	user       *identity.User
	tenantID   string
	tenantName string
	tenantRole string
}

func (p *Provider) subjectFor(ctx context.Context, userID, tenantID string) (*subject, error) {
	u, err := p.ids.Repo().UserByID(ctx, userID)
	if err != nil || u.Status != "active" {
		return nil, fmt.Errorf("kullanıcı geçersiz")
	}
	if p.cfg.RequireEmailVerification && !u.EmailVerified {
		return nil, fmt.Errorf("e-posta adresi doğrulanmamış")
	}
	s := &subject{user: u}
	if tenantID != "" {
		ms, err := p.ids.Repo().MembershipsOf(ctx, userID)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			if m.TenantID == tenantID {
				s.tenantID, s.tenantName, s.tenantRole = m.TenantID, m.TenantName, m.Role
			}
		}
		if s.tenantID == "" && !u.IsStaff() {
			return nil, fmt.Errorf("üyelik kaldırılmış")
		}
	}
	return s, nil
}

func (p *Provider) sign(c claims) (string, error) {
	kid, key := p.keys.Active()
	t := jwt.NewWithClaims(jwt.SigningMethodES256, c)
	t.Header["kid"] = kid
	return t.SignedString(key)
}

func (p *Provider) accessToken(s *subject, clientID, scope, sid string) (string, error) {
	now := time.Now()
	return p.sign(claims{
		RegisteredClaims: jwt.RegisteredClaims{Issuer: p.cfg.Issuer, Subject: s.user.ID, Audience: p.cfg.Audience, ID: idgen.New("jti"),
			IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(AccessTTL))},
		Azp: clientID, Email: s.user.Email, Name: s.user.Name, Roles: s.user.PlatformRoles, TenantID: s.tenantID, TenantName: s.tenantName, TenantRole: s.tenantRole,
		Scope: scope, SID: sid,
	})
}

func (p *Provider) idToken(s *subject, clientID, nonce string, authTime time.Time, amr []string, sid string) (string, error) {
	now := time.Now()
	ver := s.user.EmailVerified
	return p.sign(claims{
		RegisteredClaims: jwt.RegisteredClaims{Issuer: p.cfg.Issuer, Subject: s.user.ID, Audience: jwt.ClaimStrings{clientID},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))},
		Nonce: nonce, AuthTime: authTime.Unix(), AMR: amr, Email: s.user.Email, EmailVerified: &ver, Name: s.user.Name, Roles: s.user.PlatformRoles,
		TenantID: s.tenantID, TenantName: s.tenantName, TenantRole: s.tenantRole, SID: sid,
	})
}

// VerifyAccessToken kendi imzaladığımız access token'ı doğrular (SSO yönetim API'si için).
func (p *Provider) VerifyAccessToken(token string) (*claims, error) {
	c := &claims{}
	_, err := jwt.ParseWithClaims(token, c, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		pub, ok := p.keys.Public(kid)
		if !ok {
			return nil, fmt.Errorf("bilinmeyen anahtar")
		}
		return pub, nil
	}, jwt.WithValidMethods([]string{"ES256"}), jwt.WithIssuer(p.cfg.Issuer), jwt.WithAudience("pgw-sso"), jwt.WithExpirationRequired(), jwt.WithLeeway(5*time.Second))
	return c, err
}

// AccessClaims yönetim API'sinin ihtiyaç duyduğu alanları dışa açar.
type AccessClaims struct {
	UserID     string
	Email      string
	Roles      []string
	TenantID   string
	TenantRole string
}

func (p *Provider) Authenticate(r *http.Request) (*AccessClaims, error) {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || tok == "" {
		return nil, httpx.Unauthorized("Bearer token gerekli")
	}
	c, err := p.VerifyAccessToken(tok)
	if err != nil {
		return nil, httpx.Unauthorized("Geçersiz veya süresi dolmuş token")
	}
	return &AccessClaims{UserID: c.Subject, Email: c.Email, Roles: c.Roles, TenantID: c.TenantID, TenantRole: c.TenantRole}, nil
}

// ---------- Uç noktalar ----------

// Routes: /.well-known/*, /authorize, /token, /userinfo, /logout
func (p *Provider) Routes(r *httpx.Router) {
	r.GET("/.well-known/openid-configuration", p.discovery)
	r.GET("/.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Cache-Control", "public, max-age=300")
		httpx.JSON(w, http.StatusOK, map[string]any{"keys": p.keys.JWKS()})
		return nil
	})
	r.GET("/authorize", p.authorize)
	r.POST("/token", p.token)
	r.GET("/userinfo", p.userinfo)
	r.POST("/userinfo", p.userinfo)
	r.GET("/logout", p.logout)
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) error {
	is := p.cfg.Issuer
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.JSON(w, http.StatusOK, map[string]any{
		"issuer": is, "authorization_endpoint": is + "/authorize", "token_endpoint": is + "/token", "userinfo_endpoint": is + "/userinfo",
		"jwks_uri": is + "/.well-known/jwks.json", "end_session_endpoint": is + "/logout",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"ES256"},
		"scopes_supported": []string{"openid", "profile", "email", "offline_access"}, "code_challenge_methods_supported": []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post", "none"},
		"claims_supported": []string{"sub", "iss", "aud", "exp", "iat", "auth_time", "nonce", "email", "email_verified", "name", "roles", "tid", "tname", "trole", "amr", "sid"},
		"authorization_response_iss_parameter_supported": true,
	})
	return nil
}

func htmlError(w http.ResponseWriter, status int, title, msg string) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><body style="font-family:system-ui;max-width:460px;margin:15vh auto;padding:0 20px;color:#0f172a"><h2>%s</h2><p style="color:#475467">%s</p></body>`,
		template_escape(title), template_escape(title), template_escape(msg))
	return nil
}

func template_escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func redirectErr(w http.ResponseWriter, r *http.Request, redirectURI, state, code, desc string, issuer string) {
	u, _ := url.Parse(redirectURI)
	q := u.Query()
	q.Set("error", code)
	if desc != "" {
		q.Set("error_description", desc)
	}
	if state != "" {
		q.Set("state", state)
	}
	q.Set("iss", issuer)
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	clientID, redirectURI, state := q.Get("client_id"), q.Get("redirect_uri"), q.Get("state")
	cl, err := p.client(r.Context(), clientID)
	if err != nil {
		return htmlError(w, 400, "Geçersiz istek", "Bilinmeyen istemci.")
	}
	if !slices.Contains(cl.RedirectURIs, redirectURI) { // tam eşleşme zorunlu
		return htmlError(w, 400, "Geçersiz istek", "redirect_uri kayıtlı değil.")
	}
	fail := func(code, desc string) error { redirectErr(w, r, redirectURI, state, code, desc, p.cfg.Issuer); return nil }
	if q.Get("response_type") != "code" {
		return fail("unsupported_response_type", "yalnızca response_type=code desteklenir")
	}
	challenge := q.Get("code_challenge")
	if q.Get("code_challenge_method") != "S256" || len(challenge) < 43 || len(challenge) > 128 {
		return fail("invalid_request", "PKCE (code_challenge_method=S256) zorunludur")
	}
	scope := q.Get("scope")
	if !slices.Contains(strings.Fields(scope), "openid") {
		return fail("invalid_scope", "scope 'openid' içermeli")
	}

	// Oturum
	cookie, _ := r.Cookie(SessionCookie)
	var raw string
	if cookie != nil {
		raw = cookie.Value
	}
	sess, user, err := p.ids.SessionUser(r.Context(), raw)
	if err != nil {
		return err
	}
	login := func(path string) error {
		http.Redirect(w, r, path+"?return_to="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return nil
	}
	if sess == nil || user == nil || q.Get("prompt") == "login" {
		if q.Get("prompt") == "none" {
			return fail("login_required", "")
		}
		if q.Get("prompt") == "login" && sess != nil {
			// yeniden kimlik doğrulama istendi: mevcut oturumu kapat
			p.ids.RevokeSession(r.Context(), raw)
			q.Del("prompt")
			r.URL.RawQuery = q.Encode()
		}
		return login(PathLogin)
	}
	if user.MustChangePassword {
		return login(PathChangePw)
	}
	if p.cfg.RequireEmailVerification && !user.EmailVerified {
		return login(PathVerifyEmail)
	}
	if user.TOTPEnabled && !sess.MFAVerified {
		return login(PathMFA)
	}
	if user.IsStaff() && !user.TOTPEnabled && p.cfg.RequireStaffMFA {
		return login(PathMFASetup)
	}
	switch cl.Requires {
	case "staff":
		if !user.IsStaff() {
			return htmlError(w, 403, "Erişim engellendi", "Bu panel yalnızca platform personeli içindir.")
		}
	case "tenant":
		ms, err := p.ids.Repo().MembershipsOf(r.Context(), user.ID)
		if err != nil {
			return err
		}
		if len(ms) == 0 {
			if user.IsStaff() && p.cfg.AdminURL != "" {
				// Platform personeli yanlışlıkla müşteri paneline geldi: yönetim paneline gönder.
				http.Redirect(w, r, p.cfg.AdminURL, http.StatusFound)
				return nil
			}
			return htmlError(w, 403, "Üye işyeri hesabı bulunamadı",
				"Bu kullanıcıya bağlı bir firma hesabı yok. Firma hesabı açmak için kayıt olun ya da ekibinizden davet isteyin.")
		}
		if strings.Contains(q.Get("prompt"), "select_account") && len(ms) > 1 {
			// Hesap değiştirme: aktif kiracıyı temizle ve seçim ekranına gönder.
			_ = p.ids.Repo().SetSessionTenant(r.Context(), sess.IDHash, "")
			q.Del("prompt")
			r.URL.RawQuery = q.Encode()
			return login(PathSelectTenant)
		}
		if sess.ActiveTenantID == nil {
			return login(PathSelectTenant)
		}
	}
	tenantID := ""
	if sess.ActiveTenantID != nil {
		tenantID = *sess.ActiveTenantID
	}
	amr := []string{"pwd"}
	if user.TOTPEnabled {
		amr = append(amr, "otp")
	}
	code := cryptox.RandomToken(32)
	_, err = p.db.Exec(r.Context(), `insert into oidc_codes (code_hash, client_id, user_id, tenant_id, session_hash, redirect_uri, code_challenge, nonce, scope, amr, expires_at)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, cryptox.SHA256Hex(code), cl.ClientID, user.ID, tenantID, sess.IDHash, redirectURI, challenge, q.Get("nonce"), scope, amr, time.Now().Add(CodeTTL))
	if err != nil {
		return err
	}
	u, _ := url.Parse(redirectURI)
	rq := u.Query()
	rq.Set("code", code)
	if state != "" {
		rq.Set("state", state)
	}
	rq.Set("iss", p.cfg.Issuer)
	u.RawQuery = rq.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
	return nil
}

func writeTokenErr(w http.ResponseWriter, status int, code, desc string) error {
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, status, map[string]string{"error": code, "error_description": desc})
	return nil
}

func (p *Provider) authClient(r *http.Request) (*Client, error) {
	id, secret, basic := r.BasicAuth()
	if basic {
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	cl, err := p.client(r.Context(), id)
	if err != nil {
		cryptox.DummyVerify(secret)
		return nil, fmt.Errorf("invalid_client")
	}
	if cl.SecretHash != "" && !cryptox.Equal(cryptox.SHA256Hex(secret), cl.SecretHash) {
		return nil, fmt.Errorf("invalid_client")
	}
	return cl, nil
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := r.ParseForm(); err != nil {
		return writeTokenErr(w, 400, "invalid_request", "form okunamadı")
	}
	cl, err := p.authClient(r)
	if err != nil {
		return writeTokenErr(w, 401, "invalid_client", "istemci doğrulanamadı")
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		return p.grantCode(w, r, cl)
	case "refresh_token":
		return p.grantRefresh(w, r, cl)
	}
	return writeTokenErr(w, 400, "unsupported_grant_type", "authorization_code veya refresh_token")
}

type codeRow struct {
	ClientID      string    `db:"client_id"`
	UserID        string    `db:"user_id"`
	TenantID      string    `db:"tenant_id"`
	SessionHash   string    `db:"session_hash"`
	RedirectURI   string    `db:"redirect_uri"`
	CodeChallenge string    `db:"code_challenge"`
	Nonce         string    `db:"nonce"`
	Scope         string    `db:"scope"`
	AuthTime      time.Time `db:"auth_time"`
	AMR           []string  `db:"amr"`
}

func pkceOK(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return cryptox.Equal(base64.RawURLEncoding.EncodeToString(sum[:]), challenge)
}

func (p *Provider) grantCode(w http.ResponseWriter, r *http.Request, cl *Client) error {
	code := r.PostForm.Get("code")
	// Kod tek kullanımlıktır: atomik tüketim.
	row, err := dbx.One[codeRow](r.Context(), p.db, `update oidc_codes set used_at = now() where code_hash = $1 and used_at is null and expires_at > now()
		returning client_id, user_id, tenant_id, session_hash, redirect_uri, code_challenge, nonce, scope, auth_time, amr`, cryptox.SHA256Hex(code))
	if err != nil {
		return writeTokenErr(w, 400, "invalid_grant", "kod geçersiz, kullanılmış veya süresi dolmuş")
	}
	if row.ClientID != cl.ClientID || row.RedirectURI != r.PostForm.Get("redirect_uri") || !pkceOK(r.PostForm.Get("code_verifier"), row.CodeChallenge) {
		return writeTokenErr(w, 400, "invalid_grant", "istemci, redirect_uri veya PKCE doğrulaması başarısız")
	}
	sub, err := p.subjectFor(r.Context(), row.UserID, row.TenantID)
	if err != nil {
		return writeTokenErr(w, 400, "invalid_grant", err.Error())
	}
	return p.issue(w, r, cl, sub, row.Scope, row.Nonce, row.AuthTime, row.AMR, row.SessionHash, idgen.New("fam"))
}

func (p *Provider) issue(w http.ResponseWriter, r *http.Request, cl *Client, sub *subject, scope, nonce string, authTime time.Time, amr []string, sessionHash, family string) error {
	sid := ""
	if len(sessionHash) >= 16 {
		sid = sessionHash[:16]
	}
	at, err := p.accessToken(sub, cl.ClientID, scope, sid)
	if err != nil {
		return err
	}
	out := map[string]any{"access_token": at, "token_type": "Bearer", "expires_in": int(AccessTTL.Seconds()), "scope": scope}
	if slices.Contains(strings.Fields(scope), "openid") {
		if out["id_token"], err = p.idToken(sub, cl.ClientID, nonce, authTime, amr, sid); err != nil {
			return err
		}
	}
	rt := cryptox.RandomToken(32)
	_, err = p.db.Exec(r.Context(), `insert into oidc_refresh_tokens (token_hash, family_id, client_id, user_id, tenant_id, session_hash, scope, amr, expires_at) values ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		cryptox.SHA256Hex(rt), family, cl.ClientID, sub.user.ID, sub.tenantID, sessionHash, scope, amr, time.Now().Add(RefreshTTL))
	if err != nil {
		return err
	}
	out["refresh_token"] = rt
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	httpx.JSON(w, http.StatusOK, out)
	return nil
}

type refreshRow struct {
	FamilyID    string   `db:"family_id"`
	ClientID    string   `db:"client_id"`
	UserID      string   `db:"user_id"`
	TenantID    string   `db:"tenant_id"`
	SessionHash string   `db:"session_hash"`
	Scope       string   `db:"scope"`
	AMR         []string `db:"amr"`
}

func (p *Provider) grantRefresh(w http.ResponseWriter, r *http.Request, cl *Client) error {
	hash := cryptox.SHA256Hex(r.PostForm.Get("refresh_token"))
	// Yeniden kullanım toleransı (10 sn): aynı anda gelen çift istekler (ör. paralel sekmeler) meşru sayılır.
	row, err := dbx.One[refreshRow](r.Context(), p.db, `update oidc_refresh_tokens set rotated_at = coalesce(rotated_at, now())
		where token_hash = $1 and (rotated_at is null or rotated_at > now() - interval '10 seconds') and revoked_at is null and expires_at > now()
		returning family_id, client_id, user_id, tenant_id, session_hash, scope, amr`, hash)
	if err != nil {
		// Tolerans süresi dışında yeniden kullanılmış bir token: çalıntı şüphesi → tüm aileyi iptal et.
		if fam, e2 := dbx.One[refreshRow](r.Context(), p.db, `select family_id, client_id, user_id, tenant_id, session_hash, scope, amr from oidc_refresh_tokens where token_hash = $1 and rotated_at is not null`, hash); e2 == nil {
			_, _ = p.db.Exec(r.Context(), `update oidc_refresh_tokens set revoked_at = now() where family_id = $1 and revoked_at is null`, fam.FamilyID)
			p.log.Warn("refresh token yeniden kullanımı tespit edildi; aile iptal edildi", "user", fam.UserID, "client", fam.ClientID)
		}
		return writeTokenErr(w, 400, "invalid_grant", "refresh token geçersiz")
	}
	if row.ClientID != cl.ClientID {
		return writeTokenErr(w, 400, "invalid_grant", "istemci uyuşmuyor")
	}
	// Oturum kapatılmışsa (logout) refresh de geçersizdir.
	if row.SessionHash != "" {
		var revoked bool
		if err := p.db.QueryRow(r.Context(), `select revoked_at is not null or expires_at < now() from sessions where id_hash = $1`, row.SessionHash).Scan(&revoked); err == nil && revoked {
			return writeTokenErr(w, 400, "invalid_grant", "oturum sonlandırılmış")
		}
	}
	sub, err := p.subjectFor(r.Context(), row.UserID, row.TenantID)
	if err != nil {
		return writeTokenErr(w, 400, "invalid_grant", err.Error())
	}
	return p.issue(w, r, cl, sub, row.Scope, "", time.Now(), row.AMR, row.SessionHash, row.FamilyID)
}

func (p *Provider) userinfo(w http.ResponseWriter, r *http.Request) error {
	c, err := p.VerifyAccessToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if err != nil {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		return httpx.Unauthorized("Geçersiz token")
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"sub": c.Subject, "email": c.Email, "name": c.Name, "roles": c.Roles, "tid": c.TenantID, "tname": c.TenantName, "trole": c.TenantRole})
	return nil
}

func (p *Provider) logout(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	// Oturumu kapat + o oturumdan verilen refresh token'ları iptal et.
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		hash := cryptox.SHA256Hex(c.Value)
		p.ids.RevokeSession(r.Context(), c.Value)
		_, _ = p.db.Exec(r.Context(), `update oidc_refresh_tokens set revoked_at = now() where session_hash = $1 and revoked_at is null`, hash)
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: p.cfg.SecureCookie, SameSite: http.SameSiteLaxMode})
	if target := q.Get("post_logout_redirect_uri"); target != "" {
		// id_token_hint'ten istemciyi bul (imza doğrulanır, süre kontrol edilmez).
		if hint := q.Get("id_token_hint"); hint != "" {
			c := &claims{}
			_, err := jwt.ParseWithClaims(hint, c, func(t *jwt.Token) (any, error) {
				kid, _ := t.Header["kid"].(string)
				pub, ok := p.keys.Public(kid)
				if !ok {
					return nil, fmt.Errorf("bilinmeyen anahtar")
				}
				return pub, nil
			}, jwt.WithValidMethods([]string{"ES256"}), jwt.WithIssuer(p.cfg.Issuer), jwt.WithoutClaimsValidation())
			if err == nil && len(c.Audience) > 0 {
				if cl, err := p.client(r.Context(), c.Audience[0]); err == nil && slices.Contains(cl.PostLogoutURIs, target) {
					u, _ := url.Parse(target)
					if st := q.Get("state"); st != "" {
						qq := u.Query()
						qq.Set("state", st)
						u.RawQuery = qq.Encode()
					}
					http.Redirect(w, r, u.String(), http.StatusFound)
					return nil
				}
			}
		}
	}
	http.Redirect(w, r, "/login?loggedout=1", http.StatusFound)
	return nil
}

// RevokeAllForUser kullanıcının tüm refresh token'larını iptal eder (parola değişimi, hesap devre dışı bırakma).
func (p *Provider) RevokeAllForUser(ctx context.Context, userID string) error {
	_, err := p.db.Exec(ctx, `update oidc_refresh_tokens set revoked_at = now() where user_id = $1 and revoked_at is null`, userID)
	return err
}

// Cleanup süresi dolmuş kod ve token kayıtlarını siler.
func (p *Provider) Cleanup(ctx context.Context) {
	_, _ = p.db.Exec(ctx, `delete from oidc_codes where expires_at < now() - interval '1 hour'`)
	_, _ = p.db.Exec(ctx, `delete from oidc_refresh_tokens where expires_at < now() - interval '1 day'`)
}

