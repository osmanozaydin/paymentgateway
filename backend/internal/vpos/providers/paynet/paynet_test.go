package paynet

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

func env(f *testkit.Fake) *vpos.Env {
	return &vpos.Env{ProviderCode: "paynet", Environment: vpos.EnvTest, HTTP: f, Creds: vpos.Credentials{"secretKey": "sck_test", "domain": "magaza.com"}}
}

var card = vpos.Card{Number: "4508034508034509", ExpMonth: "12", ExpYear: "2030", CVV: "000", Holder: "Ali Veli"}

func TestSale(t *testing.T) {
	f := &testkit.Fake{Default: `{"is_succeed":true,"code":0,"xact_id":"X1","id":"9","bank_authorization_code":"A1","reference_no":"PG1","amount":12.5}`}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 1250, Currency: vpos.TRY, Installment: 2, Kind: "sale", Card: card}
	r := a.Sale(context.Background(), env(f), req)
	if !r.Approved() || r.Refs["xactId"] != "X1" || r.AuthCode != "A1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	var b map[string]any
	_ = json.Unmarshal([]byte(f.Last()), &b)
	if f.Heads[0].Get("Authorization") != "Basic sck_test" || f.Paths[0] != "/v2/transaction/payment" || b["amount"].(float64) != 12.5 ||
		b["instalment"].(float64) != 2 || b["transaction_type"].(float64) != 1 || b["domain"] != "magaza.com" || b["month"].(float64) != 12 {
		t.Fatalf("istek hatalı: %s %v", f.Last(), f.Heads[0])
	}
	f.Default = `{"is_succeed":false,"code":1,"bank_error_id":"51","bank_error_message":"Yetersiz bakiye"}`
	if r := a.Sale(context.Background(), env(f), req); r.Status != vpos.StatusDeclined || r.Code != "51" {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	f.Default = `{"is_succeed":false,"code":7,"message":"unauthorized"}`
	if r := a.Sale(context.Background(), env(f), req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yetki hatası bekleniyordu: %+v", r)
	}
	f.Default = `{"is_succeed":false,"code":10,"message":"timeout"}`
	if r := a.Sale(context.Background(), env(f), req); !r.Ambiguous {
		t.Fatalf("belirsiz sonuç bekleniyordu: %+v", r)
	}
	if r := a.Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "PG1", Amount: 1, Currency: vpos.USD, Installment: 1, Card: card}); r.ErrorKind != vpos.ErrConfig {
		t.Fatal("TL dışı para birimi reddedilmeli")
	}
}

func TestThreeDS(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{
		"tds_initial": `{"code":0,"session_id":"S1","token_id":"T1","post_url":"https://pts-api.paynet.com.tr/v1/paynetjgate/tds_easy?session_id=S1&token_id=T1"}`,
		"tds_charge":  `{"is_succeed":true,"code":0,"xact_id":"X2","amount":"100.00","md_status":"1"}`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.TRY, Installment: 1, Kind: "preauth", Card: card}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || b.Init.Kind != vpos.ThreeDSRedirect || b.State["session"] != "S1" || !strings.Contains(f.Last(), `"return_url":"https://api.test/cb"`) {
		t.Fatalf("3D başlangıcı: %+v %+v %s", b, fail, f.Last())
	}
	r := a.Complete3DS(context.Background(), env(f), req, map[string]string{"session_id": "S1"}, b.State)
	if !r.Approved() || r.Refs["xactId"] != "X2" || !strings.Contains(f.Last(), `"transaction_type":3`) {
		t.Fatalf("onay bekleniyordu: %+v %s", r, f.Last())
	}
	if r := a.Complete3DS(context.Background(), env(f), req, map[string]string{"session_id": "BASKA"}, b.State); r.Approved() {
		t.Fatal("başka oturumun dönüşü kabul edilmemeli")
	}
	f.Resp["tds_charge"] = `{"is_succeed":true,"code":0,"xact_id":"X2","amount":"1.00"}`
	if r := a.Complete3DS(context.Background(), env(f), req, map[string]string{}, b.State); r.Approved() {
		t.Fatal("tutar uyuşmazlığında onay verilmemeli")
	}
}

func TestFollowUps(t *testing.T) {
	f := &testkit.Fake{Default: `{"code":0,"message":"ok"}`}
	a := &Adapter{}
	sale := vpos.FollowUp{OrderID: "PG3", OriginalAmount: 5000, Refs: map[string]string{"kind": "sale", "xactId": "X3"}}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: sale, Amount: 1000}); !r.Approved() || !strings.Contains(f.Last(), `"amount":"1000"`) {
		t.Fatalf("kısmi iade: %+v %s", r, f.Last())
	}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: sale, Amount: 5000}); !r.Approved() || !strings.Contains(f.Last(), `"amount":"0"`) {
		t.Fatalf("tam iade: %+v %s", r, f.Last())
	}
	pre := vpos.FollowUp{OrderID: "PG4", Refs: map[string]string{"kind": "preauth", "xactId": "X4"}}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: pre}); !r.Approved() || f.Paths[len(f.Paths)-1] != "/v1/transaction/preauth_reversal" {
		t.Fatalf("provizyon iptali: %+v", r)
	}
	if r := a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: pre, Amount: 750}); !r.Approved() || !strings.Contains(f.Last(), `"amount":"750"`) {
		t.Fatalf("kapama: %+v", r)
	}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: vpos.FollowUp{OrderID: "X"}, Amount: 1}); r.ErrorKind != vpos.ErrConfig {
		t.Fatal("xact_id olmadan iade yapılmamalı")
	}
	f.Default = `{"code":0,"Data":[{"is_succeed":true,"amount":50.0,"transaction_type":1}]}`
	if sr := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: sale}); !sr.Found || sr.State != vpos.SearchApproved || sr.Amount != 5000 {
		t.Fatalf("sorgu: %+v", sr)
	}
}
