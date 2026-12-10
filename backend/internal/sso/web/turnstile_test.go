package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTurnstileDisabledWithoutKeys(t *testing.T) {
	if newTurnstile("", "secret") != nil || newTurnstile("site", "") != nil {
		t.Fatal("anahtarlardan biri boşsa Turnstile kapalı olmalı")
	}
}

func TestTurnstileVerify(t *testing.T) {
	var got struct{ secret, response, ip string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got.secret, got.response, got.ip = r.PostForm.Get("secret"), r.PostForm.Get("response"), r.PostForm.Get("remoteip")
		ok := got.response == "iyi-token"
		res := map[string]any{"success": ok}
		if !ok {
			res["error-codes"] = []string{"invalid-input-response"}
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer srv.Close()

	ts := newTurnstile("site", "gizli")
	ts.verifyURL = srv.URL

	if ok, _ := ts.verify(context.Background(), "iyi-token", "1.2.3.4"); !ok {
		t.Fatal("geçerli token kabul edilmeli")
	}
	if got.secret != "gizli" || got.ip != "1.2.3.4" {
		t.Fatalf("gizli anahtar ve IP iletilmeli: %+v", got)
	}
	if ok, codes := ts.verify(context.Background(), "kotu-token", ""); ok || len(codes) == 0 {
		t.Fatalf("geçersiz token reddedilmeli: %v %v", ok, codes)
	}
	if ok, _ := ts.verify(context.Background(), "", ""); ok {
		t.Fatal("boş token sunucuya gitmeden reddedilmeli")
	}

	// Cloudflare'e ulaşılamazsa reddet (fail-closed).
	srv.Close()
	if ok, _ := ts.verify(context.Background(), "iyi-token", ""); ok {
		t.Fatal("ağ hatasında doğrulama başarısız sayılmalı")
	}
}
