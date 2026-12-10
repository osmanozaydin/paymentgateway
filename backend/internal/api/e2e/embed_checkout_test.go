package e2e

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/api/checkout"
)

func TestEmbedCheckoutFramingAndResult(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	h.addAccount("3D POS", "approve", 1)

	// embed:true, returnUrl olmadan reddedilmeli (formun hangi siteye gömüleceği bilinemez).
	if _, err := h.checkout.CreateSession(ctx, h.mid, "test", checkout.SessionInput{Amount: 5000, Currency: "TRY", MaxInstallment: 1, ExpiresInMin: 60, Embed: true}); err == nil {
		t.Fatal("embed:true iken returnUrl zorunlu olmalı")
	}

	sess, err := h.checkout.CreateSession(ctx, h.mid, "test", checkout.SessionInput{
		Amount: 5000, Currency: "TRY", MaxInstallment: 1, ExpiresInMin: 60, Embed: true, ReturnURL: "https://merchant.example/checkout",
	})
	if err != nil {
		t.Fatalf("embed oturumu oluşturulamadı: %v", err)
	}
	if !sess.Embed {
		t.Fatal("oturum embed=true olarak dönmeli")
	}
	i := strings.Index(sess.URL, "/c/")
	base := sess.URL[i:]

	// Sayfa yalnızca returnUrl kökeninden gömülmeye izin vermeli.
	res, err := http.Get(h.srv.URL + base)
	if err != nil {
		t.Fatal(err)
	}
	csp := res.Header.Get("Content-Security-Policy")
	res.Body.Close()
	if !strings.Contains(csp, "frame-ancestors https://merchant.example") {
		t.Fatalf("frame-ancestors returnUrl köküne izin vermeli: %q", csp)
	}
	if res.Header.Get("X-Frame-Options") != "" {
		t.Fatalf("embed sayfasında X-Frame-Options ayarlanmamalı (CSP kullanılır): %q", res.Header.Get("X-Frame-Options"))
	}

	// Ödeme: 3D form döner.
	code, p := h.do("POST", base+"/pay", map[string]any{"card": card()})
	if code != 200 || str(p, "status") != "requires_action" {
		t.Fatalf("3D formu bekleniyordu: %d %v", code, p)
	}
	cb := p["nextAction"].(map[string]any)["fields"].(map[string]any)["cb"].(string)

	// Başarılı 3D dönüşü: köprü sayfasına (embed-result) yönlendirilmeli, doğrudan merchant sitesine değil.
	res, err = noRedirect().PostForm(cb, url.Values{"mdStatus": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	loc := res.Header.Get("Location")
	res.Body.Close()
	if !strings.Contains(loc, "/embed-result?") || !strings.Contains(loc, "status=captured") {
		t.Fatalf("embed köprü sayfasına yönlendirilmeliydi: %q", loc)
	}
	li := strings.Index(loc, "/c/")
	res, err = http.Get(h.srv.URL + loc[li:])
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors https://merchant.example") {
		t.Fatalf("köprü sayfası da aynı kökene gömülebilmeli: %q", csp)
	}
	if !strings.Contains(string(body), `status:"captured"`) {
		t.Fatalf("köprü sayfası sonucu postMessage ile bildirmeli: %s", body)
	}

	// Reddedilen 3D: aynı forma (embed hâlâ açık) geri döner, merchant sitesine gitmez.
	sess2, err := h.checkout.CreateSession(ctx, h.mid, "test", checkout.SessionInput{
		Amount: 5000, Currency: "TRY", MaxInstallment: 1, ExpiresInMin: 60, Embed: true, ReturnURL: "https://merchant.example/checkout",
	})
	if err != nil {
		t.Fatal(err)
	}
	base2 := sess2.URL[strings.Index(sess2.URL, "/c/"):]
	_, p2 := h.do("POST", base2+"/pay", map[string]any{"card": card()})
	cb2 := p2["nextAction"].(map[string]any)["fields"].(map[string]any)["cb"].(string)
	res, err = noRedirect().PostForm(cb2, url.Values{"mdStatus": {"0"}})
	if err != nil {
		t.Fatal(err)
	}
	loc2 := res.Header.Get("Location")
	res.Body.Close()
	if !strings.HasPrefix(loc2, h.srv.URL+base2+"?error=") {
		t.Fatalf("reddedilen embed ödemesi aynı forma dönmeli: %q", loc2)
	}

	// Normal (embed olmayan) oturum hiçbir yere gömülememeli — clickjacking koruması.
	sess3, err := h.checkout.CreateSession(ctx, h.mid, "test", checkout.SessionInput{Amount: 5000, Currency: "TRY", MaxInstallment: 1, ExpiresInMin: 60})
	if err != nil {
		t.Fatal(err)
	}
	base3 := sess3.URL[strings.Index(sess3.URL, "/c/"):]
	for _, p := range []string{base3, base3 + "/done"} {
		res, err := http.Get(h.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		csp, xfo := res.Header.Get("Content-Security-Policy"), res.Header.Get("X-Frame-Options")
		res.Body.Close()
		if !strings.Contains(csp, "frame-ancestors 'none'") || xfo != "DENY" {
			t.Fatalf("%s hiçbir yere gömülememeli: csp=%q xfo=%q", p, csp, xfo)
		}
	}
}
