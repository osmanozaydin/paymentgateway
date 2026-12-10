package iyzico

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

type fake struct {
	paths   []string
	bodies  []map[string]any
	headers []http.Header
	resp    map[string]string // path -> yanıt
	status  int
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	f.paths, f.bodies, f.headers = append(f.paths, r.URL.Path), append(f.bodies, m), append(f.headers, r.Header.Clone())
	code := f.status
	if code == 0 {
		code = 200
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(f.resp[r.URL.Path]))}, nil
}

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "iyzico", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{"apiKey": "sandbox-key", "secretKey": "sandbox-secret"}}
}

var card = vpos.Card{Number: "5528790000000008", ExpMonth: "12", ExpYear: "2030", CVV: "123", Holder: "Ali Veli"}

func TestAuthHeaderFormat(t *testing.T) {
	h := AuthHeader("k", "s", "rnd1", "/payment/auth", `{"a":1}`)
	if !strings.HasPrefix(h, "IYZWSv2 ") {
		t.Fatal("IYZWSv2 öneki bekleniyordu")
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(h, "IYZWSv2 "))
	want := "apiKey:k&randomKey:rnd1&signature:" + vpos.HMACSHA256Hex("s", `rnd1/payment/auth{"a":1}`)
	if string(raw) != want {
		t.Fatalf("imza metni hatalı:\n got  %s\n want %s", raw, want)
	}
}

func TestSaleRequestAndApproval(t *testing.T) {
	f := &fake{resp: map[string]string{"/payment/auth": `{"status":"success","paymentId":"111","conversationId":"ORD1","authCode":"AC1","hostReference":"HR1","installment":3,"itemTransactions":[{"paymentTransactionId":"t1"},{"paymentTransactionId":"t2"}]}`}}
	res := (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "ORD1", Amount: 10025, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "1.2.3.4", Email: "a@b.co", Name: "Ali Veli"}})
	if !res.Approved() || res.ProviderTxID != "111" || res.AuthCode != "AC1" || res.RRN != "HR1" || res.Refs["paymentId"] != "111" {
		t.Fatalf("beklenmeyen sonuç: %+v", res)
	}
	b := f.bodies[0]
	if f.paths[0] != "/payment/auth" || b["price"] != "100.25" || b["installment"].(float64) != 3 || b["currency"] != "TRY" {
		t.Fatalf("istek hatalı: %v %v", f.paths[0], b)
	}
	if pc := b["paymentCard"].(map[string]any); pc["cardNumber"] != "5528790000000008" || pc["expireYear"] != "2030" || pc["expireMonth"] != "12" {
		t.Fatalf("kart alanları hatalı: %v", pc)
	}
	if !strings.HasPrefix(f.headers[0].Get("Authorization"), "IYZWSv2 ") || f.headers[0].Get("x-iyzi-rnd") == "" {
		t.Fatalf("auth başlığı eksik: %v", f.headers[0])
	}
	if items := b["basketItems"].([]any); len(items) != 1 || items[0].(map[string]any)["price"] != "100.25" {
		t.Fatalf("sepet toplamı ödeme tutarıyla aynı olmalı: %v", items)
	}
}

func TestDeclinedAndConfigErrors(t *testing.T) {
	f := &fake{resp: map[string]string{"/payment/auth": `{"status":"failure","errorCode":"10051","errorMessage":"Kart limiti yetersiz"}`}}
	res := (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if res.Status != vpos.StatusDeclined || res.Code != "10051" {
		t.Fatalf("red bekleniyordu: %+v", res)
	}
	f = &fake{resp: map[string]string{"/payment/auth": `{"status":"failure","errorCode":"1001","errorMessage":"Api bilgileri hatalı"}`}}
	res = (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if res.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", res)
	}
	f = &fake{status: 502, resp: map[string]string{}}
	res = (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if !res.Ambiguous || res.Retryable {
		t.Fatalf("5xx belirsiz sonuç olmalı: %+v", res)
	}
}

func TestPointsAreRejected(t *testing.T) {
	res := (&Adapter{}).Sale(context.Background(), env(&fake{}), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Points: &vpos.PointsUse{Amount: 10}})
	if res.ErrorKind != vpos.ErrConfig {
		t.Fatalf("iyzico puan desteklemez: %+v", res)
	}
}

func TestThreeDSInitAndComplete(t *testing.T) {
	html := `<html><form action="https://bank/acs"><input name="PaReq" value="x"></form><script>document.forms[0].submit()</script></html>`
	f := &fake{resp: map[string]string{
		"/payment/3dsecure/initialize": `{"status":"success","threeDSHtmlContent":"` + base64.StdEncoding.EncodeToString([]byte(html)) + `","paymentId":"77"}`,
		"/payment/v2/3dsecure/auth":    `{"status":"success","paymentId":"77","conversationId":"ORD9","authCode":"A9","hostReference":"H9"}`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "ORD9", Amount: 5000, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api.example/cb"}
	begin, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || begin.Init.Kind != vpos.ThreeDSHTML || begin.Init.HTML != html {
		t.Fatalf("html 3D bekleniyordu: %+v %+v", begin, fail)
	}
	if f.bodies[0]["callbackUrl"] != "https://api.example/cb" {
		t.Fatalf("callbackUrl gönderilmeli: %v", f.bodies[0])
	}
	// İmzalı callback
	cb := map[string]string{"status": "success", "paymentId": "77", "conversationId": "ORD9", "conversationData": "", "mdStatus": "1"}
	cb["signature"] = vpos.HMACSHA256Hex("sandbox-secret", signaturePayload(cb))
	res := a.Complete3DS(context.Background(), env(f), req, cb, nil)
	if !res.Approved() || res.AuthCode != "A9" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	if last := f.bodies[len(f.bodies)-1]; last["paymentId"] != "77" || last["paidPrice"] != "50.00" {
		t.Fatalf("tamamlama isteği hatalı: %v", last)
	}
	// Bozuk imza
	cb["signature"] = "bogus"
	if r := a.Complete3DS(context.Background(), env(f), req, cb, nil); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("imza reddi bekleniyordu: %+v", r)
	}
	// mdStatus başarısız
	cb2 := map[string]string{"status": "success", "paymentId": "77", "conversationId": "ORD9", "mdStatus": "0"}
	cb2["signature"] = vpos.HMACSHA256Hex("sandbox-secret", signaturePayload(cb2))
	if r := a.Complete3DS(context.Background(), env(f), req, cb2, nil); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("mdStatus=0 reddedilmeli: %+v", r)
	}
}

func TestFollowUpsAndSearch(t *testing.T) {
	f := &fake{resp: map[string]string{
		"/payment/postauth": `{"status":"success","paymentId":"5"}`, "/payment/cancel": `{"status":"success","paymentId":"5"}`,
		"/v2/payment/refund": `{"status":"success","paymentId":"5"}`,
		"/payment/detail":    `{"status":"success","payments":[{"paymentStatus":"SUCCESS","phase":"PREAUTH","paidPrice":12.5,"authCode":"AA","hostReference":"RR"}]}`,
	}}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "O1", Currency: vpos.TRY, Refs: map[string]string{"paymentId": "5"}, CustomerIP: "9.9.9.9"}
	if !a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: fu, Amount: 1000}).Approved() ||
		!a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}).Approved() ||
		!a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 250}).Approved() {
		t.Fatalf("takip işlemleri onaylanmalı")
	}
	if f.bodies[0]["paidPrice"] != "10.00" || f.bodies[2]["price"] != "2.50" || f.bodies[2]["paymentId"] != "5" {
		t.Fatalf("tutar/paymentId hatalı: %v %v", f.bodies[0], f.bodies[2])
	}
	sr := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: fu})
	if !sr.Found || sr.State != vpos.SearchPreauth || sr.Amount != 1250 || sr.AuthCode != "AA" {
		t.Fatalf("sorgu sonucu hatalı: %+v", sr)
	}
}
