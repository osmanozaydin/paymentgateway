package boa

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
	urls, bodies []string
	headers      []http.Header
	resp         map[string]string // URL son parçası (action) -> yanıt
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.urls, f.bodies, f.headers = append(f.urls, r.URL.String()), append(f.bodies, string(b)), append(f.headers, r.Header.Clone())
	key := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if sa := r.Header.Get("SOAPAction"); sa != "" {
		key = sa[strings.LastIndex(sa, "/")+1:]
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/xml"}}, Body: io.NopCloser(strings.NewReader(f.resp[key]))}, nil
}

var card = vpos.Card{Number: "4033602562020327", ExpMonth: "01", ExpYear: "2030", CVV: "861", Holder: "Şükrü Çağlar"}

// Referans kütüphanenin (mewebstudio/pos) birim testlerindeki bilinen imza değerleri.
func TestHashGoldenVectors(t *testing.T) {
	if got := HashedPassword("123"); got != "QL0AFWMIX8NRZTKeof9cXsvbvu8=" {
		t.Fatalf("şifre özeti: %s", got)
	}
	if got := HashData("80", "ORDER-123", "7256", "", "", "apiuser", "Api123"); got != "Bf+hZf2c1gf1pTXnEaSGxDpGRr0=" {
		t.Fatalf("HashData (URL'siz): %s", got)
	}
	if got := HashData("80", "ORDER-123", "7256", "http://localhost:44785/Home/Success", "http://localhost:44785/Home/Fail", "apiuser", "Api123"); got != "P3a0zjAklu2g8XDJfTx2qvwHH8g=" {
		t.Fatalf("HashData (URL'li): %s", got)
	}
}

func kEnv(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "kuveytturk", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{"merchantId": "80", "customerId": "400235", "userName": "apiuser", "password": "Api123"}}
}

func TestKuveyt3DFlow(t *testing.T) {
	acs := `<html><body><form action="https://acs.bank/pareq" method="post"><input name="PaReq" value="x"/></form></body></html>`
	provision := `<?xml version="1.0" encoding="utf-8"?><VPosTransactionResponseContract><ResponseCode>00</ResponseCode><ResponseMessage>Otorizasyon verildi</ResponseMessage>
		<ProvisionNumber>896626</ProvisionNumber><MerchantOrderId>PGORDER1</MerchantOrderId><OrderId>114293626</OrderId><RRN>318923298433</RRN><Stan>298433</Stan>
		<VPosMessage><Amount>10050</Amount><CardNumber>4033********0327</CardNumber><BatchID>1</BatchID></VPosMessage></VPosTransactionResponseContract>`
	f := &fake{resp: map[string]string{"ThreeDModelPayGate": acs, "ThreeDModelProvisionGate": provision}}
	a := &Kuveyt{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGORDER1", Amount: 10050, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card,
		Customer: vpos.Customer{IP: "1.2.3.4", Email: "a@b.co", Phone: "+90 532 111 22 33"}}, CallbackURL: "https://api.test/cb/1/t"}
	begin, fail := a.Begin3DS(context.Background(), kEnv(f), req)
	if fail != nil || begin.Init.Kind != vpos.ThreeDSHTML || begin.Init.HTML != acs {
		t.Fatalf("ACS formu bekleniyordu: %+v %+v", begin, fail)
	}
	body := f.bodies[0]
	wantHash := HashData("80", "PGORDER1", "10050", "https://api.test/cb/1/t", "https://api.test/cb/1/t", "apiuser", "Api123")
	for _, want := range []string{`<?xml version="1.0" encoding="ISO-8859-1"?><KuveytTurkVPosMessage>`, "<MerchantId>80</MerchantId>", "<CustomerId>400235</CustomerId>",
		"<APIVersion>TDV2.0.0</APIVersion>", "<TransactionSecurity>3</TransactionSecurity>", "<InstallmentCount>0</InstallmentCount>", "<Amount>10050</Amount>",
		"<CurrencyCode>0949</CurrencyCode>", "<CardType>Visa</CardType>", "<CardExpireDateYear>30</CardExpireDateYear>", "<CardHolderName>Sukru Caglar</CardHolderName>",
		"<Subscriber>5321112233</Subscriber>", "<HashData>" + wantHash + "</HashData>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("3D isteğinde %q yok:\n%s", want, body)
		}
	}
	if !strings.HasSuffix(f.urls[0], "/boa.virtualpos.services/Home/ThreeDModelPayGate") {
		t.Fatalf("test ortamı adresi hatalı: %s", f.urls[0])
	}
	authXML := `<VPosTransactionResponseContract><ResponseCode>00</ResponseCode><ResponseMessage>Kart doğrulandı.</ResponseMessage><MD>md-abc</MD>
		<MerchantOrderId>PGORDER1</MerchantOrderId><VPosMessage><Amount>10050</Amount><InstallmentCount>0</InstallmentCount><CurrencyCode>0949</CurrencyCode>
		<MerchantOrderId>PGORDER1</MerchantOrderId><TransactionSecurity>3</TransactionSecurity></VPosMessage></VPosTransactionResponseContract>`
	cb := map[string]string{"AuthenticationResponse": url.QueryEscape(authXML)}
	res := a.Complete3DS(context.Background(), kEnv(f), req, cb, nil)
	if !res.Approved() || res.AuthCode != "896626" || res.RRN != "318923298433" || res.Refs["orderId"] != "114293626" || res.Refs["stan"] != "298433" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	prov := f.bodies[1]
	for _, want := range []string{"<Key>MD</Key><Data>md-abc</Data>", "<HashData>" + HashData("80", "PGORDER1", "10050", "", "", "apiuser", "Api123") + "</HashData>",
		"<CustomerIPAddress>1.2.3.4</CustomerIPAddress>", "<TransactionType>Sale</TransactionType>"} {
		if !strings.Contains(prov, want) {
			t.Fatalf("provizyon isteğinde %q yok:\n%s", want, prov)
		}
	}
	// Tutarı değiştirilmiş dönüş reddedilir (provizyon istenmez)
	n := len(f.bodies)
	cb["AuthenticationResponse"] = url.QueryEscape(strings.ReplaceAll(authXML, "<Amount>10050</Amount>", "<Amount>100</Amount>"))
	if r := a.Complete3DS(context.Background(), kEnv(f), req, cb, nil); r.ErrorKind != vpos.Err3DSFailed || len(f.bodies) != n {
		t.Fatalf("tutar uyuşmazlığı reddedilmeli: %+v", r)
	}
	// 3D başarısız
	cb["AuthenticationResponse"] = url.QueryEscape(`<VPosTransactionResponseContract><ResponseCode>MetaDataNotFound</ResponseCode><ResponseMessage>Kart doğrulanamadı</ResponseMessage></VPosTransactionResponseContract>`)
	if r := a.Complete3DS(context.Background(), kEnv(f), req, cb, nil); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("3D hatası bekleniyordu: %+v", r)
	}
}

func TestKuveytSoapCancelRefundSearch(t *testing.T) {
	env := func(action, value string) string {
		return `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><` + action + `Response xmlns="http://boa.net/BOA.Integration.VirtualPos/Service"><` +
			action + `Result><Results/><Success>true</Success><Value>` + value + `</Value></` + action + `Result></` + action + `Response></s:Body></s:Envelope>`
	}
	f := &fake{resp: map[string]string{
		"SaleReversal":    env("SaleReversal", "<ResponseCode>00</ResponseCode><RRN>1</RRN>"),
		"PartialDrawback": env("PartialDrawback", "<ResponseCode>00</ResponseCode>"),
		"GetMerchantOrderDetail": env("GetMerchantOrderDetail", `<OrderContract><ResponseCode>00</ResponseCode><LastOrderStatus>5</LastOrderStatus><FirstAmount>100.5</FirstAmount>
			<ProvNumber>896626</ProvNumber><RRN>3189</RRN></OrderContract>`),
	}}
	a := &Kuveyt{}
	fu := vpos.FollowUp{OrderID: "PGORDER1", Currency: vpos.TRY, OriginalAmount: 10050, Refs: map[string]string{"orderId": "114293626", "rrn": "3189", "stan": "298433", "provision": "896626"}}
	if r := a.Cancel(context.Background(), kEnv(f), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() {
		t.Fatalf("iptal onaylanmalı: %+v", r)
	}
	if f.headers[0].Get("SOAPAction") != "http://boa.net/BOA.Integration.VirtualPos/Service/IVirtualPosService/SaleReversal" {
		t.Fatalf("SOAPAction hatalı: %s", f.headers[0].Get("SOAPAction"))
	}
	for _, want := range []string{`<ser:SaleReversal><ser:request>`, "<ser:OrderId>114293626</ser:OrderId>", "<ser:ProvisionNumber>896626</ser:ProvisionNumber>",
		"<ser:CancelAmount>10050</ser:CancelAmount>", "<ser:HashData>" + HashData("80", "PGORDER1", "10050", "", "", "apiuser", "Api123") + "</ser:HashData>"} {
		if !strings.Contains(f.bodies[0], want) {
			t.Fatalf("iptal isteğinde %q yok:\n%s", want, f.bodies[0])
		}
	}
	if r := a.Refund(context.Background(), kEnv(f), &vpos.RefundRequest{FollowUp: fu, Amount: 2500}); !r.Approved() || !strings.Contains(f.bodies[1], "<ser:PartialDrawback>") {
		t.Fatalf("kısmi iade PartialDrawback ile yapılmalı: %+v", r)
	}
	sr := a.Search(context.Background(), kEnv(f), &vpos.SearchRequest{FollowUp: fu})
	if !sr.Found || sr.State != vpos.SearchPartiallyRefunded || sr.Amount != 10050 || sr.AuthCode != "896626" {
		t.Fatalf("sorgu sonucu hatalı: %+v", sr)
	}
}

func vEnv(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "vakifkatilim", Environment: vpos.EnvLive, HTTP: d, Creds: vpos.Credentials{"merchantId": "1", "customerId": "11111", "userName": "APIUSER", "password": "kutu"}}
}

func TestVakifKatilim3DFlowAndPreauth(t *testing.T) {
	provision := "<?xml version=\"1.0\" encoding=\"utf-16\"?><VPosTransactionResponseContract><ResponseCode>00</ResponseCode><ResponseMessage>&#x0;</ResponseMessage>" +
		"<OrderId>15188</OrderId><RRN>3189</RRN><Stan>1</Stan><ProvisionNumber>A1</ProvisionNumber><TransactionTime>2024-01-01T10:00:00</TransactionTime>" +
		"<VPosMessage><Amount>5000</Amount><BatchId>1</BatchId></VPosMessage></VPosTransactionResponseContract>"
	f := &fake{resp: map[string]string{"ThreeDModelPayGate": "<html><form action='https://acs'></form></html>", "ThreeDModelProvisionGate": provision,
		"PreAuthorizaten": provision, "PreAuthorizationReversal": "<VPosTransactionResponseContract><ResponseCode>00</ResponseCode></VPosTransactionResponseContract>"}}
	a := &VakifKatilim{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGV1", Amount: 5000, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card}, CallbackURL: "https://api.test/cb"}
	begin, fail := a.Begin3DS(context.Background(), vEnv(f), req)
	if fail != nil || begin.State["cb"] != "https://api.test/cb" {
		t.Fatalf("3D başlatma: %+v %+v", begin, fail)
	}
	for _, want := range []string{"<VPosMessageContract>", "<SubMerchantId>0</SubMerchantId>", "<HashPassword>" + HashedPassword("kutu") + "</HashPassword>",
		"<FECCurrencyCode>0949</FECCurrencyCode>", "<InstallmentCount>3</InstallmentCount>", "<HashData>" + HashData("1", "PGV1", "5000", "https://api.test/cb", "https://api.test/cb", "APIUSER", "kutu") + "</HashData>"} {
		if !strings.Contains(f.bodies[0], want) {
			t.Fatalf("3D isteğinde %q yok:\n%s", want, f.bodies[0])
		}
	}
	res := a.Complete3DS(context.Background(), vEnv(f), req, map[string]string{"ResponseCode": "00", "MerchantOrderId": "PGV1", "MD": "mdv"}, begin.State)
	if !res.Approved() || res.Refs["orderId"] != "15188" || res.Refs["kind"] != "sale" {
		t.Fatalf("utf-16/NUL düzeltmesiyle onay bekleniyordu: %+v", res)
	}
	if !strings.Contains(f.bodies[1], "<VPosAdditionalData><Key>MD</Key><Data>mdv</Data></VPosAdditionalData>") || !strings.Contains(f.bodies[1], "<OkUrl>https://api.test/cb</OkUrl>") {
		t.Fatalf("provizyon isteği hatalı:\n%s", f.bodies[1])
	}
	if r := a.Complete3DS(context.Background(), vEnv(f), req, map[string]string{"ResponseCode": "00", "MerchantOrderId": "BASKA", "MD": "x"}, begin.State); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("farklı sipariş reddedilmeli: %+v", r)
	}
	// 3D'siz ön provizyon ve iptali
	pre := a.Sale(context.Background(), vEnv(f), &vpos.PaymentRequest{OrderID: "PGV2", Amount: 5000, Currency: vpos.TRY, Installment: 1, Kind: "preauth", Card: card})
	if !pre.Approved() || pre.Refs["kind"] != "preauth" || !strings.HasSuffix(f.urls[len(f.urls)-1], "/PreAuthorizaten") {
		t.Fatalf("ön provizyon: %+v", pre)
	}
	c := a.Cancel(context.Background(), vEnv(f), &vpos.CancelRequest{FollowUp: vpos.FollowUp{OrderID: "PGV2", OriginalAmount: 5000, Refs: pre.Refs}})
	if !c.Approved() || !strings.HasSuffix(f.urls[len(f.urls)-1], "/PreAuthorizationReversal") {
		t.Fatalf("ön provizyon iptali: %+v", c)
	}
	if r := a.PostAuth(context.Background(), vEnv(f), &vpos.PostAuthRequest{FollowUp: vpos.FollowUp{OriginalAmount: 5000, Refs: pre.Refs}, Amount: 100}); r.ErrorKind != vpos.ErrUnsupported {
		t.Fatalf("kısmi kapama desteklenmemeli: %+v", r)
	}
}
