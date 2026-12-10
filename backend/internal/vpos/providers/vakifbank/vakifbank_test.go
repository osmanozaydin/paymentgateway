package vakifbank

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
	resp    []string
	urls    []string
	body    []string
	headers []http.Header
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.urls, f.body, f.headers = append(f.urls, r.URL.String()), append(f.body, string(b)), append(f.headers, r.Header.Clone())
	out := "<VposResponse><ResultCode>9999</ResultCode></VposResponse>"
	if len(f.resp) > 0 {
		out, f.resp = f.resp[0], f.resp[1:]
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/xml"}}, Body: io.NopCloser(strings.NewReader(out))}, nil
}

// Rehber §2.2 test üye işyeri.
func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "vakifbank", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{"merchantId": "000100000013506", "terminalId": "VP000579", "password": "123456"}}
}

var card = vpos.Card{Number: "5521010140829928", ExpMonth: "12", ExpYear: "2029", CVV: "691", Holder: "Test Kart"}

// Beklenen değer .NET ISO-8859-9 + SHA256 (Rehber §15.3 C# örneği) ile bağımsız hesaplandı.
func TestCallbackHash(t *testing.T) {
	got := CallbackHash("vakif1954", "000100000013506", "949", "109", "5", "ABIBBxYAAAwfAAABCQAAAAAAAAA=", "1", "Y", "123456")
	if got != "rMeZ/cL33pR0I6cYhgp2r4YyNeaqZz5+25QIgTuyGfw=" {
		t.Fatalf("hash: %s", got)
	}
}

func TestNonSecureSaleUsesStandardAPI(t *testing.T) {
	ok := `<?xml version="1.0" encoding="UTF-8"?><VposResponse><TransactionType>Sale</TransactionType><AuthCode>588627</AuthCode><ResultDetail>İŞLEM BAŞARILI</ResultDetail>
		<TransactionId>PGV1</TransactionId><Rrn>620238935609</Rrn><CurrencyAmount>1.37</CurrencyAmount><ResultCode>0000</ResultCode></VposResponse>`
	f := &fake{resp: []string{ok}}
	res := (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "PGV1", Amount: 137, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "85.1.1.1"}})
	if !res.Approved() || res.AuthCode != "588627" || res.Refs["transactionId"] != "PGV1" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	if f.urls[0] != "https://inbound.apigatewaytest.vakifbank.com.tr:8443/virtualPos/Vposreq" || f.headers[0].Get("Content-Type") != "application/xml" {
		t.Fatalf("yeni uç ve application/xml kullanılmalı: %s %s", f.urls[0], f.headers[0].Get("Content-Type"))
	}
	if strings.HasPrefix(f.body[0], "prmstr=") {
		t.Fatal("eski prmstr biçimi kullanılmamalı")
	}
	for _, w := range []string{"<VposRequest><MerchantId>000100000013506</MerchantId><TerminalNo>VP000579</TerminalNo><Password>123456</Password>", "<TransactionType>Sale</TransactionType>",
		"<TransactionId>PGV1</TransactionId>", "<CurrencyAmount>1.37</CurrencyAmount>", "<Expiry>202912</Expiry>", "<ClientIp>85.1.1.1</ClientIp>", "<NumberOfInstallments>3</NumberOfInstallments>"} {
		if !strings.Contains(f.body[0], w) {
			t.Fatalf("istekte %q yok:\n%s", w, f.body[0])
		}
	}
	for code, kind := range map[string]vpos.ErrorKind{"0051": vpos.ErrDeclined, "6011": vpos.ErrConfig, "2005": vpos.ErrConfig} {
		r := (&Adapter{}).Sale(context.Background(), env(&fake{resp: []string{"<VposResponse><ResultCode>" + code + "</ResultCode></VposResponse>"}}),
			&vpos.PaymentRequest{OrderID: "X", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
		if r.ErrorKind != kind {
			t.Errorf("%s → %s bekleniyordu: %+v", code, kind, r)
		}
	}
}

func TestThreeDSFlowWithoutResendingCard(t *testing.T) {
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGV3", Amount: 109, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "9.9.9.9"}},
		CallbackURL: "https://api.test/cb/p/t"}
	veres := `<IPaySecure><Message ID="x"><VERes><Status>Y</Status><PaReq>PQ==</PaReq><ACSUrl>https://inbound.apigatewaytest.vakifbank.com.tr:8443/threeDGateway/startThreeDFlow</ACSUrl>
		<MD>MDX</MD></VERes></Message><VerifyEnrollmentRequestId>PGV3V</VerifyEnrollmentRequestId><MessageErrorCode>200</MessageErrorCode></IPaySecure>`
	f := &fake{resp: []string{veres}}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || b.NeedsCard || b.Init.Fields["PaReq"] != "PQ==" || b.Init.Fields["MD"] != "MDX" || !strings.HasSuffix(b.Init.Action, "/startThreeDFlow") {
		t.Fatalf("3D başlangıcı hatalı (kart mühürlenmemeli): %+v %+v", b, fail)
	}
	q, _ := url.ParseQuery(f.body[0])
	if f.urls[0] != "https://inbound.apigatewaytest.vakifbank.com.tr:8443/threeDGateway/Enrollment" || q.Get("PurchaseAmount") != "1.09" || q.Get("ExpiryDate") != "2912" ||
		q.Get("VerifyEnrollmentRequestId") != "PGV3V" || q.Get("SuccessUrl") != req.CallbackURL || q.Get("Language") != "tr-TR" {
		t.Fatalf("enrollment isteği hatalı: %s %v", f.urls[0], q)
	}
	cb := map[string]string{"Status": "Y", "MdStatus": "1", "Eci": "05", "Cavv": "ABIBBxYAAAwfAAABCQAAAAAAAAA=", "VerifyEnrollmentRequestId": "PGV3V",
		"MerchantId": "000100000013506", "PurchAmount": "1.09", "PurchCurrency": "949"}
	cb["Hash"] = CallbackHash("PGV3V", "000100000013506", "949", "109", "05", cb["Cavv"], "1", "Y", "123456")
	pf := &fake{resp: []string{"<VposResponse><ResultCode>0000</ResultCode><TransactionId>PGV3</TransactionId><AuthCode>519558</AuthCode><CurrencyAmount>1.09</CurrencyAmount></VposResponse>"}}
	r := a.Complete3DS(context.Background(), env(pf), &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGV3", Amount: 109, Currency: vpos.TRY, Installment: 1, Kind: "sale"}}, cb, b.State)
	if !r.Approved() || r.AuthCode != "519558" || r.Refs["transactionId"] != "PGV3" {
		t.Fatalf("3DS metodlu provizyon onayı bekleniyordu: %+v", r)
	}
	for _, w := range []string{"<MpiTransactionId>PGV3V</MpiTransactionId>", "<ECI>05</ECI>", "<CAVV>ABIBBxYAAAwfAAABCQAAAAAAAAA=</CAVV>", "<TransactionId>PGV3</TransactionId>"} {
		if !strings.Contains(pf.body[0], w) {
			t.Fatalf("provizyon isteğinde %q yok:\n%s", w, pf.body[0])
		}
	}
	if strings.Contains(pf.body[0], "<Pan>") || strings.Contains(pf.body[0], "<Cvv>") {
		t.Fatalf("3DS metodlu provizyonda kart bilgisi gönderilmemeli:\n%s", pf.body[0])
	}
	// Rehber §5.3 kontrolleri: herhangi biri tutmazsa banka çağrılmaz.
	bad := map[string]map[string]string{
		"status":   {"Status": "N"},
		"mdstatus": {"MdStatus": "4"},
		"eci":      {"Eci": "06"},
		"cavv":     {"Cavv": ""},
		"vid":      {"VerifyEnrollmentRequestId": "BASKA"},
		"amount":   {"PurchAmount": "5.00"},
		"hash":     {"Hash": "sahte"},
	}
	for name, patch := range bad {
		c := map[string]string{}
		for k, v := range cb {
			c[k] = v
		}
		for k, v := range patch {
			c[k] = v
		}
		nf := &fake{}
		if out := a.Complete3DS(context.Background(), env(nf), &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGV3", Amount: 109, Currency: vpos.TRY, Installment: 1}}, c, b.State); out.Approved() || len(nf.body) != 0 {
			t.Errorf("%s: reddedilmeli ve provizyon istenmemeli: %+v", name, out)
		}
	}
}

func TestFollowUpsMatchGuide(t *testing.T) {
	ok := "<VposResponse><ResultCode>0000</ResultCode><TransactionId>NEW</TransactionId></VposResponse>"
	f := &fake{resp: []string{ok, ok, ok}}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PGV1", Refs: map[string]string{"transactionId": "TX1"}, Currency: vpos.TRY, CustomerIP: "1.1.1.1"}
	if r := a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: fu, Amount: 200}); !r.Approved() || r.Refs["transactionId"] != "TX1" {
		t.Fatalf("kapama: %+v", r)
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() || r.Refs["transactionId"] != "" {
		t.Fatalf("iptal: %+v", r)
	}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 100}); !r.Approved() {
		t.Fatalf("iade: %+v", r)
	}
	want := []struct{ typ, amt string }{{"Capture", "2.00"}, {"Cancel", ""}, {"Refund", "1.00"}}
	for i, w := range want {
		x := f.body[i]
		if !strings.Contains(x, "<TransactionType>"+w.typ+"</TransactionType>") || !strings.Contains(x, "<ReferenceTransactionId>TX1</ReferenceTransactionId>") ||
			!strings.Contains(x, "<TerminalNo>VP000579</TerminalNo>") || strings.Contains(x, "CurrencyCode") {
			t.Fatalf("%s isteği rehberle uyuşmuyor:\n%s", w.typ, x)
		}
		if (w.amt != "") != strings.Contains(x, "<CurrencyAmount>"+w.amt+"</CurrencyAmount>") {
			t.Fatalf("%s tutarı hatalı:\n%s", w.typ, x)
		}
	}
}

func TestSearchNewResponseShape(t *testing.T) {
	resp := `<SearchResponse><ResponseInfo><Status>Success</Status><ResponseCode>0000</ResponseCode><ResponseMessage>İŞLEM BAŞARILI</ResponseMessage></ResponseInfo>
		<PagedResponseInfo><TotalItemCount>1</TotalItemCount></PagedResponseInfo><TransactionSearchResultInfo><HostResultCode>000</HostResultCode><Rrn>620241935838</Rrn>
		<IsRefunded>false</IsRefunded><IsCaptured>false</IsCaptured><AuthCode>363299</AuthCode><Amount>940.00</Amount><IsReversed>false</IsReversed>
		<OrderId>PGV1</OrderId><IsCanceled>false</IsCanceled></TransactionSearchResultInfo></SearchResponse>`
	f := &fake{resp: []string{resp}}
	sr := (&Adapter{}).Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PGV1", Refs: map[string]string{}}})
	if !sr.Found || sr.State != vpos.SearchApproved || sr.Amount != 94000 || sr.AuthCode != "363299" {
		t.Fatalf("sorgu sonucu hatalı: %+v", sr)
	}
	if f.urls[0] != "https://inbound.apigatewaytest.vakifbank.com.tr:8443/virtualPos/Search" || !strings.Contains(f.body[0], "<TransactionId>PGV1</TransactionId>") ||
		!strings.Contains(f.body[0], "<HostMerchantId>000100000013506</HostMerchantId>") {
		t.Fatalf("sorgu isteği hatalı: %s\n%s", f.urls[0], f.body[0])
	}
	f = &fake{resp: []string{strings.Replace(resp, "<IsCanceled>false</IsCanceled>", "<IsCanceled>true</IsCanceled>", 1)}}
	if sr := (&Adapter{}).Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PGV1"}}); sr.State != vpos.SearchCancelled {
		t.Fatalf("iptal durumu bekleniyordu: %+v", sr)
	}
	nf := (&Adapter{}).Search(context.Background(), env(&fake{resp: []string{"<SearchResponse><ResponseInfo><ResponseCode>9093</ResponseCode><ResponseMessage>Aranan İşyeri Kaydı Bulunamadı</ResponseMessage></ResponseInfo></SearchResponse>"}}),
		&vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PGV1"}})
	if nf.ErrorKind != vpos.ErrConfig {
		t.Fatalf("işyeri bulunamadı (9093) yapılandırma hatası olmalı: %+v", nf)
	}
}

func TestPointsInquiry(t *testing.T) {
	f := &fake{resp: []string{"<VposResponse><TransactionType>PointSearch</TransactionType><ResultCode>0000</ResultCode><TotalPoint>49931.05</TotalPoint></VposResponse>"}}
	r := (&Adapter{}).PointsInquiry(context.Background(), env(f), &vpos.PointsInquiryRequest{Card: card})
	if !r.OK || r.TotalAmount != 4993105 || !strings.Contains(f.body[0], "<TransactionType>PointSearch</TransactionType>") {
		t.Fatalf("puan sorgusu hatalı: %+v", r)
	}
}

// Rehber §9.2: puan harcaması ayrı bir PointSale işlemidir; tutarın tamamı puanla ödenir.
func TestPointSale(t *testing.T) {
	ok := `<?xml version="1.0" encoding="UTF-8"?><VposResponse><TransactionType>PointSale</TransactionType><AuthCode>418402</AuthCode><ResultDetail>İŞLEM BAŞARILI</ResultDetail>
		<TLAmount>1.10</TLAmount><TransactionId>PGP1</TransactionId><Rrn>620240935822</Rrn><PointAmount>1.10</PointAmount><TotalPoint>49964.85</TotalPoint><ResultCode>0000</ResultCode></VposResponse>`
	f := &fake{resp: []string{ok}}
	req := &vpos.PaymentRequest{OrderID: "PGP1", Amount: 110, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "85.1.1.1"}, Points: &vpos.PointsUse{Amount: 110}}
	res := (&Adapter{}).Sale(context.Background(), env(f), req)
	if !res.Approved() || res.PointsUsed != 110 || res.ProviderTxID != "PGP1" {
		t.Fatalf("sonuç: %+v", res)
	}
	b := f.body[0]
	for _, want := range []string{"<TransactionType>PointSale</TransactionType>", "<PointAmount>1.10</PointAmount>", "<PointCode>949</PointCode>", "<Pan>5521010140829928</Pan>", "<Expiry>202912</Expiry>"} {
		if !strings.Contains(b, want) {
			t.Fatalf("istekte %s yok: %s", want, b)
		}
	}
	if strings.Contains(b, "Cvv") || strings.Contains(b, "CurrencyAmount") {
		t.Fatalf("puan isteğinde kart tutarı/CVV olmamalı: %s", b)
	}

	// Kısmi puan, taksit ve 3D reddedilir; bankaya istek gitmez.
	f2 := &fake{}
	part := *req
	part.Points = &vpos.PointsUse{Amount: 50}
	if r := (&Adapter{}).Sale(context.Background(), env(f2), &part); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("kısmi puan reddedilmeli: %+v", r)
	}
	inst := *req
	inst.Installment = 3
	if r := (&Adapter{}).Sale(context.Background(), env(f2), &inst); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("taksitli puan reddedilmeli: %+v", r)
	}
	if _, r := (&Adapter{}).Begin3DS(context.Background(), env(f2), &vpos.ThreeDSRequest{PaymentRequest: *req}); r == nil || r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("3D puan reddedilmeli: %+v", r)
	}
	if len(f2.body) != 0 {
		t.Fatalf("bankaya istek gitmemeli: %v", f2.body)
	}
}
