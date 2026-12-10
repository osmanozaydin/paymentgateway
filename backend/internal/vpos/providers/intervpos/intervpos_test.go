package intervpos

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

type fake struct{ last, resp string }

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.last = string(b)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/plain"}}, Body: io.NopCloser(strings.NewReader(f.resp))}, nil
}

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "denizbank", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{"shopCode": "3123", "userCode": "InterTestApi", "userPass": "3", "storeKey": "gDg1N"}}
}

var card = vpos.Card{Number: "4090700101174272", ExpMonth: "12", ExpYear: "2030", CVV: "104", Holder: "Test"}

func TestParseResponse(t *testing.T) {
	m, err := parseResponse("ProcReturnCode=00;;TransId=T1;;AuthCode=A1;;ErrorMessage=;;OrderId=O=1")
	if err != nil || m["ProcReturnCode"] != "00" || m["TransId"] != "T1" || m["OrderId"] != "O=1" {
		t.Fatalf("ayrıştırma hatalı: %v %v", m, err)
	}
	if _, err := parseResponse("<html>hata</html>"); err == nil {
		t.Fatal("HTML yanıt hata olmalı")
	}
}

func TestSaleRequestAndResult(t *testing.T) {
	f := &fake{resp: "ProcReturnCode=00;;TransId=T1;;AuthCode=A1;;HostRefNum=H1;;OrderId=O1;;ErrorMessage="}
	res := (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O1", Amount: 12050, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if !res.Approved() || res.AuthCode != "A1" || res.RRN != "H1" || res.ProviderTxID != "T1" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	q, _ := url.ParseQuery(f.last)
	if q.Get("PurchAmount") != "120.50" || q.Get("Currency") != "949" || q.Get("Expiry") != "1230" || q.Get("CardType") != "0" || q.Get("SecureType") != "NonSecure" || q.Get("InstallmentCount") != "" {
		t.Fatalf("istek alanları hatalı: %v", q)
	}
	dec := (&Adapter{}).Sale(context.Background(), env(&fake{resp: "ProcReturnCode=51;;ErrorCode=51;;ErrorMessage=Yetersiz bakiye"}), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if dec.Status != vpos.StatusDeclined {
		t.Fatalf("red bekleniyordu: %+v", dec)
	}
}

func TestFormHashAndCallbackVerification(t *testing.T) {
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "O1", Amount: 5000, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api/cb"}
	b, fail := a.Begin3DS(context.Background(), env(&fake{}), req)
	if fail != nil {
		t.Fatal(fail)
	}
	if hash3D(b.Init.Fields, "gDg1N") != b.Init.Fields["Hash"] || b.Init.Action != "https://test.inter-vpos.com.tr/mpi/Default.aspx" {
		t.Fatalf("3D formu hatalı: %+v", b.Init)
	}
	cb := map[string]string{"ShopCode": "3123", "OrderId": "O1", "AuthCode": "A1", "ProcReturnCode": "00", "3DStatus": "1", "HostRefNum": "H1", "TransId": "T1", "HASHPARAMS": "ShopCode:OrderId:AuthCode:ProcReturnCode:3DStatus:"}
	cb["HASH"] = vpos.SHA1B64("3123O1A1001" + "gDg1N")
	if r := a.Complete3DS(context.Background(), env(&fake{}), req, cb, map[string]string{"model": "3DPay"}); !r.Approved() || r.RRN != "H1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	cb["HASH"] = "bogus"
	if r := a.Complete3DS(context.Background(), env(&fake{}), req, cb, map[string]string{"model": "3DPay"}); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("hash reddi bekleniyordu: %+v", r)
	}
}
