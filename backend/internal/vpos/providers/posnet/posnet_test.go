package posnet

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

// fake, sırayla yanıt döndürür ve gönderilen XML gövdelerini saklar.
type fake struct {
	resp []string
	sent []string
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	q, _ := url.ParseQuery(string(b))
	f.sent = append(f.sent, q.Get("xmldata"))
	body := "<posnetResponse><approved>0</approved><respCode>0999</respCode></posnetResponse>"
	if len(f.resp) > 0 {
		body, f.resp = f.resp[0], f.resp[1:]
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/xml"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "yapikredi", Environment: vpos.EnvTest, HTTP: d,
		Creds: vpos.Credentials{"merchantId": "6700000001", "terminalId": "67000001", "posnetId": "9999", "encKey": "10,10,10,10,10,10,10,10"}}
}

var card = vpos.Card{Number: "4506349043524136", ExpMonth: "12", ExpYear: "2030", CVV: "123", Holder: "Test"}

func sha(s string) string { h := sha256.Sum256([]byte(s)); return base64.StdEncoding.EncodeToString(h[:]) }

func TestOrderIDPadding(t *testing.T) {
	if got := orderID("pay_abc", ""); got != "0000000000000pay_abc" || len(got) != 20 {
		t.Fatalf("20 karaktere sıfırla doldurulmalı: %q", got)
	}
	if got := orderID("pay_abc", "TDSC"); len(got) != 24 || !strings.HasPrefix(got, "TDSC") {
		t.Fatalf("TDSC önekli 24 karakter beklenirdi: %q", got)
	}
	if got := orderID("012345678901234567890123", ""); got != "45678901234567890123" {
		t.Fatalf("uzun sipariş numarası sondan kırpılmalı: %q", got)
	}
}

func TestSaleRequestAndResult(t *testing.T) {
	f := &fake{resp: []string{"<posnetResponse><approved>1</approved><hostlogkey>HK1</hostlogkey><authCode>A1</authCode></posnetResponse>"}}
	res := (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O1", Amount: 12050, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card})
	if !res.Approved() || res.AuthCode != "A1" || res.Refs["hostLogKey"] != "HK1" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	x := f.sent[0]
	for _, want := range []string{"<mid>6700000001</mid>", "<tid>67000001</tid>", "<amount>12050</amount>", "<currencyCode>TL</currencyCode>", "<installment>03</installment>", "<expDate>3012</expDate>", "<orderID>000000000000000000O1</orderID>", "<sale>"} {
		if !strings.Contains(x, want) {
			t.Fatalf("istekte %q yok: %s", want, x)
		}
	}
}

func TestSaleDeclinedAndConfigError(t *testing.T) {
	dec := (&Adapter{}).Sale(context.Background(), env(&fake{resp: []string{"<posnetResponse><approved>0</approved><respCode>0127</respCode><respText>YETERSIZ BAKIYE</respText></posnetResponse>"}}),
		&vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if dec.Status != vpos.StatusDeclined || dec.Code != "0127" {
		t.Fatalf("red bekleniyordu: %+v", dec)
	}
	cfg := (&Adapter{}).Sale(context.Background(), env(&fake{resp: []string{"<posnetResponse><approved>0</approved><respCode>0148</respCode><respText>GECERSIZ TERMINAL</respText></posnetResponse>"}}),
		&vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if cfg.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", cfg)
	}
}

func TestPreauthUsesAuthElement(t *testing.T) {
	f := &fake{resp: []string{"<posnetResponse><approved>1</approved><hostlogkey>H</hostlogkey></posnetResponse>"}}
	(&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "preauth", Card: card})
	if !strings.Contains(f.sent[0], "<auth>") || strings.Contains(f.sent[0], "<sale>") {
		t.Fatalf("ön provizyon <auth> olmalı: %s", f.sent[0])
	}
}

func TestMACFormula(t *testing.T) {
	ac := &acct{mid: "6700000001", tid: "67000001", encKey: "K"}
	sd := sha("K;67000001")
	want := sha("000000000000000000O1;5000;TL;6700000001;" + sd)
	if got := ac.mac("000000000000000000O1", 5000, "TL"); got != want {
		t.Fatalf("MAC formülü hatalı: %s != %s", got, want)
	}
}

func TestThreeDSFlow(t *testing.T) {
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "O1", Amount: 5000, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api/cb"}
	f := &fake{resp: []string{"<posnetResponse><approved>1</approved><oosRequestDataResponse><data1>D1</data1><data2>D2</data2><sign>S</sign></oosRequestDataResponse></posnetResponse>"}}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil {
		t.Fatal(fail)
	}
	fl := b.Init.Fields
	if b.Init.Kind != vpos.ThreeDSForm || b.Init.Action != "https://setmpos.ykb.com/3DSWebService/YKBPaymentService" || fl["posnetData"] != "D1" || fl["posnetData2"] != "D2" || fl["digest"] != "S" || fl["merchantReturnURL"] != "https://api/cb" {
		t.Fatalf("3D formu hatalı: %+v", b.Init)
	}
	if strings.Contains(f.sent[0], "<tranType>Sale</tranType>") == false || !strings.Contains(f.sent[0], "<XID>000000000000000000O1</XID>") {
		t.Fatalf("oosRequestData hatalı: %s", f.sent[0])
	}

	oid := orderID("O1", "")
	sd := sha("10,10,10,10,10,10,10,10;67000001")
	goodMAC := sha("1;" + oid + ";5000;TL;6700000001;" + sd)
	resolve := "<posnetResponse><approved>1</approved><oosResolveMerchantDataResponse><xid>" + oid + "</xid><amount>5000</amount><currency>TL</currency><mdStatus>1</mdStatus><mac>" + goodMAC + "</mac></oosResolveMerchantDataResponse></posnetResponse>"
	tran := "<posnetResponse><approved>1</approved><hostlogkey>HK9</hostlogkey><authCode>AU</authCode></posnetResponse>"
	cb := map[string]string{"BankPacket": "BP", "MerchantPacket": "MP", "Sign": "SG"}

	f2 := &fake{resp: []string{resolve, tran}}
	r := a.Complete3DS(context.Background(), env(f2), req, cb, nil)
	if !r.Approved() || r.Refs["hostLogKey"] != "HK9" || len(f2.sent) != 2 || !strings.Contains(f2.sent[1], "<oosTranData>") {
		t.Fatalf("3D onayı bekleniyordu: %+v sent=%d", r, len(f2.sent))
	}
	if !strings.Contains(f2.sent[0], "<mac>"+sha(oid+";5000;TL;6700000001;"+sd)+"</mac>") {
		t.Fatalf("resolve MAC hatalı: %s", f2.sent[0])
	}

	// yanlış MAC → tahsilat yapılmamalı
	bad := strings.Replace(resolve, goodMAC, "bogus", 1)
	f3 := &fake{resp: []string{bad, tran}}
	if r := a.Complete3DS(context.Background(), env(f3), req, cb, nil); r.ErrorKind != vpos.Err3DSFailed || len(f3.sent) != 1 {
		t.Fatalf("MAC reddi ve tahsilat yapılmaması bekleniyordu: %+v sent=%d", r, len(f3.sent))
	}
	// mdStatus=0 → başarısız
	md0 := strings.Replace(resolve, "<mdStatus>1</mdStatus>", "<mdStatus>0</mdStatus>", 1)
	f4 := &fake{resp: []string{md0, tran}}
	if r := a.Complete3DS(context.Background(), env(f4), req, cb, nil); r.ErrorKind != vpos.Err3DSFailed || len(f4.sent) != 1 {
		t.Fatalf("mdStatus=0 reddi bekleniyordu: %+v", r)
	}
}

func TestFollowUps(t *testing.T) {
	ok := "<posnetResponse><approved>1</approved><hostlogkey>H2</hostlogkey></posnetResponse>"
	f := &fake{resp: []string{ok, ok, ok}}
	a := &Adapter{}
	refs := map[string]string{"hostLogKey": "HK", "authCode": "AC"}
	if r := a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: vpos.FollowUp{Currency: vpos.TRY, Installment: 1, Refs: refs}, Amount: 100}); !r.Approved() {
		t.Fatalf("capt: %+v", r)
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: vpos.FollowUp{Refs: refs}}); !r.Approved() {
		t.Fatalf("reverse: %+v", r)
	}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: vpos.FollowUp{Currency: vpos.TRY, Refs: refs}, Amount: 50}); !r.Approved() {
		t.Fatalf("return: %+v", r)
	}
	for i, tag := range []string{"<capt>", "<reverse>", "<return>"} {
		if !strings.Contains(f.sent[i], tag) || !strings.Contains(f.sent[i], "<hostLogKey>HK</hostLogKey>") {
			t.Fatalf("%s içermeli: %s", tag, f.sent[i])
		}
	}
}

func TestSearchTriesPlainThenTDS(t *testing.T) {
	notFound := "<posnetResponse><approved>0</approved><respCode>0225</respCode><respText>KAYIT BULUNAMADI</respText></posnetResponse>"
	found := "<posnetResponse><approved>1</approved><transactions><transaction><state>Sale</state><amount>5000</amount><authCode>A</authCode><hostlogkey>H</hostlogkey></transaction></transactions></posnetResponse>"
	f := &fake{resp: []string{notFound, found}}
	r := (&Adapter{}).Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "O1"}})
	if !r.Found || r.State != vpos.SearchApproved || r.Amount != 5000 || len(f.sent) != 2 || !strings.Contains(f.sent[1], "TDSC") {
		t.Fatalf("TDSC ile ikinci sorgu bekleniyordu: %+v sent=%v", r, f.sent)
	}
}
