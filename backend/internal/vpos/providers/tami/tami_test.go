package tami

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

const testK = "dGVzdC1rZXktZm9yLXRhbWktdW5pdC10ZXN0cy0wMTIzNDU2Nzg5YWJjZGVm"

var tc = creds{merchant: "77006950", terminal: "84006953", secret: "sk-test", kid: "kid-1", k: testK}

func env(f *testkit.Fake) *vpos.Env {
	return &vpos.Env{ProviderCode: "tami", Environment: vpos.EnvTest, HTTP: f,
		Creds: vpos.Credentials{"merchantNumber": tc.merchant, "terminalNumber": tc.terminal, "secretKey": tc.secret, "kid": tc.kid, "k": tc.k}}
}

var card = vpos.Card{Number: "5549600754609018", ExpMonth: "04", ExpYear: "27", CVV: "423", Holder: "Ali Veli"}

// signed Tami'nin döndüreceği HS512 JWS yanıtını üretir.
func signed(body map[string]any, aud string) string {
	key, _ := base64.RawURLEncoding.DecodeString(testK)
	h := b64u([]byte(`{"alg":"HS512","kid":"kid-1","typ":"JWT"}`))
	c, _ := json.Marshal(map[string]any{"iss": "tami", "aud": aud, "exp": time.Now().Unix() + 600, "tami:body": body, "tami:apiVersion": "v4"})
	p := b64u(c)
	m := hmac.New(sha512.New, key)
	m.Write([]byte(h + "." + p))
	tok, _ := json.Marshal(map[string]string{"signedResponse": h + "." + p + "." + b64u(m.Sum(nil))})
	return string(tok)
}

// open isteği çözer: JWE → JWS imzası doğrulanır → claim'ler.
func open(t *testing.T, raw string) map[string]any {
	t.Helper()
	var env struct{ SignedRequest string }
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		t.Fatal(err)
	}
	p := strings.Split(env.SignedRequest, ".")
	if len(p) != 5 || p[1] != "" {
		t.Fatalf("JWE 5 parça ve boş anahtar olmalı: %q", env.SignedRequest)
	}
	key, _ := base64.RawURLEncoding.DecodeString(testK)
	ek := sha256.Sum256(key)
	blk, _ := aes.NewCipher(ek[:])
	gcm, _ := cipher.NewGCM(blk)
	iv, _ := base64.RawURLEncoding.DecodeString(p[2])
	ct, _ := base64.RawURLEncoding.DecodeString(p[3])
	tag, _ := base64.RawURLEncoding.DecodeString(p[4])
	jws, err := gcm.Open(nil, iv, append(ct, tag...), []byte(p[0]))
	if err != nil {
		t.Fatalf("JWE çözülemedi: %v", err)
	}
	q := strings.Split(string(jws), ".")
	m := hmac.New(sha512.New, key)
	m.Write([]byte(q[0] + "." + q[1]))
	if b64u(m.Sum(nil)) != q[2] {
		t.Fatal("JWS imzası hatalı")
	}
	cb, _ := base64.RawURLEncoding.DecodeString(q[1])
	var claims map[string]any
	_ = json.Unmarshal(cb, &claims)
	if claims["iss"] != "77006950:84006953" || claims["aud"] != "tami" || claims["tami:apiVersion"] != "v4" {
		t.Fatalf("claim'ler hatalı: %v", claims)
	}
	return claims["tami:body"].(map[string]any)
}

func TestSale(t *testing.T) {
	f := &testkit.Fake{Default: signed(map[string]any{"success": true, "orderId": "PG1", "bankAuthCode": "A1", "bankReferenceNumber": "R1", "correlationId": "C1"}, "77006950:84006953")}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 1875, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{Email: "a@b.c", IP: "1.2.3.4"}}
	r := a.Sale(context.Background(), env(f), req)
	if !r.Approved() || r.AuthCode != "A1" || r.RRN != "R1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if f.Paths[0] != "/api/v0/payment/auth" || !strings.HasPrefix(f.URLs()[0], "https://sandbox-paymentapi.tami.com.tr/") {
		t.Fatalf("adres: %v", f.URLs())
	}
	h := f.Heads[0]
	if h.Get("PG-Api-Version") != "v4" || h.Get("PG-Auth-Token") != "77006950:84006953:"+vpos.SHA256B64("7700695084006953sk-test") || h.Get("correlationId") == "" {
		t.Fatalf("başlıklar: %v", h)
	}
	b := open(t, f.Last())
	cardM := b["card"].(map[string]any)
	if b["amount"] != 18.75 || b["installmentCount"] != 1.0 || cardM["expireYear"] != 2027.0 || cardM["number"] != card.Number || b["buyer"].(map[string]any)["ipAddress"] != "1.2.3.4" {
		t.Fatalf("gövde: %v", b)
	}
	if strings.Contains(f.Last(), card.Number) {
		t.Fatal("kart numarası düz metin gönderilmemeli")
	}

	f.Default = `{"success":false,"errorCode":"51","errorMessage":"Yetersiz bakiye","errorGroup":"BANK"}`
	if r := a.Sale(context.Background(), env(f), req); r.Status != vpos.StatusDeclined || r.Code != "51" {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	// Başka terminal için imzalanmış yanıt reddedilmeli.
	f.Default = signed(map[string]any{"success": true}, "1:2")
	if r := a.Sale(context.Background(), env(f), req); r.Approved() {
		t.Fatalf("aud uyuşmazlığı reddedilmeli: %+v", r)
	}
	req.Kind = "preauth"
	f.Default = signed(map[string]any{"success": true}, "77006950:84006953")
	a.Sale(context.Background(), env(f), req)
	if f.Paths[len(f.Paths)-1] != "/api/v0/payment/pre-auth" {
		t.Fatalf("ön provizyon yolu: %v", f.Paths)
	}
}

func TestThreeDS(t *testing.T) {
	html := `<form action="https://acs"></form>`
	f := &testkit.Fake{Resp: map[string]string{
		"/payment/auth":         signed(map[string]any{"success": true, "threeDSHtmlContent": base64.StdEncoding.EncodeToString([]byte(html))}, "77006950:84006953"),
		"/payment/complete-3ds": signed(map[string]any{"success": true, "bankAuthCode": "A2", "bankReferenceNumber": "R2"}, "77006950:84006953"),
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || b.Init.Kind != vpos.ThreeDSHTML || b.Init.HTML != html {
		t.Fatalf("3D başlangıcı: %+v %+v", b, fail)
	}
	if body := open(t, f.Last()); body["callbackUrl"] != "https://api.test/cb" || body["installmentCount"] != 3.0 {
		t.Fatalf("3D gövdesi: %v", body)
	}
	cb := map[string]string{"orderId": "PG2", "success": "true", "mdStatus": "1", "txnAmount": "100.00", "installmentCount": "3",
		"hashParams": "installmentCount+txnAmount+orderId+success"}
	cb["hashedData"] = vpos.HMACSHA256B64("sk-test", "3100.00PG2true")
	if r := a.Complete3DS(context.Background(), env(f), req, cb, b.State); !r.Approved() || r.AuthCode != "A2" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if body := open(t, f.Last()); body["orderId"] != "PG2" || len(body) != 1 {
		t.Fatalf("tamamlama gövdesi: %v", body)
	}
	n := len(f.Paths)
	bad := map[string]string{}
	for k, v := range cb {
		bad[k] = v
	}
	bad["txnAmount"] = "1.00"
	if r := a.Complete3DS(context.Background(), env(f), req, bad, b.State); r.ErrorKind != vpos.Err3DSFailed || len(f.Paths) != n {
		t.Fatalf("değiştirilmiş dönüş reddedilmeli: %+v", r)
	}
	half := map[string]string{"orderId": "PG2", "success": "true", "mdStatus": "4", "hashParams": "orderId+mdStatus"}
	half["hashedData"] = vpos.HMACSHA256B64("sk-test", "PG24")
	if r := a.Complete3DS(context.Background(), env(f), req, half, b.State); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("yarı güvenli reddedilmeli: %+v", r)
	}
}

func TestFollowUps(t *testing.T) {
	ok := signed(map[string]any{"success": true}, "77006950:84006953")
	f := &testkit.Fake{Default: ok}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PG3", Refs: map[string]string{"orderId": "PG3"}}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 500}); !r.Approved() {
		t.Fatalf("iade: %+v", r)
	}
	if b := open(t, f.Last()); f.Paths[0] != "/api/v0/payment/refund" || b["amount"] != 5.0 || b["orderId"] != "PG3" {
		t.Fatalf("iade gövdesi: %v %v", f.Paths, b)
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() || f.Paths[1] != "/api/v0/payment/void" {
		t.Fatalf("iptal: %+v", r)
	}
	if r := a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: fu, Amount: 700}); !r.Approved() || f.Paths[2] != "/api/v0/payment/post-auth" {
		t.Fatalf("kapama: %+v", r)
	}
	cases := map[string]vpos.SearchState{"AUTH/SUCCESS": vpos.SearchApproved, "PRE_AUTH/SUCCESS": vpos.SearchPreauth, "REVERSE/SUCCESS": vpos.SearchCancelled,
		"PARTIAL_REFUND/SUCCESS": vpos.SearchPartiallyRefunded, "AUTH/FAIL": vpos.SearchDeclined, "AUTH/NOT_COMPLETED": vpos.SearchUnknown}
	for k, want := range cases {
		s := strings.Split(k, "/")
		f.Default = signed(map[string]any{"success": true, "content": []any{map[string]any{"orderId": "PG3", "amount": 80.5, "orderStatus": s[0], "paymentStatus": s[1]}}}, "77006950:84006953")
		r := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: fu})
		if r.State != want || !r.Found || r.Amount != 8050 {
			t.Fatalf("%s: %+v", k, r)
		}
	}
}
