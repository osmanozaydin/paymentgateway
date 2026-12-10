package lidio

import (
	"context"
	"encoding/json"
	"testing"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

func env(f *testkit.Fake) *vpos.Env {
	return &vpos.Env{ProviderCode: "lidio", Environment: vpos.EnvTest, HTTP: f, Creds: vpos.Credentials{"merchantCode": "SHOP1", "apiKey": "KEY1"}}
}

var card = vpos.Card{Number: "4546711234567894", ExpMonth: "12", ExpYear: "30", CVV: "000", Holder: "Ali Veli"}

func js(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func newCard(b map[string]any) map[string]any {
	return b["paymentInstrumentInfo"].(map[string]any)["newCard"].(map[string]any)
}

const ok = `{"result":"Success","resultDetail":"Success","paymentInfo":{"systemTransId":"ST1","acquirerResultDetail":{"pos":{"authCode":"A1","rrn":"R1"}}}}`

func TestSale(t *testing.T) {
	f := &testkit.Fake{Default: ok}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 1875, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{Email: "a@b.c", IP: "1.2.3.4"}}
	r := a.Sale(context.Background(), env(f), req)
	if !r.Approved() || r.AuthCode != "A1" || r.RRN != "R1" || r.Refs["systemTransId"] != "ST1" || r.Refs["processType"] != "sales" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if f.URLs()[0] != "https://test.lidio.com/api/ProcessPayment" || f.Heads[0].Get("Authorization") != "MxS2S KEY1" || f.Heads[0].Get("MerchantCode") != "SHOP1" {
		t.Fatalf("istek: %v %v", f.URLs(), f.Heads[0])
	}
	b := js(t, f.Last())
	nc := newCard(b)
	ci := nc["cardInfo"].(map[string]any)
	if b["totalAmount"] != 18.75 || b["paymentInstrument"] != "NewCard" || nc["installmentCount"] != 0.0 || nc["use3DSecure"] != false || ci["lastYear"] != 2030.0 || ci["lastMonth"] != 12.0 || nc["processType"] != "sales" {
		t.Fatalf("gövde: %v", b)
	}

	f.Default = `{"result":"Refused","resultDetail":"Refused","paymentInfo":{"resultCategory":{"categoryCode":"LD01","recommendedUIMessageTR":"Kart limitiniz yetersiz."}}}`
	if r := a.Sale(context.Background(), env(f), req); r.Status != vpos.StatusDeclined || r.Code != "LD01" || r.Message != "Kart limitiniz yetersiz." {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	f.Default = `{"result":"InvalidCredential","resultMessage":"Invalid Authorization"}`
	if r := a.Sale(context.Background(), env(f), req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", r)
	}
	f.Default = `{"result":"SystemError","resultDetail":"SystemError"}`
	if r := a.Sale(context.Background(), env(f), req); !r.Ambiguous {
		t.Fatalf("belirsiz sonuç bekleniyordu: %+v", r)
	}
}

func TestThreeDS(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{
		"/ProcessPayment":       `{"result":"RedirectFormCreated","redirectForm":"<form action='https://test.lidio.com/3d'></form>","paymentInfo":{"systemTransId":"ST2"}}`,
		"/FinishPaymentProcess": ok,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.TRY, Installment: 3, Kind: "preauth", Card: card}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || b.Init.Kind != vpos.ThreeDSHTML || b.State["systemTransId"] != "ST2" {
		t.Fatalf("3D başlangıcı: %+v %+v", b, fail)
	}
	body := js(t, f.Last())
	if nc := newCard(body); body["returnUrl"] != "https://api.test/cb" || nc["use3DSecure"] != true || nc["installmentCount"] != 3.0 || nc["processType"] != "preauth" {
		t.Fatalf("3D gövdesi: %v", body)
	}
	cb := map[string]string{"OrderId": "PG2", "SystemTransId": "ST2", "Result": "3DSuccess", "TotalAmount": "100.00", "MDStatus": "1"}
	r := a.Complete3DS(context.Background(), env(f), req, cb, b.State)
	if !r.Approved() || r.Refs["processType"] != "preauth" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if fb := js(t, f.Last()); f.Paths[len(f.Paths)-1] != "/api/FinishPaymentProcess" || fb["systemTransId"] != "ST2" || fb["totalAmount"] != 100.0 {
		t.Fatalf("bitirme isteği: %v", fb)
	}
	n := len(f.Paths)
	for name, mod := range map[string]func(map[string]string){
		"tutar":   func(m map[string]string) { m["TotalAmount"] = "1.00" },
		"sipariş": func(m map[string]string) { m["OrderId"] = "X" },
		"işlem":   func(m map[string]string) { m["SystemTransId"] = "ST9" },
		"3d":      func(m map[string]string) { m["Result"] = "3DFailed" },
	} {
		c := map[string]string{}
		for k, v := range cb {
			c[k] = v
		}
		mod(c)
		if r := a.Complete3DS(context.Background(), env(f), req, c, b.State); r.ErrorKind != vpos.Err3DSFailed {
			t.Fatalf("%s: reddedilmeli: %+v", name, r)
		}
	}
	if len(f.Paths) != n {
		t.Fatal("geçersiz dönüşte FinishPaymentProcess çağrılmamalı")
	}
}

func TestFollowUps(t *testing.T) {
	f := &testkit.Fake{Default: ok}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PG3", Currency: vpos.TRY, Refs: map[string]string{"orderId": "PG3", "processType": "sales"}}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 250}); !r.Approved() {
		t.Fatalf("iade: %+v", r)
	}
	if b := js(t, f.Last()); b["totalAmount"] != 2.5 || b["orderId"] != "PG3" || b["currency"] != "TRY" || b["refundTransId"] == "" {
		t.Fatalf("iade gövdesi: %v", b)
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() || f.Paths[1] != "/api/Cancel" {
		t.Fatalf("iptal: %+v", r)
	}
	if r := a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: fu, Amount: 700}); !r.Approved() || f.Paths[2] != "/api/Postauth" {
		t.Fatalf("kapama: %+v", r)
	}
	cases := []struct {
		resp string
		want vpos.SearchState
	}{
		{`{"result":"Success","paymentInfo":{"amountProcessed":10}}`, vpos.SearchApproved},
		{`{"result":"Success","paymentInfo":{"amountProcessed":10,"isCancelled":true}}`, vpos.SearchCancelled},
		{`{"result":"Success","totalRefund":4,"paymentInfo":{"amountProcessed":10}}`, vpos.SearchPartiallyRefunded},
		{`{"result":"Success","totalRefund":10,"paymentInfo":{"amountProcessed":10}}`, vpos.SearchRefunded},
		{`{"result":"Refused"}`, vpos.SearchDeclined},
		{`{"result":"Waiting"}`, vpos.SearchPending},
	}
	for _, c := range cases {
		f.Default = c.resp
		if r := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: fu}); r.State != c.want || !r.Found {
			t.Fatalf("%s: %+v", c.resp, r)
		}
	}
	if b := js(t, f.Last()); b["paymentInquiryInstrumentInfo"].(map[string]any)["card"].(map[string]any)["processType"] != "sales" {
		t.Fatalf("sorgu gövdesi: %v", b)
	}
}
