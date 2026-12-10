package halkode

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

func env(f *testkit.Fake) *vpos.Env {
	return &vpos.Env{ProviderCode: "halkode", Environment: vpos.EnvTest, HTTP: f, Creds: vpos.Credentials{"clientToken": "tok-1", "secretKey": "sec-1"}}
}

// signer HalkÖde'nin yanıt imzasını üretir.
func signer(secret string) func(string) http.Header {
	return func(body string) http.Header {
		h := http.Header{}
		h.Set("x_nonce", "n-1")
		h.Set("x_timestamp", "20261210120000")
		h.Set("x_signature", Signature("tok-1", secret, "n-1", "20261210120000", body))
		return h
	}
}

var card = vpos.Card{Number: "4920951536599528", ExpMonth: "1", ExpYear: "2028", CVV: "456", Holder: "Şükrü Öztürk"}

func js(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

const okSale = `{"state":1,"result":{"processId":"P1","orderId":"PG1","resultMessage":"Onaylandı.","resultCode":"","procReturnCode":"00","authCode":"014362","txnType":"Sale","amount":1875,"rrn":"536418006553"}}`

func TestSignatureExample(t *testing.T) {
	// Dokümandaki örnek: client token hash'i.
	if got := vpos.SHA256B64("8e414ff7-5faf-407b-b084-2b5b2b7e0099"); got != "MtvH3Fh746S86CT6ArkM01OCbNTsrk+KnTDf2a6EKaM=" {
		t.Fatalf("token hash: %s", got)
	}
}

func TestSale(t *testing.T) {
	f := &testkit.Fake{Default: okSale, HeaderFn: signer("sec-1")}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 1875, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "1.2.3.4"}}
	r := a.Sale(context.Background(), env(f), req)
	if !r.Approved() || r.AuthCode != "014362" || r.RRN != "536418006553" || r.Refs["processId"] != "P1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	h := f.Heads[0]
	if f.URLs()[0] != "https://vpospayment-preprod.halkode.com.tr/api/Payment/Sale" || h.Get("x_client_token") != "tok-1" || len(h.Get("x_timestamp")) != 14 {
		t.Fatalf("istek: %v %v", f.URLs(), h)
	}
	if want := Signature("tok-1", "sec-1", h.Get("x_nonce"), h.Get("x_timestamp"), f.Last()); h.Get("x_signature") != want {
		t.Fatalf("imza hatalı: %s != %s", h.Get("x_signature"), want)
	}
	b := js(t, f.Last())
	if b["amount"] != 1875.0 || b["expiry"] != 2801.0 || b["currency"] != 949.0 || b["cardHolderIp"] != "1.2.3.4" {
		t.Fatalf("gövde: %v", b)
	}

	// Sahte imzalı yanıt işlenmemeli.
	f.HeaderFn = signer("baska-anahtar")
	if r := a.Sale(context.Background(), env(f), req); r.Approved() {
		t.Fatalf("imzası bozuk yanıt reddedilmeli: %+v", r)
	}
	f.HeaderFn = signer("sec-1")
	f.Default = `{"state":1,"result":{"processId":"P1","resultCode":"","procReturnCode":"51","resultMessage":"Yetersiz bakiye"}}`
	if r := a.Sale(context.Background(), env(f), req); r.Status != vpos.StatusDeclined || r.Code != "51" {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	f.Default = `{"state":0,"result":{"resultCode":"VB03","resultMessage":"Terminal için izin verilmeyen yetkilendirme türü."}}`
	if r := a.Sale(context.Background(), env(f), req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", r)
	}
	req.Kind = "preauth"
	a.Sale(context.Background(), env(f), req)
	if f.Paths[len(f.Paths)-1] != "/api/Payment/PreSale" {
		t.Fatalf("ön provizyon yolu: %v", f.Paths)
	}
}

func TestThreeDS(t *testing.T) {
	html := `<form action="https://acs"></form>`
	f := &testkit.Fake{HeaderFn: signer("sec-1"), Resp: map[string]string{
		"/api/ThreeD/Sale":               `{"state":1,"result":{"resultCode":null,"processId":"P2","token":"T","htmlContent":"` + base64.StdEncoding.EncodeToString([]byte(html)) + `"}}`,
		"/api/Check/ByOrderId":           `{"state":1,"result":{"processId":"P2","orderId":"PG2","txnStatus":"Y","resultCode":"","procReturnCode":null,"amount":10000,"txnType":"Sale"}}`,
		"/api/ThreeD/Complete3DSPayment": `{"state":1,"result":{"processId":"P2","resultCode":"","procReturnCode":"00","authCode":"641131","rrn":"R2","txnType":"Sale"}}`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card, Customer: vpos.Customer{Email: "a@b.c"}}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || b.Init.Kind != vpos.ThreeDSHTML || b.Init.HTML != html || b.State["processId"] != "P2" {
		t.Fatalf("3D başlangıcı: %+v %+v", b, fail)
	}
	if body := js(t, f.Last()); body["requestType"] != "3DS-MODEL" || body["returnUrl"] != "https://api.test/cb" || body["cardholderName"] != "Sukru Ozturk" || body["installmentCount"] != 3.0 {
		t.Fatalf("3D gövdesi: %v", body)
	}
	cb := map[string]string{"x_body": "dG9rZW4", "x_nonce": "n", "x_timestamp": "t", "x_signature": "s"}
	r := a.Complete3DS(context.Background(), env(f), req, cb, b.State)
	if !r.Approved() || r.AuthCode != "641131" || r.Refs["processId"] != "P2" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if body := js(t, f.Last()); body["processId"] != "P2" || body["orderId"] != "PG2" {
		t.Fatalf("tamamlama gövdesi: %v", body)
	}

	for name, q := range map[string]string{
		"yarı güvenli": `{"state":1,"result":{"processId":"P2","txnStatus":"A","resultCode":"","amount":10000}}`,
		"tutar":        `{"state":1,"result":{"processId":"P2","txnStatus":"Y","resultCode":"","amount":100}}`,
		"işlem no":     `{"state":1,"result":{"processId":"P9","txnStatus":"Y","resultCode":"","amount":10000}}`,
	} {
		f.Resp["/api/Check/ByOrderId"] = q
		n := len(f.Paths)
		if r := a.Complete3DS(context.Background(), env(f), req, cb, b.State); r.ErrorKind != vpos.Err3DSFailed || len(f.Paths) != n+1 {
			t.Fatalf("%s: reddedilmeli ve provizyon çağrılmamalı: %+v %v", name, r, f.Paths[n:])
		}
	}

	// Sürtünmesiz akış: HTML yoksa müşteri doğrudan dönüş adresine gider.
	f.Resp["/api/ThreeD/Sale"] = `{"state":1,"result":{"resultCode":"","processId":"P3"}}`
	if b, fail := a.Begin3DS(context.Background(), env(f), req); fail != nil || b.Init.Kind != vpos.ThreeDSRedirect || b.Init.URL != "https://api.test/cb" {
		t.Fatalf("sürtünmesiz: %+v %+v", b, fail)
	}
}

func TestFollowUpsAndSearch(t *testing.T) {
	f := &testkit.Fake{Default: okSale, HeaderFn: signer("sec-1")}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PG3", Refs: map[string]string{"processId": "P3", "orderId": "PG3"}}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 250}); !r.Approved() {
		t.Fatalf("iade: %+v", r)
	}
	if b := js(t, f.Last()); f.Paths[0] != "/api/Payment/Refund" || b["amount"] != 250.0 || b["processId"] != "P3" || b["orderId"] != "PG3" {
		t.Fatalf("iade gövdesi: %v", b)
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() || f.Paths[1] != "/api/Payment/Void" {
		t.Fatalf("iptal: %+v", r)
	}
	if r := a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: fu, Amount: 700}); !r.Approved() || f.Paths[2] != "/api/Payment/PostSale" {
		t.Fatalf("kapama: %+v", r)
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: vpos.FollowUp{OrderID: "X"}}); r.Approved() {
		t.Fatal("processId yokken iptal gönderilmemeli")
	}
	for txn, want := range map[string]vpos.SearchState{"Sale": vpos.SearchApproved, "PreSale": vpos.SearchPreauth, "Void": vpos.SearchCancelled, "Refund": vpos.SearchRefunded} {
		f.Default = `{"state":1,"result":{"resultCode":"","procReturnCode":"00","txnType":"` + txn + `","amount":4570}}`
		if r := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: fu}); r.State != want || r.Amount != 4570 {
			t.Fatalf("%s: %+v", txn, r)
		}
	}
	f.Default = `{"state":1,"result":{"resultCode":"","procReturnCode":"05","txnType":"Sale"}}`
	if r := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: fu}); r.State != vpos.SearchDeclined {
		t.Fatalf("red: %+v", r)
	}
	if !strings.Contains(f.Last(), `"orderId":"PG3"`) {
		t.Fatalf("sorgu gövdesi: %s", f.Last())
	}
}
