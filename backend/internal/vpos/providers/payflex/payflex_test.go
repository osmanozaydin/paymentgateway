package payflex

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

type fake struct {
	resp []string
	urls []string
	body []string
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.urls = append(f.urls, r.URL.String())
	f.body = append(f.body, string(b))
	out := "<VposResponse><ResultCode>9999</ResultCode></VposResponse>"
	if len(f.resp) > 0 {
		out, f.resp = f.resp[0], f.resp[1:]
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/xml"}}, Body: io.NopCloser(strings.NewReader(out))}, nil
}

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "ziraat-payflex", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{"merchantId": "000000000000001", "password": "pw", "terminalId": "VP000001"}}
}

func vak() *Adapter { return &Adapter{bank: banks[0]} } // Ziraat PayFlex

var card = vpos.Card{Number: "4938410111111111", ExpMonth: "12", ExpYear: "2030", CVV: "123", Holder: "Ali Veli"}

func prmstr(t *testing.T, body string) string {
	t.Helper()
	q, err := url.ParseQuery(body)
	if err != nil || q.Get("prmstr") == "" {
		t.Fatalf("prmstr yok: %q", body)
	}
	return q.Get("prmstr")
}

func TestSaleRequestAndMapping(t *testing.T) {
	f := &fake{resp: []string{"<VposResponse><ResultCode>0000</ResultCode><TransactionId>TX1</TransactionId><AuthCode>A1</AuthCode><Rrn>R1</Rrn><OrderId>O1</OrderId></VposResponse>"}}
	res := vak().Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O1", Amount: 12050, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "1.2.3.4"}})
	if !res.Approved() || res.Refs["transactionId"] != "TX1" || res.AuthCode != "A1" || res.RRN != "R1" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	if f.urls[0] != "https://preprod.payflex.com.tr/Ziraatbank/VposWeb/v3/Vposreq.aspx" {
		t.Fatalf("test URL'si kullanılmalı: %s", f.urls[0])
	}
	x := prmstr(t, f.body[0])
	for _, w := range []string{"<TransactionType>Sale</TransactionType>", "<CurrencyAmount>120.50</CurrencyAmount>", "<CurrencyCode>949</CurrencyCode>", "<Expiry>203012</Expiry>", "<NumberOfInstallments>3</NumberOfInstallments>", "<ClientIp>1.2.3.4</ClientIp>", "<TerminalNo>VP000001</TerminalNo>"} {
		if !strings.Contains(x, w) {
			t.Fatalf("istekte %q yok: %s", w, x)
		}
	}
	dec := vak().Sale(context.Background(), env(&fake{resp: []string{"<VposResponse><ResultCode>0057</ResultCode><ResultDetail>Islem yapmaya yetkiniz yok</ResultDetail></VposResponse>"}}),
		&vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if dec.Status != vpos.StatusDeclined {
		t.Fatalf("red bekleniyordu: %+v", dec)
	}
	cfg := vak().Sale(context.Background(), env(&fake{resp: []string{"<VposResponse><ResultCode>0001</ResultCode><ResultDetail>Gecersiz MerchantId</ResultDetail></VposResponse>"}}),
		&vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if cfg.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", cfg)
	}
}

func TestThreeDSFlow(t *testing.T) {
	a := vak()
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "O1", Amount: 5000, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "9.9.9.9"}}, CallbackURL: "https://api/cb"}
	enroll := "<IPaySecure><Message><VERes><Status>Y</Status><PaReq>PQ</PaReq><ACSUrl>https://acs/x</ACSUrl><TermUrl>https://mpi/term</TermUrl><MD>MDX</MD></VERes></Message></IPaySecure>"
	f := &fake{resp: []string{enroll}}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil {
		t.Fatal(fail)
	}
	if !b.NeedsCard || b.Init.Action != "https://acs/x" || b.Init.Fields["PaReq"] != "PQ" || b.Init.Fields["MD"] != "MDX" || b.Init.Fields["TermUrl"] != "https://mpi/term" || b.State["vid"] == "" {
		t.Fatalf("3D başlangıç hatalı: %+v", b)
	}
	q, _ := url.ParseQuery(f.body[0])
	if q.Get("PurchaseAmount") != "50.00" || q.Get("ExpiryDate") != "3012" || q.Get("BrandName") != "100" || q.Get("SuccessUrl") != "https://api/cb" || q.Get("Pan") != card.Number {
		t.Fatalf("enrollment alanları hatalı: %v", q)
	}

	// Başarılı callback → provizyon (kartla)
	vid := b.State["vid"]
	cb := map[string]string{"Status": "Y", "Eci": "05", "Cavv": "CV", "VerifyEnrollmentRequestId": vid}
	pf := &fake{resp: []string{"<VposResponse><ResultCode>0000</ResultCode><TransactionId>TX9</TransactionId><AuthCode>AU</AuthCode></VposResponse>"}}
	full := *req
	full.Card = card
	r := a.Complete3DS(context.Background(), env(pf), &full, cb, b.State)
	if !r.Approved() || r.Refs["transactionId"] != "TX9" {
		t.Fatalf("3D onayı bekleniyordu: %+v", r)
	}
	x := prmstr(t, pf.body[0])
	for _, w := range []string{"<ECI>05</ECI>", "<CAVV>CV</CAVV>", "<MpiTransactionId>" + vid + "</MpiTransactionId>", "<Pan>" + card.Number + "</Pan>", "<CardHoldersName>Ali Veli</CardHoldersName>", "<TransactionId>O1</TransactionId>"} {
		if !strings.Contains(x, w) {
			t.Fatalf("provizyon isteğinde %q yok: %s", w, x)
		}
	}

	// başarısız 3D / yanlış vid / kart yok → banka çağrılmaz
	for name, tc := range map[string]struct {
		cb   map[string]string
		card vpos.Card
	}{
		"status": {map[string]string{"Status": "N", "ErrorMessage": "red", "VerifyEnrollmentRequestId": vid}, card},
		"vid":    {map[string]string{"Status": "Y", "VerifyEnrollmentRequestId": "baska"}, card},
		"card":   {cb, vpos.Card{}},
	} {
		nf := &fake{}
		rr := full
		rr.Card = tc.card
		out := a.Complete3DS(context.Background(), env(nf), &rr, tc.cb, b.State)
		if out.Approved() || len(nf.body) != 0 {
			t.Fatalf("%s: reddedilmeli ve banka çağrılmamalı: %+v", name, out)
		}
	}
}

func TestEnrollmentErrors(t *testing.T) {
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "O1", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api/cb"}
	_, fail := vak().Begin3DS(context.Background(), env(&fake{resp: []string{"<IPaySecure><Message><VERes><Status>N</Status></VERes></Message></IPaySecure>"}}), req)
	if fail == nil || fail.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("kayıtlı olmayan kart 3D hatası olmalı: %+v", fail)
	}
}

func TestFollowUps(t *testing.T) {
	ok := "<VposResponse><ResultCode>0000</ResultCode><TransactionId>TX2</TransactionId></VposResponse>"
	f := &fake{resp: []string{ok, ok, ok}}
	a := vak()
	refs := map[string]string{"transactionId": "TX1"}
	fu := vpos.FollowUp{Refs: refs, Currency: vpos.TRY, CustomerIP: "1.1.1.1"}
	if r := a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: fu, Amount: 500}); !r.Approved() {
		t.Fatalf("capture: %+v", r)
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() {
		t.Fatalf("cancel: %+v", r)
	}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 250}); !r.Approved() {
		t.Fatalf("refund: %+v", r)
	}
	want := []struct{ typ, amt string }{{"Capture", "5.00"}, {"Cancel", ""}, {"Refund", "2.50"}}
	for i, w := range want {
		x := prmstr(t, f.body[i])
		if !strings.Contains(x, "<TransactionType>"+w.typ+"</TransactionType>") || !strings.Contains(x, "<ReferenceTransactionId>TX1</ReferenceTransactionId>") {
			t.Fatalf("%s isteği hatalı: %s", w.typ, x)
		}
		if w.amt != "" && !strings.Contains(x, "<CurrencyAmount>"+w.amt+"</CurrencyAmount>") {
			t.Fatalf("%s tutarı hatalı: %s", w.typ, x)
		}
		if w.typ != "Capture" && strings.Contains(x, "TerminalNo") {
			t.Fatalf("%s isteğinde TerminalNo olmamalı", w.typ)
		}
	}
}

func TestSearch(t *testing.T) {
	found := "<SearchResponse><ResponseInfo><ResponseCode>0000</ResponseCode></ResponseInfo><TransactionSearchResultInfo>" +
		"<TransactionSearchResultInfo><TransactionType>Sale</TransactionType><ResultCode>0000</ResultCode><IsCanceled>false</IsCanceled><IsRefunded>true</IsRefunded><CurrencyAmount>50.00</CurrencyAmount><AuthCode>A</AuthCode></TransactionSearchResultInfo>" +
		"</TransactionSearchResultInfo></SearchResponse>"
	f := &fake{resp: []string{found}}
	r := vak().Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "O1"}})
	if !r.Found || r.State != vpos.SearchRefunded || r.Amount != 5000 || r.AuthCode != "A" {
		t.Fatalf("iade edilmiş kayıt bekleniyordu: %+v", r)
	}
	if !strings.Contains(prmstr(t, f.body[0]), "<OrderId>O1</OrderId>") {
		t.Fatalf("sorguda sipariş no olmalı: %s", f.body[0])
	}
	nf := vak().Search(context.Background(), env(&fake{resp: []string{"<SearchResponse><ResponseInfo><ResponseCode>2002</ResponseCode><ResponseMessage>Kayit bulunamadi</ResponseMessage></ResponseInfo></SearchResponse>"}}), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "O1"}})
	if nf.Found || nf.ErrorKind != "" {
		t.Fatalf("bulunamadı bekleniyordu: %+v", nf)
	}
}

func TestCustomBankRequiresURLs(t *testing.T) {
	c := &Adapter{bank: banks[1]}
	res := c.Sale(context.Background(), env(&fake{}), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if res.ErrorKind != vpos.ErrConfig {
		t.Fatalf("URL yokken yapılandırma hatası bekleniyordu: %+v", res)
	}
}
