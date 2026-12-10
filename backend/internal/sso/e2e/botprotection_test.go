package e2e

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// fakeMail gönderilen e-postaları bellekte tutar.
type fakeMail struct {
	mu   sync.Mutex
	sent []struct{ to, subject, body string }
}

func (f *fakeMail) Configured() bool { return true }
func (f *fakeMail) Send(_ context.Context, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, struct{ to, subject, body string }{to, subject, body})
	return nil
}
func (f *fakeMail) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }

var verifyLinkRe = regexp.MustCompile(`/verify-email\?token=([A-Za-z0-9_\-]+)`)

func (f *fakeMail) lastToken(t *testing.T) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) == 0 {
		t.Fatal("e-posta gönderilmedi")
	}
	m := verifyLinkRe.FindStringSubmatch(f.sent[len(f.sent)-1].body)
	if m == nil {
		t.Fatalf("doğrulama bağlantısı yok: %s", f.sent[len(f.sent)-1].body)
	}
	return m[1]
}

// registerForm kayıt formunu tarayıcı gibi doldurup gönderir.
func (e *env) registerForm(email, returnTo string) *http.Response {
	e.t.Helper()
	res := e.get("/register?return_to=" + url.QueryEscape(returnTo))
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	m := csrfRe.FindSubmatch(body)
	if m == nil {
		e.t.Fatalf("csrf alanı bulunamadı: %s", body)
	}
	res, err := e.client.PostForm(e.srv.URL+"/register", url.Values{"csrf": {string(m[1])}, "email": {email}, "password": {goodPass},
		"name": {"Test Kişi"}, "company": {"Acme Ltd"}, "terms": {"1"}, "return_to": {returnTo}})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func TestRegisterRequiresEmailVerification(t *testing.T) {
	mail := &fakeMail{}
	e := setupWith(t, opts{requireEmailVerification: true, mail: mail})
	verifier, challenge := pkce()
	authz := e.authorizeURL("console-panel", redirectURI, challenge)

	// Kayıt → doğrulama ekranına yönlendirir ve e-posta gönderir.
	res := e.registerForm("yeni@acme.test", authz)
	res.Body.Close()
	if res.StatusCode != 303 || !strings.HasPrefix(res.Header.Get("Location"), "/verify-email?return_to=") {
		t.Fatalf("doğrulama ekranına yönlendirme bekleniyordu: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if mail.count() != 1 || !strings.Contains(mail.sent[0].to, "yeni@acme.test") {
		t.Fatalf("doğrulama e-postası gönderilmeli: %+v", mail.sent)
	}

	// Doğrulanmadan authorize → kod verilmez, doğrulama ekranına gider.
	res = e.get(authz)
	res.Body.Close()
	if res.StatusCode != 302 || !strings.HasPrefix(res.Header.Get("Location"), "/verify-email?return_to=") {
		t.Fatalf("doğrulanmamış kullanıcı kod almamalı: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	// Hesabım sayfası da doğrulama ekranına gönderir.
	res = e.get("/account")
	res.Body.Close()
	if res.StatusCode != 302 || !strings.HasPrefix(res.Header.Get("Location"), "/verify-email") {
		t.Fatalf("hesap sayfası doğrulama istemeli: %d %s", res.StatusCode, res.Header.Get("Location"))
	}

	// Hemen yeniden gönderim sınırlanır (1 dk).
	res = e.get("/verify-email?return_to=" + url.QueryEscape(authz))
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "yeni@acme.test") {
		t.Fatalf("doğrulama ekranı gösterilmeli: %d", res.StatusCode)
	}
	csrf := csrfRe.FindSubmatch(body)
	res, _ = e.client.PostForm(e.srv.URL+"/verify-email/resend", url.Values{"csrf": {string(csrf[1])}, "return_to": {authz}})
	res.Body.Close()
	if res.StatusCode != 429 || mail.count() != 1 {
		t.Fatalf("1 dk içinde yeniden gönderim reddedilmeli: %d (gönderilen %d)", res.StatusCode, mail.count())
	}

	// Geçersiz bağlantı reddedilir.
	res = e.get("/verify-email?token=gecersiz")
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("geçersiz belirteç 400 olmalı: %d", res.StatusCode)
	}

	// Bağlantı → doğrulanır; tek kullanımlıktır.
	tok := mail.lastToken(t)
	res = e.get("/verify-email?token=" + tok)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("doğrulama başarılı olmalı: %d", res.StatusCode)
	}
	res = e.get("/verify-email?token=" + tok)
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("bağlantı ikinci kez kullanılamamalı: %d", res.StatusCode)
	}

	// Artık authorize kod verir ve token alınır.
	code := e.authorizeCode("console-panel", redirectURI, challenge)
	st, out := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI}, "code_verifier": {verifier}})
	if st != 200 || out["access_token"] == nil {
		t.Fatalf("doğrulanmış kullanıcı token almalı: %d %v", st, out)
	}
}

// Doğrulanmamış hesabın eskiden aldığı refresh token da işe yaramamalı (ör. saldırı sırasında açılmış hesaplar).
func TestUnverifiedUserCannotRefresh(t *testing.T) {
	e := setupWith(t, opts{requireEmailVerification: true, mail: &fakeMail{}})
	e.register("eski@acme.test")
	// Kullanıcıyı geçici olarak doğrulanmış yapıp token al, sonra doğrulamayı geri al.
	if _, err := e.db.Exec(context.Background(), `update users set email_verified = true where email = 'eski@acme.test'`); err != nil {
		t.Fatal(err)
	}
	verifier, challenge := pkce()
	authz := e.authorizeURL("console-panel", redirectURI, challenge)
	res := e.login("eski@acme.test", goodPass, authz)
	res.Body.Close()
	code := e.authorizeCode("console-panel", redirectURI, challenge)
	st, out := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI}, "code_verifier": {verifier}})
	if st != 200 || out["refresh_token"] == nil {
		t.Fatalf("token alınmalıydı: %d %v", st, out)
	}
	if _, err := e.db.Exec(context.Background(), `update users set email_verified = false where email = 'eski@acme.test'`); err != nil {
		t.Fatal(err)
	}
	if st, out := e.token("console-panel", "panel-secret", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {out["refresh_token"].(string)}}); st != 400 {
		t.Fatalf("doğrulanmamış kullanıcı refresh yapamamalı: %d %v", st, out)
	}
}

func TestRegisterLimitPerIP(t *testing.T) {
	e := setupWith(t, opts{registerPerHour: 2})
	for i, email := range []string{"a1@acme.test", "a2@acme.test"} {
		res := e.registerForm(email, "")
		res.Body.Close()
		if res.StatusCode != 303 {
			t.Fatalf("kayıt %d geçmeli: %d", i+1, res.StatusCode)
		}
	}
	// Başarısız denemeler (ör. zaten kayıtlı e-posta) kotadan yemez; ama kota dolduysa yeni kayıt reddedilir.
	res := e.registerForm("a3@acme.test", "")
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 429 || !strings.Contains(string(body), "çok fazla hesap") {
		t.Fatalf("3. kayıt sınıra takılmalı: %d", res.StatusCode)
	}
	var n int
	_ = e.db.QueryRow(context.Background(), `select count(*) from users where email = 'a3@acme.test'`).Scan(&n)
	if n != 0 {
		t.Fatal("sınıra takılan kayıt oluşturulmamalı")
	}
}

func TestFailedRegistrationDoesNotUseQuota(t *testing.T) {
	e := setupWith(t, opts{registerPerHour: 1})
	e.register("var@acme.test")
	// Aynı e-postayla form: 422, kota harcanmaz.
	res := e.registerForm("var@acme.test", "")
	res.Body.Close()
	if res.StatusCode != 422 {
		t.Fatalf("kayıtlı e-posta 422 olmalı: %d", res.StatusCode)
	}
	res = e.registerForm("yeni@acme.test", "")
	res.Body.Close()
	if res.StatusCode != 303 {
		t.Fatalf("başarısız deneme kotayı harcamamalı: %d", res.StatusCode)
	}
}
