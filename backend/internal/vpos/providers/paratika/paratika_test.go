package paratika

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

func env(f *testkit.Fake) *vpos.Env {
	return &vpos.Env{ProviderCode: "paratika", Environment: vpos.EnvTest, HTTP: f,
		Creds: vpos.Credentials{"merchant": "10000000", "merchantUser": "api@magaza.com", "merchantPassword": "pw", "secretKey": "sk"}}
}

var card = vpos.Card{Number: "4546711234567894", ExpMonth: "12", ExpYear: "2030", CVV: "000", Holder: "Ali Veli"}

func form(s string) url.Values { v, _ := url.ParseQuery(s); return v }

func TestSale(t *testing.T) {
	f := &testkit.Fake{Default: `{"responseCode":"00","responseMsg":"Approved","pgTranId":"P1","pgTranApprCode":"A1","merchantPaymentId":"PG1"}`}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 1875, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{Email: "a@b.c"}}
	r := a.Sale(context.Background(), env(f), req)
	if !r.Approved() || r.Refs["pgTranId"] != "P1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	v := form(f.Last())
	if v.Get("ACTION") != "SALE" || v.Get("AMOUNT") != "18.75" || v.Get("CARDEXPIRY") != "12.2030" || v.Get("MERCHANTPAYMENTID") != "PG1" || v.Get("MERCHANTPASSWORD") != "pw" || v.Get("CUSTOMER") != "a@b.c" {
		t.Fatalf("istek hatalı: %v", v)
	}
	f.Default = `{"responseCode":"99","errorCode":"ERR20051","errorMsg":"Insufficient funds"}`
	if r := a.Sale(context.Background(), env(f), req); r.Status != vpos.StatusDeclined || r.Code != "ERR20051" {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	f.Default = `{"responseCode":"98","errorCode":"ERR10010","errorMsg":"Invalid merchant user or password"}`
	if r := a.Sale(context.Background(), env(f), req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", r)
	}
}

func TestThreeDS(t *testing.T) {
	f := &testkit.Fake{Default: `{"responseCode":"00","sessionToken":"TOK123"}`}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || b.Init.Action != "https://test.paratika.com.tr/paratika/api/v2/post/sale3d/TOK123" || b.Init.Fields["pan"] != card.Number || b.Init.Fields["installmentCount"] != "3" {
		t.Fatalf("3D başlangıcı: %+v %+v", b, fail)
	}
	if v := form(f.Last()); v.Get("ACTION") != "SESSIONTOKEN" || v.Get("RETURNURL") != "https://api.test/cb" || v.Get("CARDPAN") != "" {
		t.Fatalf("oturum isteği kart içermemeli: %v", v)
	}
	cb := map[string]string{"merchantPaymentId": "PG2", "customerId": b.State["customer"], "sessionToken": "TOK123", "responseCode": "00", "random": "r1", "pgTranId": "P2"}
	cb["sdSha512"] = CallbackHash("sk", cb)
	if r := a.Complete3DS(context.Background(), env(f), req, cb, b.State); !r.Approved() || r.Refs["pgTranId"] != "P2" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if !strings.EqualFold(CallbackHash("sk", cb), vpos.SHA512Hex("PG2|"+b.State["customer"]+"|TOK123|00|r1|sk")) {
		t.Fatal("imza birleştirme sırası hatalı")
	}
	cb["responseCode"], cb["errorCode"] = "99", "ERR30002"
	cb["sdSha512"] = CallbackHash("sk", cb)
	if r := a.Complete3DS(context.Background(), env(f), req, cb, b.State); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("3D hatası bekleniyordu: %+v", r)
	}
	cb["responseCode"], cb["sdSha512"] = "00", "forged"
	f.Default = `{"responseCode":"00","transactionList":[]}`
	if r := a.Complete3DS(context.Background(), env(f), req, cb, b.State); r.Approved() {
		t.Fatal("sahte imza kabul edilmemeli")
	}
}

func TestSearch(t *testing.T) {
	a := &Adapter{}
	f := &testkit.Fake{Default: `{"responseCode":"00","transactionList":[{"transactionType":"SALE","transactionStatus":"AP","amount":"100.00"},{"transactionType":"REFUND","transactionStatus":"AP","amount":"25.00"}]}`}
	sr := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PG3"}})
	if !sr.Found || sr.State != vpos.SearchPartiallyRefunded || sr.Amount != 10000 || sr.Refunded != 2500 {
		t.Fatalf("sorgu: %+v", sr)
	}
	f.Default = `{"responseCode":"00","transactionList":[{"transactionType":"VOID","transactionStatus":"AP"},{"transactionType":"SALE","transactionStatus":"AP","amount":"100.00"}]}`
	if sr := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PG3"}}); sr.State != vpos.SearchCancelled {
		t.Fatalf("iptal bekleniyordu: %+v", sr)
	}
}

// VakıfPayS ve ZiraatPay aynı API'yi kendi adreslerinde sunar.
func TestBrandsUseOwnHosts(t *testing.T) {
	for code, host := range map[string]string{"vakifpays": "https://testpos.vakifpays.com.tr/vakifpays/api/v2", "ziraatpay": "https://test.ziraatpay.com.tr/ziraatpay/api/v2"} {
		p, ok := vpos.Lookup(code)
		if !ok {
			t.Fatalf("%s kayıtlı değil", code)
		}
		f := &testkit.Fake{Default: `{"responseCode":"00","sessionToken":"TOK"}`}
		b, r := p.(vpos.ThreeDSer).Begin3DS(context.Background(), env(f), &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "O1", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://cb"})
		if r != nil || b.Init.Action != host+"/post/sale3d/TOK" || f.URLs()[0] != host {
			t.Fatalf("%s: %+v %+v %v", code, b, r, f.URLs())
		}
	}
}
