package nestpay

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

// Vektörler mewebstudio/pos test paketinden (ClientId=190100000, StoreKey=123456).
func TestHash3DVectors(t *testing.T) {
	cases := []struct {
		name     string
		fields   map[string]string
		expected string
	}{
		{"3d_pay", map[string]string{
			"clientid": "190100000", "storetype": "3d_pay", "amount": "100.25", "oid": "order222",
			"okUrl": "https://domain.com/success", "failUrl": "https://domain.com/fail_url", "rnd": "rand", "lang": "tr",
			"currency": "949", "taksit": "", "islemtipi": "Auth", "firmaadi": "siparis veren", "Email": "test@test.com", "hashAlgorithm": "ver3",
		}, "/uPxhEKWCEGi3NsDOOQ4u8Hu5g71v5GWspOid70WehTWEz97PqxG3IN1Jv5jsbOXOw3Z3Rr/0UtywzEgbqFfdA=="},
		{"3d", map[string]string{
			"clientid": "190100000", "storetype": "3d", "amount": "100.25", "oid": "order222",
			"okUrl": "https://domain.com/success", "failUrl": "https://domain.com/fail_url", "rnd": "12345", "hashAlgorithm": "ver3",
			"lang": "tr", "currency": "949", "islemtipi": "Auth", "taksit": "",
		}, "4aUsG5hqlIFLc9s8PKc5rWb2OLhmxDDewNgKa2XrwoYCIxlyVq8Fjl4IVaZzoqL983CfTseicmnTA0PjZr74xg=="},
	}
	for _, c := range cases {
		if got := Hash3D(c.fields, "123456"); got != c.expected {
			t.Errorf("%s: hash uyuşmuyor\n got  %s\n want %s", c.name, got, c.expected)
		}
	}
}

// sahte HTTP taşıyıcı: isteği yakalar, hazır yanıt döner.
type fakeDoer struct {
	last string
	resp string
	code int
}

func (f *fakeDoer) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.last = string(b)
	code := f.code
	if code == 0 {
		code = 200
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"text/xml; charset=ISO-8859-9"}}, Body: io.NopCloser(strings.NewReader(f.resp))}, nil
}

func testEnv(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{
		ProviderCode: "isbank", Environment: vpos.EnvTest, HTTP: d,
		Creds: vpos.Credentials{"clientId": "190100000", "username": "ISBANKAPI", "password": "ISBANK07", "storeKey": "123456"},
	}
}

func isbank() *Adapter {
	for _, b := range banks {
		if b.Code == "isbank" {
			return New(b)
		}
	}
	panic("isbank yok")
}

func TestSaleApprovedAndRequestShape(t *testing.T) {
	f := &fakeDoer{resp: `<?xml version="1.0" encoding="ISO-8859-9"?><CC5Response><OrderId>ORD1</OrderId><GroupId>ORD1</GroupId><Response>Approved</Response><AuthCode>P12345</AuthCode><HostRefNum>HR1</HostRefNum><ProcReturnCode>00</ProcReturnCode><TransId>TID1</TransId><ErrMsg></ErrMsg><Extra><ERRORCODE></ERRORCODE></Extra></CC5Response>`}
	res := isbank().Sale(context.Background(), testEnv(f), &vpos.PaymentRequest{
		OrderID: "ORD1", Amount: 10025, Currency: vpos.TRY, Installment: 3, Kind: "sale",
		Card:     vpos.Card{Number: "4508034508034509", ExpMonth: "12", ExpYear: "2030", CVV: "000"},
		Customer: vpos.Customer{IP: "127.0.0.1"},
	})
	if !res.Approved() || res.AuthCode != "P12345" || res.RRN != "HR1" || res.ProviderTxID != "TID1" {
		t.Fatalf("beklenmeyen sonuç: %+v", res)
	}
	for _, want := range []string{"<Type>Auth</Type>", "<Total>100.25</Total>", "<Currency>949</Currency>", "<Taksit>3</Taksit>", "<Expires>12/30</Expires>", "<Mode>P</Mode>", "<ClientId>190100000</ClientId>"} {
		if !strings.Contains(f.last, want) {
			t.Errorf("istekte %s yok: %s", want, f.last)
		}
	}
	if raw := res.Raw; raw == nil {
		t.Error("raw boş")
	}
}

func TestSaleDeclinedAndTechnical(t *testing.T) {
	d := &fakeDoer{resp: `<CC5Response><Response>Declined</Response><ProcReturnCode>51</ProcReturnCode><ErrMsg>Yetersiz bakiye</ErrMsg><Extra><ERRORCODE>CORE-2508</ERRORCODE></Extra></CC5Response>`}
	res := isbank().Sale(context.Background(), testEnv(d), &vpos.PaymentRequest{OrderID: "X", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: vpos.Card{Number: "4508034508034509", ExpMonth: "01", ExpYear: "2030", CVV: "1"}})
	if res.Status != vpos.StatusDeclined || res.ErrorKind != vpos.ErrDeclined || res.Retryable {
		t.Fatalf("red bekleniyordu: %+v", res)
	}
	srv := &fakeDoer{resp: "boom", code: 503}
	res = isbank().Sale(context.Background(), testEnv(srv), &vpos.PaymentRequest{OrderID: "X", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: vpos.Card{Number: "4508034508034509", ExpMonth: "01", ExpYear: "2030", CVV: "1"}})
	// Banka 5xx döndü: istek bankaya ulaştı → sonuç belirsiz; failover YAPILMAZ (çifte çekim riski), önce sorgulanır.
	if res.ErrorKind != vpos.ErrTechnical || res.Retryable || !res.Ambiguous {
		t.Fatalf("belirsiz teknik hata bekleniyordu: %+v", res)
	}
}

type failDoer struct{ err error }

func (f failDoer) Do(*http.Request) (*http.Response, error) { return nil, f.err }

func TestConnectFailureIsRetryableNotAmbiguous(t *testing.T) {
	// Bağlantı hiç kurulamadı (istek yazılmadı): failover güvenli.
	env := testEnv(failDoer{err: io.ErrClosedPipe})
	res := isbank().Sale(context.Background(), env, &vpos.PaymentRequest{OrderID: "X", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale",
		Card: vpos.Card{Number: "4508034508034509", ExpMonth: "01", ExpYear: "2030", CVV: "1"}})
	if res.ErrorKind != vpos.ErrTechnical || res.Ambiguous {
		t.Fatalf("belirsiz olmayan teknik hata bekleniyordu: %+v", res)
	}
}

func TestComplete3DPayRejectsBadHash(t *testing.T) {
	a := isbank()
	env := testEnv(&fakeDoer{})
	cb := map[string]string{"oid": "ORD1", "mdStatus": "1", "Response": "Approved", "ProcReturnCode": "00", "AuthCode": "A1", "HASH": "bogus", "storetype": "3d_pay"}
	res := a.Complete3DS(context.Background(), env, &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "ORD1", Amount: 100, Currency: vpos.TRY, Installment: 1}}, cb, map[string]string{"model": "3d_pay"})
	if res.ErrorKind != vpos.Err3DSFailed || res.Code != "HASH_MISMATCH" {
		t.Fatalf("hash reddi bekleniyordu: %+v", res)
	}
	// Doğru hash ile onay
	delete(cb, "HASH")
	cb["HASH"] = Hash3D(cb, "123456")
	res = a.Complete3DS(context.Background(), env, &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "ORD1", Amount: 100, Currency: vpos.TRY, Installment: 1}}, cb, map[string]string{"model": "3d_pay"})
	if !res.Approved() || res.AuthCode != "A1" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	// mdStatus başarısız
	cb["mdStatus"] = "0"
	cb["HASH"] = Hash3D(cb, "123456")
	res = a.Complete3DS(context.Background(), env, &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "ORD1"}}, cb, map[string]string{"model": "3d_pay"})
	if res.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("3D başarısız bekleniyordu: %+v", res)
	}
}

func TestBegin3DSFormIsSigned(t *testing.T) {
	a := isbank()
	b, fail := a.Begin3DS(context.Background(), testEnv(&fakeDoer{}), &vpos.ThreeDSRequest{
		PaymentRequest: vpos.PaymentRequest{OrderID: "ORD1", Amount: 10025, Currency: vpos.TRY, Installment: 1, Kind: "sale",
			Card: vpos.Card{Number: "4508034508034509", ExpMonth: "12", ExpYear: "2030", CVV: "000"}},
		CallbackURL: "https://api.example.com/cb",
	})
	if fail != nil {
		t.Fatalf("beklenmeyen hata: %+v", fail)
	}
	f := b.Init.Fields
	if f["amount"] != "100.25" || f["storetype"] != "3d_pay" || f["hashAlgorithm"] != "ver3" {
		t.Fatalf("form alanları hatalı: %+v", f)
	}
	if got := Hash3D(f, "123456"); got != f["hash"] {
		t.Fatalf("form hash'i tutarsız")
	}
	if b.Init.Action != assecoTest.Gate {
		t.Fatalf("test ortamı gate URL'si bekleniyordu, gelen %s", b.Init.Action)
	}
}

func TestCustomBankRequiresURLs(t *testing.T) {
	var custom *Adapter
	for _, b := range banks {
		if b.Code == "nestpay-custom" {
			custom = New(b)
		}
	}
	env := testEnv(&fakeDoer{})
	env.Environment = vpos.EnvLive
	res := custom.Sale(context.Background(), env, &vpos.PaymentRequest{OrderID: "X", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: vpos.Card{Number: "4508034508034509", ExpMonth: "01", ExpYear: "2030", CVV: "1"}})
	if res.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", res)
	}
}
