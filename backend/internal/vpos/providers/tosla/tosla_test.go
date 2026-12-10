package tosla

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

type fake struct {
	ops    []string
	bodies []map[string]any
	resp   map[string]string
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	op := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.ops, f.bodies = append(f.ops, op), append(f.bodies, m)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(f.resp[op]))}, nil
}

var testCreds = creds{clientID: "1000000494", apiUser: "POS_ENT_Test_001", apiPass: "POS_ENT_Test_001!*!*"}

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "tosla", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{"clientId": testCreds.clientID, "apiUser": testCreds.apiUser, "apiPass": testCreds.apiPass}}
}

// Referans kütüphanenin birim testlerindeki bilinen imza değerleri.
func TestHashGoldenVectors(t *testing.T) {
	want := "BwZ05tt0aNgIgtrrqmlTwSIaeetpQyyGLH6xTsQbHae7ANCIVKmLHPxYWk5XP3Li5fr4La1bZS9/43OihP0dig=="
	if got := Hash(testCreds.apiPass, testCreds.clientID, testCreds.apiUser, "rand", "20231209201121"); got != want {
		t.Fatalf("istek imzası: %s", got)
	}
	cb := map[string]string{"ClientId": "1000000494", "OrderId": "202312034E91", "MdStatus": "1", "ThreeDSessionId": "P40D18956D9C94188ABF6C87B37075AF7B1029577C4BF4BADB8E86058919000F4",
		"BankResponseCode": "00", "BankResponseMessage": "", "RequestStatus": "1", "HashParameters": "ClientId,ApiUser,OrderId,MdStatus,BankResponseCode,BankResponseMessage,RequestStatus",
		"Hash": "CgibjWkLpfx+Cz6cVlbH1ViSW74ouKACVOW0Vrt2SfqPMt+V3hfIx/4LnOgcInFhPci/qcnIMgdN0RptHSmFOg=="}
	if CallbackHash(testCreds, cb) != cb["Hash"] {
		t.Fatal("gerçek 3D dönüş imzası doğrulanmalı")
	}
	cb["MdStatus"] = ""
	if CallbackHash(testCreds, cb) == cb["Hash"] {
		t.Fatal("değiştirilmiş dönüş reddedilmeli")
	}
}

var card = vpos.Card{Number: "4159560047417732", ExpMonth: "08", ExpYear: "2030", CVV: "123", Holder: "Ali Veli"}

func TestThreeDSFlow(t *testing.T) {
	f := &fake{resp: map[string]string{"threeDPayment": `{"Code":0,"Message":"","ThreeDSessionId":"SESS1","TransactionId":"T1"}`}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGTS1", Amount: 12050, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api.test/cb"}
	begin, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || begin.Init.Action != "https://prepentegrasyon.tosla.com/api/Payment/ProcessCardForm" || begin.Init.Fields["ThreeDSessionId"] != "SESS1" || begin.Init.Fields["ExpireDate"] != "08/30" {
		t.Fatalf("3D formu: %+v %+v", begin, fail)
	}
	b := f.bodies[0]
	if b["amount"].(float64) != 12050 || b["currency"].(float64) != 949 || b["callbackUrl"] != "https://api.test/cb" ||
		b["hash"] != Hash(testCreds.apiPass, testCreds.clientID, testCreds.apiUser, b["rnd"].(string), b["timeSpan"].(string)) || len(b["timeSpan"].(string)) != 14 {
		t.Fatalf("oturum isteği hatalı: %v", b)
	}
	cb := map[string]string{"OrderId": "PGTS1", "MdStatus": "1", "BankResponseCode": "00", "BankResponseMessage": "", "RequestStatus": "1", "AuthCode": "AC",
		"HashParameters": "ClientId,ApiUser,OrderId,MdStatus,BankResponseCode,BankResponseMessage,RequestStatus"}
	cb["Hash"] = CallbackHash(testCreds, cb)
	if r := a.Complete3DS(context.Background(), env(f), req, cb, begin.State); !r.Approved() || r.AuthCode != "AC" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	cb["BankResponseCode"], cb["BankResponseMessage"] = "51", "Yetersiz bakiye"
	cb["Hash"] = CallbackHash(testCreds, cb)
	if r := a.Complete3DS(context.Background(), env(f), req, cb, begin.State); r.Status != vpos.StatusDeclined || r.Code != "51" {
		t.Fatalf("banka reddi bekleniyordu: %+v", r)
	}
	// İmza tutmazsa sonuç Tosla'da sorgulanır
	f.resp["inquiry"] = `{"Code":1,"Message":"Bulunamadı"}`
	cb["BankResponseCode"], cb["BankResponseMessage"], cb["Hash"] = "00", "", "sahte"
	if r := a.Complete3DS(context.Background(), env(f), req, cb, begin.State); r.Approved() || f.ops[len(f.ops)-1] != "inquiry" {
		t.Fatalf("sahte imzada sorgusuz onay verilmemeli: %+v", r)
	}
}

func TestSearchAndFollowUps(t *testing.T) {
	f := &fake{resp: map[string]string{
		"inquiry": `{"Code":0,"RequestStatus":3,"Amount":12050,"RefundedAmount":5000,"AuthCode":"AC","BankResponseCode":"00"}`,
		"void":    `{"Code":0,"BankResponseCode":"00"}`,
		"refund":  `{"Code":0,"BankResponseCode":"00"}`,
	}}
	a := &Adapter{}
	sr := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PGTS1"}})
	if !sr.Found || sr.State != vpos.SearchPartiallyRefunded || sr.Amount != 12050 || sr.Refunded != 5000 {
		t.Fatalf("sorgu sonucu hatalı: %+v", sr)
	}
	fu := vpos.FollowUp{OrderID: "PGTS1", OriginalAmount: 12050}
	if !a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}).Approved() || !a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 100}).Approved() {
		t.Fatal("iptal/iade onaylanmalı")
	}
	if f.bodies[2]["amount"].(float64) != 100 || f.bodies[2]["orderId"] != "PGTS1" {
		t.Fatalf("iade isteği hatalı: %v", f.bodies[2])
	}
}
