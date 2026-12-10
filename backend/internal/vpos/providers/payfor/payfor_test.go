package payfor

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

type fake struct{ last, resp string }

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.last = string(b)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/xml"}}, Body: io.NopCloser(strings.NewReader(f.resp))}, nil
}

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "qnb", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{
		"mbrId": "5", "merchantId": "085300000009704", "userCode": "QNB_API_KULLANICI_3DPAY", "userPass": "UcBN0", "merchantPass": "12345678",
	}}
}

func qnb() *Adapter { return &Adapter{bank: banks[0]} }

var card = vpos.Card{Number: "4155650100416111", ExpMonth: "11", ExpYear: "2030", CVV: "715", Holder: "Şeyma Çelik"}

func TestHash3DFormula(t *testing.T) {
	f := map[string]string{"MbrId": "5", "OrderId": "O1", "PurchAmount": "100.25", "OkUrl": "https://x/ok", "FailUrl": "https://x/fail", "TxnType": "Auth", "InstallmentCount": "0", "Rnd": "abc"}
	want := vpos.SHA1B64("5O1100.25https://x/okhttps://x/failAuth0abc" + "12345678")
	if got := hash3D(f, "12345678"); got != want {
		t.Fatalf("hash uyuşmuyor: %s != %s", got, want)
	}
}

func TestSaleRequestShape(t *testing.T) {
	f := &fake{resp: `<PayforResponse><OrderId>O1</OrderId><AuthCode>123456</AuthCode><ProcReturnCode>00</ProcReturnCode><TxnResult>Success</TxnResult><HostRefNum>HRN</HostRefNum></PayforResponse>`}
	res := qnb().Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O1", Amount: 10025, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card})
	if !res.Approved() || res.AuthCode != "123456" || res.RRN != "HRN" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	for _, w := range []string{"<TxnType>Auth</TxnType>", "<PurchAmount>100.25</PurchAmount>", "<InstallmentCount>3</InstallmentCount>", "<Expiry>1130</Expiry>", "<SecureType>NonSecure</SecureType>", "<CardHolderName>Seyma Celik</CardHolderName>"} {
		if !strings.Contains(f.last, w) {
			t.Errorf("istekte %s yok: %s", w, f.last)
		}
	}
}

func TestDeclinedVsConfigError(t *testing.T) {
	dec := qnb().Sale(context.Background(), env(&fake{resp: `<PayforResponse><ProcReturnCode>51</ProcReturnCode><ErrMsg>Yetersiz bakiye</ErrMsg></PayforResponse>`}), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if dec.Status != vpos.StatusDeclined {
		t.Fatalf("red bekleniyordu: %+v", dec)
	}
	cfg := qnb().Sale(context.Background(), env(&fake{resp: `<PayforResponse><ProcReturnCode>V014</ProcReturnCode><ErrMsg>Üye işyeri bilgisi hatalı</ErrMsg></PayforResponse>`}), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if cfg.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", cfg)
	}
}

func TestThreeDSPayCallbackHash(t *testing.T) {
	a := qnb()
	e := env(&fake{})
	ac, _ := load(e, true)
	cb := map[string]string{"OrderId": "O1", "AuthCode": "A1", "ProcReturnCode": "00", "3DStatus": "1", "ResponseRnd": "rr", "HostRefNum": "H1", "TransId": "T1"}
	cb["ResponseHash"] = vpos.SHA1B64(ac.merchantID + ac.merchantPass + "O1" + "A1" + "00" + "1" + "rr" + ac.user)
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "O1", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale"}}
	res := a.Complete3DS(context.Background(), e, req, cb, map[string]string{"model": "3DPay"})
	if !res.Approved() || res.AuthCode != "A1" || res.RRN != "H1" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	cb["ResponseHash"] = "bogus"
	if r := a.Complete3DS(context.Background(), e, req, cb, map[string]string{"model": "3DPay"}); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("hash reddi bekleniyordu: %+v", r)
	}
}

func TestBegin3DSSigned(t *testing.T) {
	b, fail := qnb().Begin3DS(context.Background(), env(&fake{}), &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "O1", Amount: 5000, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api/cb"})
	if fail != nil {
		t.Fatal(fail)
	}
	f := b.Init.Fields
	if hash3D(f, "12345678") != f["Hash"] || f["SecureType"] != "3DPay" || b.Init.Action != "https://vpostest.qnb.com.tr/Gateway/Default.aspx" {
		t.Fatalf("3D formu hatalı: %+v", b.Init)
	}
}
