package albaraka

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
	paths  []string
	bodies []map[string]any
	resp   map[string]string
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	op := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.paths, f.bodies = append(f.paths, op), append(f.bodies, m)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(f.resp[op]))}, nil
}

const key = "10,10,10,10,10,10,10,10"

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "albaraka", Environment: vpos.EnvTest, HTTP: d,
		Creds: vpos.Credentials{"merchantNo": "6700950031", "terminalNo": "67540050", "posnetId": "1010272261352072", "encKey": key}}
}

// Referans kütüphanenin birim testlerindeki bilinen MAC değerleri.
func TestMACGoldenVectors(t *testing.T) {
	cases := []struct {
		vals []string
		want string
	}{
		{[]string{"6700950031", "67540050", "5400619360964581", "056", "2001", "175"}, "xuhPbpcPJ6kVs7JeIXS8f06Cv0mb9cNPMfjp1HiB7Ew="},
		{[]string{"6700950031", "67540050", "021459486690000191", ""}, "qhLo/2Ro+vT81i0SMV/VHifDV9VzQQgK+7d8hlId9YM="},
		{[]string{"6700950031", "67540050", "1010028947569644", "jKOBaLBL3hQ+CREBPu1HBQQAAAA=", "02", "1"}, "kAKxvbwXvmrM6lapGx1UcRTs454tsSuPrBXV7oA7L7w="},
	}
	for _, c := range cases {
		if got := MAC(key, c.vals...); got != c.want {
			t.Errorf("MAC(%v) = %s, beklenen %s", c.vals, got, c.want)
		}
	}
	cb := map[string]string{"ECI": "02", "CAVV": "jKOBaLBL3hQ+CREBPu1HBQQAAAA=", "MdStatus": "1", "MdErrorMessage": "Authenticated", "MD": "0161010028947569644,0161010028947569644",
		"SecureTransactionId": "1010028947569644", "Mac": "r21kMm4nMqvJakjq47Jl+3fk2xrFPrDoTJFQGxkgkfk=", "MacParams": "ECI:CAVV:MdStatus:MdErrorMessage:MD:SecureTransactionId", "OrderId": "123"}
	if !VerifyCallbackMAC(key, cb) {
		t.Fatal("gerçek 3D dönüş MAC'i doğrulanmalı")
	}
	cb["ECI"] = ""
	if VerifyCallbackMAC(key, cb) {
		t.Fatal("değiştirilmiş dönüş reddedilmeli")
	}
}

func TestOrderIDFormats(t *testing.T) {
	if OrderID("PG1", false, false) != "00000000000000000PG1" || OrderID("PG1", true, true) != "TDS_00000000000000000PG1" || len(OrderID("PG1", true, false)) != 24 {
		t.Fatalf("sipariş no biçimi hatalı: %s %s", OrderID("PG1", false, false), OrderID("PG1", true, true))
	}
}

func TestThreeDSFlow(t *testing.T) {
	f := &fake{resp: map[string]string{"Sale": `{"ServiceResponseData":{"ResponseCode":"00","ResponseDescription":"Onaylandı"},"AuthCode":"123456","ReferenceCode":"R1","InstallmentData":{"InstallmentCount":0}}`}}
	a := &Adapter{}
	c := vpos.Card{Number: "5400619360964581", ExpMonth: "01", ExpYear: "2020", CVV: "056", Holder: "Ali Veli"}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGALB00000000000001X", Amount: 175, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: c}, CallbackURL: "https://api.test/cb"}
	begin, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || begin.Init.Kind != vpos.ThreeDSForm || !strings.Contains(begin.Init.Action, "epostest.albarakaturk.com.tr") {
		t.Fatalf("3D formu: %+v %+v", begin, fail)
	}
	if begin.Init.Fields["Mac"] != "xuhPbpcPJ6kVs7JeIXS8f06Cv0mb9cNPMfjp1HiB7Ew=" || begin.Init.Fields["ExpiredDate"] != "2001" || begin.Init.Fields["TransactionType"] != "Sale" {
		t.Fatalf("form alanları hatalı: %v", begin.Init.Fields)
	}
	cb := map[string]string{"MdStatus": "1", "SecureTransactionId": "S1", "CAVV": "CV", "ECI": "05", "MD": "MD1", "OrderId": req.OrderID, "Amount": "175",
		"MacParams": "MdStatus:SecureTransactionId:CAVV:ECI:MD"}
	cb["Mac"] = MAC(key, "1", "S1", "CV", "05", "MD1")
	res := a.Complete3DS(context.Background(), env(f), req, cb, begin.State)
	if !res.Approved() || res.AuthCode != "123456" || res.Refs["referenceCode"] != "R1" || res.Refs["secure"] != "1" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	b := f.bodies[0]
	if f.paths[0] != "Sale" || b["MAC"] != MAC(key, "6700950031", "67540050", "S1", "CV", "05", "1") || b["Amount"].(float64) != 175 || b["IsTDSecureMerchant"] != "Y" {
		t.Fatalf("provizyon isteği hatalı: %v", b)
	}
	cb["Mac"] = "sahte"
	if r := a.Complete3DS(context.Background(), env(f), req, cb, begin.State); r.ErrorKind != vpos.Err3DSFailed || len(f.bodies) != 1 {
		t.Fatalf("sahte MAC reddedilmeli: %+v", r)
	}
}

func TestRefundRulesAndSearch(t *testing.T) {
	f := &fake{resp: map[string]string{
		"Return":             `{"ServiceResponseData":{"ResponseCode":"00"}}`,
		"TransactionInquiry": `{"ServiceResponseData":{"ResponseCode":"0000"},"TransactionData":[{"TransactionStatus":"1","TransactionType":"Sale","Amount":"175","AuthCode":"A"},{"TransactionStatus":"1","TransactionType":"Return"}]}`,
	}}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PG1", OriginalAmount: 175, Currency: vpos.TRY, Refs: map[string]string{"secure": "1", "referenceCode": "R1", "txType": "Sale"}}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 100}); r.ErrorKind != vpos.ErrUnsupported {
		t.Fatalf("3D ödemede kısmi iade desteklenmemeli: %+v", r)
	}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 175}); !r.Approved() {
		t.Fatalf("tam iade onaylanmalı: %+v", r)
	}
	if b := f.bodies[0]; b["ReferenceCode"] != "R1" || b["MAC"] != MAC(key, "6700950031", "67540050", "R1", "") || b["Amount"] != nil {
		t.Fatalf("iade isteği hatalı: %v", b)
	}
	sr := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: fu})
	if !sr.Found || sr.State != vpos.SearchRefunded || sr.Amount != 175 || f.bodies[1]["OrderId"] != "TDS_00000000000000000PG1" {
		t.Fatalf("sorgu sonucu hatalı: %+v %v", sr, f.bodies[1])
	}
}
