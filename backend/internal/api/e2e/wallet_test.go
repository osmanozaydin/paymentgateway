package e2e

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/api/checkout"
	"paymentgateway/internal/vpos"
)

// WalletConfig test sağlayıcısında cüzdanı "behavior" değeri "nowallet" değilse sunar.
func (fakeProvider) WalletConfig(_ context.Context, env *vpos.Env, q vpos.WalletQuery) (*vpos.WalletConfig, error) {
	if env.Creds["behavior"] == "nowallet" {
		return nil, vpos.ErrWalletOff
	}
	return &vpos.WalletConfig{Provider: "fake", Types: []vpos.WalletType{vpos.WalletGooglePay, vpos.WalletApplePay}, Public: map[string]any{"domain": q.Domain}}, nil
}

func TestWalletPayment(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	acc := h.addAccount("Cüzdan", "approve", 1)

	// API: accountId olmadan reddedilir; kartla birlikte gönderilemez.
	code, p := h.do("POST", "/v1/payments", map[string]any{"amount": 1500, "wallet": map[string]any{"type": "google_pay", "token": "pm_test_123456"}})
	if code != 422 {
		t.Fatalf("accountId olmadan 422 bekleniyordu: %d %v", code, p)
	}
	code, p = h.do("POST", "/v1/payments", map[string]any{"amount": 1500, "accountId": acc, "card": card(), "wallet": map[string]any{"type": "google_pay", "token": "pm_test_123456"}})
	if code != 422 {
		t.Fatalf("kart+cüzdan 422 olmalı: %d %v", code, p)
	}
	code, p = h.do("POST", "/v1/payments", map[string]any{"amount": 1500, "accountId": acc, "wallet": map[string]any{"type": "samsung_pay", "token": "pm_test_123456"}})
	if code != 422 {
		t.Fatalf("bilinmeyen cüzdan 422 olmalı: %d %v", code, p)
	}
	// Geçerli istek 3D yolundan geçer ve cüzdan türü ödemede görünür.
	code, p = h.do("POST", "/v1/payments", map[string]any{"amount": 1500, "accountId": acc, "wallet": map[string]any{"type": "apple_pay", "token": "pm_test_123456"}})
	if code != 201 || str(p, "status") != "requires_action" || str(p, "wallet") != "apple_pay" {
		t.Fatalf("cüzdan ödemesi requires_action/apple_pay dönmeli: %d %v", code, p)
	}
	cb := p["nextAction"].(map[string]any)["fields"].(map[string]any)["cb"].(string)
	res, err := noRedirect().PostForm(cb, url.Values{"mdStatus": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	_, v := h.do("GET", "/v1/payments/"+str(p, "id"), nil)
	if str(v, "status") != "captured" || str(v, "wallet") != "apple_pay" {
		t.Fatalf("3D sonrası captured + wallet korunmalı: %v", v)
	}

	// Ödeme sayfası: cüzdan çerçevesi hesabı sunar; sayfadan cüzdanla ödeme yapılabilir.
	sess, err := h.checkout.CreateSession(ctx, h.mid, "test", checkout.SessionInput{Amount: 2500, Currency: "TRY", MaxInstallment: 3, ExpiresInMin: 60})
	if err != nil {
		t.Fatal(err)
	}
	base := sess.URL[strings.Index(sess.URL, "/c/"):]
	page := get(t, h.srv.URL+base)
	if !strings.Contains(page, base+"/wallet") {
		t.Fatal("ödeme sayfası cüzdan çerçevesini içermeli")
	}
	res, err = http.Get(h.srv.URL + base + "/wallet")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "https://js.stripe.com") || !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Fatalf("cüzdan çerçevesi CSP'si hatalı: %q", csp)
	}
	if !strings.Contains(string(body), acc) {
		t.Fatalf("çerçeve hesabı sunmalı: %s", body)
	}
	// Başka bir hesap kimliğiyle ödeme reddedilir.
	code, p = h.do("POST", base+"/pay", map[string]any{"wallet": map[string]any{"type": "google_pay", "token": "pm_test_abcdef"}, "accountId": "acc_baska"})
	if code != 422 {
		t.Fatalf("yabancı hesap reddedilmeli: %d %v", code, p)
	}
	code, p = h.do("POST", base+"/pay", map[string]any{"wallet": map[string]any{"type": "google_pay", "token": "pm_test_abcdef"}, "accountId": acc, "installment": 3})
	if code != 200 || str(p, "status") != "requires_action" {
		t.Fatalf("sayfadan cüzdan ödemesi 3D'ye gitmeli: %d %v", code, p)
	}
	_, v = h.do("GET", "/v1/payments/"+str(p, "paymentId"), nil)
	if str(v, "wallet") != "google_pay" || v["installment"].(float64) != 1 {
		t.Fatalf("cüzdan ödemesi tek çekim olmalı: %v", v)
	}
}

func get(t *testing.T, u string) string {
	t.Helper()
	res, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}
