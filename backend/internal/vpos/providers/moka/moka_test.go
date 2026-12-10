package moka

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

func env(f *testkit.Fake) *vpos.Env {
	return &vpos.Env{ProviderCode: "moka", Environment: vpos.EnvTest, HTTP: f, Creds: vpos.Credentials{"dealerCode": "1731", "username": "TestMoka2", "password": "HYSYHDS8DU8HU"}}
}

var card = vpos.Card{Number: "5555555555555555", ExpMonth: "12", ExpYear: "2030", CVV: "000", Holder: "Ali Veli"}

func TestCheckKey(t *testing.T) {
	if CheckKey("1731", "TestMoka2", "HYSYHDS8DU8HU") != vpos.SHA256Hex("1731MKTestMoka2PDHYSYHDS8DU8HU") {
		t.Fatal("CheckKey birleştirme sırası hatalı")
	}
}

func TestSaleApprovedAndDeclined(t *testing.T) {
	f := &testkit.Fake{Default: `{"Data":{"IsSuccessful":true,"ResultCode":"","ResultMessage":"","VirtualPosOrderId":"ORDER-1"},"ResultCode":"Success"}`}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 2750, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card}
	r := a.Sale(context.Background(), env(f), req)
	if !r.Approved() || r.Refs["virtualPosOrderId"] != "ORDER-1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	var body map[string]map[string]any
	_ = json.Unmarshal([]byte(f.Last()), &body)
	pr := body["PaymentDealerRequest"]
	if !strings.HasSuffix(f.Paths[0], "/PaymentDealer/DoDirectPayment") || pr["Amount"].(float64) != 27.5 || pr["InstallmentNumber"].(float64) != 3 ||
		pr["Currency"] != "TL" || pr["OtherTrxCode"] != "PG1" || body["PaymentDealerAuthentication"]["CheckKey"] == "" {
		t.Fatalf("istek hatalı: %s", f.Last())
	}
	f.Default = `{"Data":{"IsSuccessful":false,"ResultCode":"51","ResultMessage":"Yetersiz bakiye"},"ResultCode":"Success"}`
	if r := a.Sale(context.Background(), env(f), req); r.Status != vpos.StatusDeclined || r.Code != "51" {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	f.Default = `{"Data":null,"ResultCode":"PaymentDealer.CheckPaymentDealerAuthentication.InvalidAccount"}`
	if r := a.Sale(context.Background(), env(f), req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", r)
	}
	f.Default = `{"Data":null,"ResultCode":"EX","Exception":"boom"}`
	if r := a.Sale(context.Background(), env(f), req); !r.Ambiguous || r.Retryable {
		t.Fatalf("belirsiz sonuç bekleniyordu: %+v", r)
	}
}

func TestThreeDS(t *testing.T) {
	f := &testkit.Fake{Default: `{"Data":{"Url":"https://service.refmokaunited.com/PaymentDealerThreeDProcess?threeDTrxCode=abc","CodeForHash":"3a1b9b5b-5ea0-4a2c"},"ResultCode":"Success"}`}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || b.Init.Kind != vpos.ThreeDSRedirect || !strings.Contains(b.Init.URL, "threeDTrxCode") {
		t.Fatalf("3D başlangıcı: %+v %+v", b, fail)
	}
	if !strings.Contains(f.Last(), `"RedirectUrl":"https://api.test/cb"`) || !strings.Contains(f.Last(), `"ReturnHash":1`) {
		t.Fatalf("3D isteği: %s", f.Last())
	}
	ok := map[string]string{"hashValue": CallbackHash("3a1b9b5b-5ea0-4a2c", true), "resultCode": "", "trxCode": "T1", "OtherTrxCode": "PG2"}
	if r := a.Complete3DS(context.Background(), env(f), req, ok, b.State); !r.Approved() {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	bad := map[string]string{"hashValue": CallbackHash("3a1b9b5b-5ea0-4a2c", false), "resultCode": "PaymentDealer.DoDirectPayment3dRequest.InsufficientBalance", "resultMessage": "Yetersiz bakiye", "OtherTrxCode": "PG2"}
	if r := a.Complete3DS(context.Background(), env(f), req, bad, b.State); r.Approved() {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	// Sahte imza: sorgu da bulamazsa reddedilir.
	f.Default = `{"Data":{"IsSuccessful":false},"ResultCode":"Success"}`
	forged := map[string]string{"hashValue": "deadbeef", "OtherTrxCode": "PG2"}
	if r := a.Complete3DS(context.Background(), env(f), req, forged, b.State); r.Approved() || r.Code != "HASH_MISMATCH" {
		t.Fatalf("sahte imza reddedilmeli: %+v", r)
	}
	if r := a.Complete3DS(context.Background(), env(f), req, map[string]string{"hashValue": ok["hashValue"], "OtherTrxCode": "BASKA"}, b.State); r.Approved() {
		t.Fatal("başka siparişin dönüşü kabul edilmemeli")
	}
}

func TestSearchStates(t *testing.T) {
	a := &Adapter{}
	cases := map[string]vpos.SearchState{
		`{"PaymentStatus":2,"TrxStatus":1,"Amount":100.0,"RefAmount":0}`:  vpos.SearchApproved,
		`{"PaymentStatus":2,"TrxStatus":1,"Amount":100.0,"RefAmount":10}`: vpos.SearchPartiallyRefunded,
		`{"PaymentStatus":1,"TrxStatus":1,"Amount":100.0}`:                vpos.SearchPreauth,
		`{"PaymentStatus":3,"TrxStatus":1,"Amount":100.0}`:                vpos.SearchCancelled,
		`{"PaymentStatus":4,"TrxStatus":1,"Amount":100.0}`:                vpos.SearchRefunded,
		`{"PaymentStatus":2,"TrxStatus":2,"Amount":100.0}`:                vpos.SearchDeclined,
	}
	for pd, want := range cases {
		f := &testkit.Fake{Default: `{"Data":{"IsSuccessful":true,"PaymentDetail":` + pd + `},"ResultCode":"Success"}`}
		sr := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PG3"}})
		if !sr.Found || sr.State != want || sr.Amount != 10000 {
			t.Errorf("%s → %+v (beklenen %s)", pd, sr, want)
		}
	}
}

func TestFollowUps(t *testing.T) {
	f := &testkit.Fake{Default: `{"Data":{"IsSuccessful":true,"ResultCode":"00","RefundRequestId":77},"ResultCode":"Success"}`}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PG4", Refs: map[string]string{"virtualPosOrderId": "V4"}}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 1050}); !r.Approved() || !strings.Contains(f.Last(), `"Amount":10.50`) || !strings.Contains(f.Last(), `"VirtualPosOrderId":"V4"`) {
		t.Fatalf("iade: %+v %s", r, f.Last())
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() || !strings.HasSuffix(f.Paths[len(f.Paths)-1], "DoVoid") {
		t.Fatalf("iptal: %+v", r)
	}
	if r := a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: fu, Amount: 500}); !r.Approved() || !strings.HasSuffix(f.Paths[len(f.Paths)-1], "DoCapture") {
		t.Fatalf("kapama: %+v", r)
	}
	f.Default = `{"Data":null,"ResultCode":"PaymentDealer.DoCreateRefundRequest.InvalidAmount"}`
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 999999}); r.Status != vpos.StatusDeclined {
		t.Fatalf("geçersiz iade reddedilmeli: %+v", r)
	}
}
