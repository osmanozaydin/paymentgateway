// Package e2e, SSO'yu (kayıt/giriş/MFA/OIDC) API'nin JWT doğrulayıcısıyla birlikte uçtan uca sınar.
// Çalıştırmak için PGW_TEST_DB gerekir (yoksa atlanır).
package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/sso/adminapi"
	"paymentgateway/internal/sso/identity"
	"paymentgateway/internal/sso/oidc"
	"paymentgateway/internal/sso/web"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/mailx"
	"paymentgateway/pkg/kernel"
)

const redirectURI = "http://panel.test/auth/callback"

type env struct {
	t      *testing.T
	srv    *httptest.Server
	ids    *identity.Service
	prov   *oidc.Provider
	db     *dbx.DB
	client *http.Client
}

// opts varsayılan dışı SSO ayarları (bot korumaları vb.).
type opts struct {
	requireEmailVerification bool
	registerPerHour          int
	mail                     identity.Mailer
}

func setup(t *testing.T) *env { return setupWith(t, opts{}) }

func setupWith(t *testing.T, o opts) *env {
	t.Helper()
	base := os.Getenv("PGW_TEST_DB")
	if base == "" {
		t.Skip("PGW_TEST_DB tanımlı değil; SSO entegrasyon testi atlandı")
	}
	ctx := context.Background()
	schema := fmt.Sprintf("s_%d", time.Now().UnixNano())
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `create schema `+schema); err != nil {
		t.Fatal(err)
	}
	admin.Close()
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	db, err := dbx.Open(ctx, base+sep+"pool_max_conns=1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `set search_path to `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		if a, err := pgxpool.New(ctx, base); err == nil {
			_, _ = a.Exec(ctx, `drop schema `+schema+` cascade`)
			a.Close()
		}
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	secret, _ := cryptox.NewSecretBox("1:"+strings.Repeat("cd", 32), 1)
	router := httpx.NewRouter(log)
	router.Use(httpx.RequestID(0), httpx.Recover(log))
	srv := httptest.NewUnstartedServer(router)
	srv.Start()
	t.Cleanup(srv.Close)

	var mail identity.Mailer = mailx.New(mailx.Config{})
	if o.mail != nil {
		mail = o.mail
	}
	ids := identity.NewService(db, secret, mail, log, srv.URL)
	keys := oidc.NewKeys(db, secret)
	prov := oidc.NewProvider(oidc.Config{Issuer: srv.URL, Audience: []string{"pgw-api", "pgw-sso"}, RequireStaffMFA: true, RequireEmailVerification: o.requireEmailVerification}, db, ids, keys, log)
	idMod := &identity.Module{Svc: ids, Log: log}
	oidcMod := &oidc.Module{P: prov, Keys: keys, Clients: []oidc.ClientSeed{
		{Secret: "panel-secret", Client: oidc.Client{ClientID: "console-panel", Name: "Panel", Requires: "tenant", RedirectURIs: []string{redirectURI}, PostLogoutURIs: []string{"http://panel.test/"}}},
		{Secret: "admin-secret", Client: oidc.Client{ClientID: "console-admin", Name: "Admin", Requires: "staff", RedirectURIs: []string{"http://admin.test/auth/callback"}}},
	}}
	webMod := web.NewModule(ids, prov, web.Config{RequireStaffMFA: true, RequireEmailVerification: o.requireEmailVerification, RegisterPerHour: o.registerPerHour}, log)
	apiMod := adminapi.NewModule(ids, prov, keys)
	mods := []kernel.Module{idMod, oidcMod, webMod, apiMod}
	for _, m := range mods {
		if mp, ok := m.(kernel.MigrationsProvider); ok {
			if err := dbx.Migrate(ctx, db, log, m.Name(), mp.Migrations()); err != nil {
				t.Fatalf("migrasyon %s: %v", m.Name(), err)
			}
		}
	}
	for _, m := range mods {
		if s, ok := m.(kernel.Starter); ok {
			if err := s.Start(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, m := range mods {
		if rp, ok := m.(kernel.RouteProvider); ok {
			rp.Routes(router)
		}
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &env{t: t, srv: srv, ids: ids, prov: prov, db: db, client: client}
}

var csrfRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// login formunu tarayıcı gibi doldurur; dönen yanıtı verir.
func (e *env) login(email, password, returnTo string) *http.Response {
	e.t.Helper()
	res, err := e.client.Get(e.srv.URL + "/login?return_to=" + url.QueryEscape(returnTo))
	if err != nil {
		e.t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	m := csrfRe.FindSubmatch(body)
	if m == nil {
		e.t.Fatalf("csrf alanı bulunamadı: %s", body)
	}
	res, err = e.client.PostForm(e.srv.URL+"/login", url.Values{"csrf": {string(m[1])}, "email": {email}, "password": {password}, "return_to": {returnTo}})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func pkce() (verifier, challenge string) {
	verifier = cryptox.RandomToken(48)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func (e *env) authorizeURL(clientID, redirect, challenge string) string {
	q := url.Values{"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirect}, "scope": {"openid profile email"}, "state": {"st8"}, "nonce": {"n0nce"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	return "/authorize?" + q.Encode()
}

func (e *env) get(path string) *http.Response {
	res, err := e.client.Get(e.srv.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *env) token(clientID, secret string, form url.Values) (int, map[string]any) {
	req, _ := http.NewRequest("POST", e.srv.URL+"/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(clientID, secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

const goodPass = "Str0ng-Passw0rd!"

func (e *env) register(email string) *identity.User {
	u, _, err := e.ids.Register(context.Background(), identity.RegisterInput{Email: email, Password: goodPass, Name: "Test Kişi", Company: "Acme Ltd"})
	if err != nil {
		e.t.Fatalf("kayıt: %v", err)
	}
	return u
}

func codeFrom(t *testing.T, res *http.Response) string {
	t.Helper()
	loc := res.Header.Get("Location")
	u, err := url.Parse(loc)
	if err != nil || u.Query().Get("code") == "" {
		t.Fatalf("yönlendirmede code yok: %d %s", res.StatusCode, loc)
	}
	return u.Query().Get("code")
}

// authorizeCode giriş yapmış tarayıcı için kod alır.
func (e *env) authorizeCode(clientID, redirect, challenge string) string {
	res := e.get(e.authorizeURL(clientID, redirect, challenge))
	defer res.Body.Close()
	return codeFrom(e.t, res)
}

func TestFullOIDCFlowAndAPITokenVerification(t *testing.T) {
	e := setup(t)
	e.register("owner@acme.test")
	verifier, challenge := pkce()
	authz := e.authorizeURL("console-panel", redirectURI, challenge)

	// 1) Oturumsuz authorize → giriş sayfasına yönlendirir (return_to ile)
	res := e.get(authz)
	res.Body.Close()
	if res.StatusCode != 302 || !strings.HasPrefix(res.Header.Get("Location"), "/login?return_to=") {
		t.Fatalf("girişe yönlendirme bekleniyordu: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	// 2) Yanlış parola reddedilir
	res = e.login("owner@acme.test", "yanlis-parola-1", authz)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("yanlış parola 401 olmalı: %d", res.StatusCode)
	}
	// 3) Doğru giriş → return_to'ya (authorize) yönlendirir
	res = e.login("owner@acme.test", goodPass, authz)
	res.Body.Close()
	if res.StatusCode != 303 || res.Header.Get("Location") != authz {
		t.Fatalf("authorize'a dönüş bekleniyordu: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	// 4) authorize → tek kiracı otomatik seçilir, kod verilir
	res = e.get(authz)
	res.Body.Close()
	loc, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != 302 || loc.Query().Get("state") != "st8" || loc.Query().Get("iss") != e.srv.URL || loc.Host != "panel.test" {
		t.Fatalf("code yönlendirmesi hatalı: %d %s", res.StatusCode, loc)
	}
	code := loc.Query().Get("code")

	// 5) Yanlış PKCE verifier reddedilir ve kodu yakar
	st, out := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI}, "code_verifier": {strings.Repeat("x", 50)}})
	if st != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("PKCE hatası bekleniyordu: %d %v", st, out)
	}
	// 6) Yeni kod + doğru istek → tokenlar
	code = e.authorizeCode("console-panel", redirectURI, challenge)
	// yanlış istemci sırrı
	if st, _ := e.token("console-panel", "yanlis", url.Values{"grant_type": {"authorization_code"}, "code": {code}}); st != 401 {
		t.Fatalf("yanlış sır 401 olmalı: %d", st)
	}
	st, out = e.token("console-panel", "panel-secret", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI}, "code_verifier": {verifier}})
	if st != 200 || out["access_token"] == nil || out["id_token"] == nil || out["refresh_token"] == nil {
		t.Fatalf("token yanıtı hatalı: %d %v", st, out)
	}
	// Kod tek kullanımlık
	if st, _ := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI}, "code_verifier": {verifier}}); st != 400 {
		t.Fatalf("kod ikinci kez kullanılamaz: %d", st)
	}

	// 7) API'nin doğrulayıcısı SSO'nun JWKS'i ile access token'ı doğrular
	v := authn.NewVerifier(e.srv.URL, "pgw-api", e.srv.URL+"/.well-known/jwks.json")
	claims, err := v.Verify(context.Background(), out["access_token"].(string))
	if err != nil {
		t.Fatalf("API doğrulayıcısı token'ı reddetti: %v", err)
	}
	if claims.Email != "owner@acme.test" || claims.TenantID == "" || claims.TenantRole != "owner" || claims.TenantName != "Acme Ltd" {
		t.Fatalf("claim'ler hatalı: %+v", claims)
	}
	// Başka audience ile doğrulama başarısız olmalı
	if _, err := authn.NewVerifier(e.srv.URL, "baska", e.srv.URL+"/.well-known/jwks.json").Verify(context.Background(), out["access_token"].(string)); err == nil {
		t.Fatalf("yanlış audience reddedilmeli")
	}
	// Kurcalanmış token reddedilir
	tok := out["access_token"].(string)
	if _, err := v.Verify(context.Background(), tok[:len(tok)-3]+"abc"); err == nil {
		t.Fatalf("bozuk imza reddedilmeli")
	}

	// 8) Refresh rotasyonu + yeniden kullanım tespiti
	r1 := out["refresh_token"].(string)
	st, out2 := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {r1}})
	if st != 200 || out2["refresh_token"] == nil || out2["refresh_token"] == r1 {
		t.Fatalf("refresh rotasyonu bekleniyordu: %d %v", st, out2)
	}
	r2 := out2["refresh_token"].(string)
	// 10 sn tolerans içinde eşzamanlı çift istek meşrudur (paralel sekmeler)
	if st, dup := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {r1}}); st != 200 || dup["refresh_token"] == nil {
		t.Fatalf("tolerans içindeki tekrar meşru olmalı: %d %v", st, dup)
	}
	// Tolerans süresi geçtikten sonra eski token'ın tekrar kullanımı → tüm aile iptal
	if _, err := e.db.Exec(context.Background(), `update oidc_refresh_tokens set rotated_at = now() - interval '1 minute' where rotated_at is not null`); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {r1}}); st != 400 {
		t.Fatalf("eski refresh reddedilmeli: %d", st)
	}
	if st, _ := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {r2}}); st != 400 {
		t.Fatalf("yeniden kullanım sonrası yeni token da iptal olmalı: %d", st)
	}

	// 9) Kayıtsız redirect_uri: hata sayfası (yönlendirme yok)
	res = e.get(e.authorizeURL("console-panel", "http://evil.test/cb", challenge))
	res.Body.Close()
	if res.StatusCode != 400 || res.Header.Get("Location") != "" {
		t.Fatalf("kayıtsız redirect_uri 400 sayfası olmalı: %d", res.StatusCode)
	}
	// PKCE olmadan authorize reddedilir
	res = e.get("/authorize?response_type=code&client_id=console-panel&redirect_uri=" + url.QueryEscape(redirectURI) + "&scope=openid")
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "error=invalid_request") {
		t.Fatalf("PKCE zorunlu olmalı: %s", res.Header.Get("Location"))
	}
}

func TestStaffPanelRequiresStaffAndMFA(t *testing.T) {
	e := setup(t)
	e.register("plain@acme.test")
	_, challenge := pkce()
	adminAuthz := e.authorizeURL("console-admin", "http://admin.test/auth/callback", challenge)

	res := e.login("plain@acme.test", goodPass, adminAuthz)
	res.Body.Close()
	res = e.get(adminAuthz)
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("personel olmayan kullanıcı admin panele giremez (403): %d", res.StatusCode)
	}

	// Personel: MFA kurulmadan kod verilmez, kurulum ekranına yönlendirir
	staff, _, err := e.ids.AdminCreate(context.Background(), identity.AdminCreateUser{Email: "staff@pg.test", Name: "Staff", Password: goodPass, PlatformRoles: []string{"admin"}})
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	e.client.Jar = jar
	res = e.login("staff@pg.test", goodPass, adminAuthz)
	res.Body.Close()
	res = e.get(adminAuthz)
	res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Location"), oidc.PathMFASetup) {
		t.Fatalf("MFA kurulumuna yönlendirme bekleniyordu: %s", res.Header.Get("Location"))
	}
	// MFA kur (servis üzerinden) → yeni girişte kod istenir
	secret, _, err := e.ids.BeginMFAEnroll(context.Background(), staff)
	if err != nil {
		t.Fatal(err)
	}
	code, _ := cryptox.TOTPCode(secret, time.Now())
	backup, err := e.ids.ConfirmMFAEnroll(context.Background(), staff, code)
	if err != nil || len(backup) != 10 {
		t.Fatalf("MFA etkinleştirme: %v %v", err, backup)
	}
	jar, _ = cookiejar.New(nil)
	e.client.Jar = jar
	res = e.login("staff@pg.test", goodPass, adminAuthz)
	res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Location"), "/mfa") {
		t.Fatalf("MFA doğrulama ekranı bekleniyordu: %s", res.Header.Get("Location"))
	}
	res = e.get(adminAuthz)
	res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Location"), "/mfa") {
		t.Fatalf("MFA doğrulanmadan kod verilmemeli: %s", res.Header.Get("Location"))
	}
	// Yedek kod ile doğrula (tek kullanımlık)
	if !e.ids.VerifyMFA(context.Background(), staff, backup[0]) {
		t.Fatal("yedek kod kabul edilmeli")
	}
	if e.ids.VerifyMFA(context.Background(), staff, backup[0]) {
		t.Fatal("yedek kod tekrar kullanılamaz")
	}
	// TOTP kodu aynı adımda tekrar kullanılamaz (replay)
	c2, _ := cryptox.TOTPCode(secret, time.Now())
	if e.ids.VerifyMFA(context.Background(), staff, c2) && e.ids.VerifyMFA(context.Background(), staff, c2) {
		t.Fatal("aynı TOTP kodu iki kez kabul edilmemeli")
	}
}

func TestAccountLockoutAfterRepeatedFailures(t *testing.T) {
	e := setup(t)
	e.register("lock@acme.test")
	for i := 0; i < identity.MaxFailedAttempts; i++ {
		res := e.login("lock@acme.test", "yanlis-parola-9", "")
		res.Body.Close()
	}
	res := e.login("lock@acme.test", goodPass, "") // doğru parola bile kilitliyken reddedilir
	res.Body.Close()
	if res.StatusCode != 429 {
		t.Fatalf("hesap kilitli olmalı (429): %d", res.StatusCode)
	}
}

func TestPasswordPolicyAndDuplicateEmail(t *testing.T) {
	e := setup(t)
	_, _, err := e.ids.Register(context.Background(), identity.RegisterInput{Email: "a@b.test", Password: "kisa", Name: "Ad Soyad", Company: "Şirket"})
	if err == nil {
		t.Fatal("kısa parola reddedilmeli")
	}
	e.register("dup@acme.test")
	_, _, err = e.ids.Register(context.Background(), identity.RegisterInput{Email: "DUP@acme.test", Password: goodPass, Name: "Ad Soyad", Company: "Şirket"})
	if err == nil {
		t.Fatal("aynı e-posta (büyük/küçük harf farkıyla) tekrar kaydedilemez")
	}
}

func TestTeamInviteAndTenantSelection(t *testing.T) {
	e := setup(t)
	owner := e.register("boss@acme.test")
	ms, _ := e.ids.Repo().MembershipsOf(context.Background(), owner.ID)
	tenantID := ms[0].TenantID
	link, err := e.ids.Invite(context.Background(), tenantID, owner.Email, "dev@acme.test", "developer")
	if err != nil || !strings.Contains(link, "/invite?token=") {
		t.Fatalf("davet: %v %s", err, link)
	}
	token := strings.SplitN(link, "token=", 2)[1]
	dev, err := e.ids.AcceptInvite(context.Background(), token, "Dev Kişi", goodPass)
	if err != nil {
		t.Fatalf("davet kabul: %v", err)
	}
	// aynı davet ikinci kez kabul edilemez
	if _, err := e.ids.AcceptInvite(context.Background(), token, "Dev Kişi", goodPass); err == nil {
		t.Fatal("davet tek kullanımlık olmalı")
	}
	role, _ := e.ids.Repo().MemberRole(context.Background(), tenantID, dev.ID)
	if role != "developer" {
		t.Fatalf("rol developer olmalı: %s", role)
	}
	// hesap sahibinin rolü değiştirilemez
	if err := e.ids.SetMemberRole(context.Background(), tenantID, owner.ID, "viewer"); err == nil {
		t.Fatal("owner rolü değiştirilemez")
	}
	if err := e.ids.SetMemberRole(context.Background(), tenantID, dev.ID, "finance"); err != nil {
		t.Fatal(err)
	}
	// İkinci kiracıya da üye olan kullanıcı: authorize hesap seçtirir
	other := e.register("other@x.test")
	oms, _ := e.ids.Repo().MembershipsOf(context.Background(), other.ID)
	link2, _ := e.ids.Invite(context.Background(), tenantID, owner.Email, "other@x.test", "viewer")
	if _, err := e.ids.AcceptInvite(context.Background(), strings.SplitN(link2, "token=", 2)[1], "", goodPass); err != nil {
		t.Fatalf("mevcut kullanıcı davet kabul: %v", err)
	}
	_ = oms
	_, challenge := pkce()
	authz := e.authorizeURL("console-panel", redirectURI, challenge)
	res := e.login("other@x.test", goodPass, authz)
	res.Body.Close()
	res = e.get(authz)
	res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Location"), oidc.PathSelectTenant) {
		t.Fatalf("hesap seçimi bekleniyordu (2 üyelik): %s", res.Header.Get("Location"))
	}
}

func TestOpenRedirectIsBlocked(t *testing.T) {
	e := setup(t)
	e.register("r@acme.test")
	res := e.login("r@acme.test", goodPass, "//evil.test/x")
	res.Body.Close()
	if loc := res.Header.Get("Location"); strings.Contains(loc, "evil.test") {
		t.Fatalf("harici return_to kabul edilmemeli: %s", loc)
	}
}
