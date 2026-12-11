package adyen

import (
	"context"
	"encoding/json"
	"testing"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

func env(f *testkit.Fake, e vpos.Environment) *vpos.Env {
	return &vpos.Env{ProviderCode: "adyen", Environment: e, HTTP: f, Creds: vpos.Credentials{"apiKey": "AQE-key", "merchantAccount": "ShopECOM", "liveUrlPrefix": "abc123-Shop"}}
}

var card = vpos.Card{Number: "4111111111111111", ExpMonth: "3", ExpYear: "30", CVV: "737", Holder: "Jane Doe"}

func js(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSale(t *testing.T) {
	f := &testkit.Fake{Default: `{"pspReference":"PSP1","resultCode":"Authorised","merchantReference":"PG1","additionalData":{"authCode":"A1"}}`}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 1875, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "1.2.3.4"}}
	r := a.Sale(context.Background(), env(f, vpos.EnvTest), req)
	if !r.Approved() || r.Refs["pspReference"] != "PSP1" || r.AuthCode != "A1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if f.URLs()[0] != "https://checkout-test.adyen.com/v71/payments" || f.Heads[0].Get("X-API-Key") != "AQE-key" || f.Heads[0].Get("Idempotency-Key") != "pay-PG1" {
		t.Fatalf("istek: %v %v", f.URLs(), f.Heads[0])
	}
	b := js(t, f.Last())
	pm := b["paymentMethod"].(map[string]any)
	if b["merchantAccount"] != "ShopECOM" || b["amount"].(map[string]any)["value"] != 1875.0 || pm["expiryMonth"] != "03" || pm["expiryYear"] != "2030" ||
		b["authenticationData"].(map[string]any)["attemptAuthentication"] != "never" || b["installments"].(map[string]any)["value"] != 3.0 {
		t.Fatalf("gövde: %v", b)
	}
	f.Default = `{"pspReference":"PSP1","resultCode":"Refused","refusalReason":"Not enough balance","refusalReasonCode":"12"}`
	if r := a.Sale(context.Background(), env(f, vpos.EnvTest), req); r.Status != vpos.StatusDeclined || r.Code != "12" {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	f.Default, f.Status = `{"status":401,"errorCode":"000","message":"HTTP Status Response - Unauthorized","errorType":"security"}`, 401
	if r := a.Sale(context.Background(), env(f, vpos.EnvTest), req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", r)
	}
	f.Status = 0
	f.Default = `{"resultCode":"Authorised"}`
	a.Sale(context.Background(), env(f, vpos.EnvLive), req)
	if f.URLs()[len(f.URLs())-1] != "https://abc123-Shop-checkout-live.adyenpayments.com/checkout/v71/payments" {
		t.Fatalf("canlı adres: %v", f.URLs())
	}
	e := env(f, vpos.EnvLive)
	e.Creds["liveUrlPrefix"] = "evil.com/x"
	if r := a.Sale(context.Background(), e, req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("geçersiz önek reddedilmeli: %+v", r)
	}
}

func TestThreeDS(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{
		"/payments":         `{"pspReference":"PSP2","resultCode":"RedirectShopper","action":{"type":"redirect","method":"GET","url":"https://checkoutshopper-test.adyen.com/3ds?x=1"}}`,
		"/payments/details": `{"pspReference":"PSP2","resultCode":"Authorised","merchantReference":"PG2","amount":{"currency":"EUR","value":10000}}`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.EUR, Installment: 1, Kind: "preauth", Card: card}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f, vpos.EnvTest), req)
	if fail != nil || b.Init.Kind != vpos.ThreeDSRedirect || b.Init.URL != "https://checkoutshopper-test.adyen.com/3ds?x=1" || b.State["pspReference"] != "PSP2" {
		t.Fatalf("3D başlangıcı: %+v %+v", b, fail)
	}
	body := js(t, f.Last())
	if body["returnUrl"] != "https://api.test/cb" || body["authenticationData"].(map[string]any)["attemptAuthentication"] != "always" || body["additionalData"].(map[string]any)["manualCapture"] != "true" {
		t.Fatalf("3D gövdesi: %v", body)
	}
	r := a.Complete3DS(context.Background(), env(f, vpos.EnvTest), req, map[string]string{"redirectResult": "RR"}, b.State)
	if !r.Approved() || r.Refs["pspReference"] != "PSP2" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if d := js(t, f.Last()); d["details"].(map[string]any)["redirectResult"] != "RR" {
		t.Fatalf("details isteği: %v", d)
	}
	f.Resp["/payments/details"] = `{"pspReference":"PSPX","resultCode":"Authorised","merchantReference":"OTHER"}`
	if r := a.Complete3DS(context.Background(), env(f, vpos.EnvTest), req, map[string]string{"redirectResult": "RR"}, b.State); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("başka siparişin sonucu reddedilmeli: %+v", r)
	}
	if r := a.Complete3DS(context.Background(), env(f, vpos.EnvTest), req, map[string]string{}, b.State); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("boş dönüş reddedilmeli: %+v", r)
	}
	f.Resp["/payments"] = `{"pspReference":"PSP3","resultCode":"RedirectShopper","action":{"type":"redirect","method":"POST","url":"https://acs.test/pa","data":{"MD":"md1","PaReq":"pq","TermUrl":"https://api.test/cb"}}}`
	if b, fail := a.Begin3DS(context.Background(), env(f, vpos.EnvTest), req); fail != nil || b.Init.Kind != vpos.ThreeDSForm || b.Init.Fields["MD"] != "md1" {
		t.Fatalf("POST yönlendirme: %+v %+v", b, fail)
	}
}

func TestModifications(t *testing.T) {
	f := &testkit.Fake{Default: `{"pspReference":"MOD1","status":"received"}`}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PG3", Currency: vpos.USD, Refs: map[string]string{"pspReference": "PSP3", "orderId": "PG3"}}
	if r := a.PostAuth(context.Background(), env(f, vpos.EnvTest), &vpos.PostAuthRequest{FollowUp: fu, Amount: 700}); !r.Approved() || f.Paths[0] != "/v71/payments/PSP3/captures" {
		t.Fatalf("kapama: %+v %v", r, f.Paths)
	}
	if b := js(t, f.Last()); b["amount"].(map[string]any)["value"] != 700.0 || b["amount"].(map[string]any)["currency"] != "USD" {
		t.Fatalf("kapama gövdesi: %v", b)
	}
	if r := a.Cancel(context.Background(), env(f, vpos.EnvTest), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() || f.Paths[1] != "/v71/payments/PSP3/reversals" {
		t.Fatalf("iptal: %+v", r)
	}
	if r := a.Refund(context.Background(), env(f, vpos.EnvTest), &vpos.RefundRequest{FollowUp: fu, Amount: 250}); !r.Approved() || f.Paths[2] != "/v71/payments/PSP3/refunds" {
		t.Fatalf("iade: %+v", r)
	}
	f.Default, f.Status = `{"status":422,"errorCode":"167","message":"Original pspReference required for this operation","errorType":"validation"}`, 422
	if r := a.Refund(context.Background(), env(f, vpos.EnvTest), &vpos.RefundRequest{FollowUp: fu, Amount: 250}); r.Status != vpos.StatusDeclined {
		t.Fatalf("doğrulama hatası red olmalı: %+v", r)
	}
}

func TestWallet(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{
		"/payments":       `{"pspReference":"PSPW","resultCode":"Authorised","merchantReference":"PGW"}`,
		"/paymentMethods": `{"paymentMethods":[{"type":"scheme","name":"Kart"},{"type":"googlepay","configuration":{"merchantId":"1000","gatewayMerchantId":"ShopECOM"}},{"type":"applepay","configuration":{"merchantId":"m","merchantName":"Shop"}}]}`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGW", Amount: 5000, Currency: vpos.EUR, Installment: 1, Kind: "sale",
		Wallet: &vpos.WalletToken{Type: vpos.WalletGooglePay, Token: `{"signature":"MEUCIQ","protocolVersion":"ECv2"}`}}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f, vpos.EnvTest), req)
	if fail != nil || b.State["final"] != "Authorised" {
		t.Fatalf("cüzdan ödemesi onaylanmalı: %+v %+v", b, fail)
	}
	body := js(t, f.Last())
	pm := body["paymentMethod"].(map[string]any)
	if pm["type"] != "googlepay" || pm["googlePayToken"] == nil || pm["number"] != nil || body["authenticationData"] != nil {
		t.Fatalf("cüzdan gövdesi: %v", body)
	}
	if r := a.Complete3DS(context.Background(), env(f, vpos.EnvTest), req, nil, b.State); !r.Approved() {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}

	e := env(f, vpos.EnvTest)
	if _, err := a.WalletConfig(context.Background(), e, vpos.WalletQuery{Amount: 5000, Currency: vpos.EUR}); err != vpos.ErrWalletOff {
		t.Fatalf("client key yoksa cüzdan kapalı olmalı: %v", err)
	}
	e.Creds["clientKey"] = "live_ABCDEFGHIJKL"
	if _, err := a.WalletConfig(context.Background(), e, vpos.WalletQuery{}); err == nil {
		t.Fatal("test ortamında canlı client key reddedilmeli")
	}
	e.Creds["clientKey"] = "test_ABCDEFGHIJKL"
	cfg, err := a.WalletConfig(context.Background(), e, vpos.WalletQuery{Amount: 5000, Currency: vpos.EUR, Country: "nl"})
	if err != nil || len(cfg.Types) != 2 || cfg.Public["environment"] != "test" || cfg.Public["countryCode"] != "NL" {
		t.Fatalf("cüzdan ayarı: %+v %v", cfg, err)
	}
	if l := cfg.Public["paymentMethodsResponse"].(map[string]any)["paymentMethods"].([]any); len(l) != 2 {
		t.Fatalf("yalnızca cüzdan yöntemleri dönmeli: %v", l)
	}
	if q := js(t, f.Last()); q["merchantAccount"] != "ShopECOM" || q["countryCode"] != "NL" {
		t.Fatalf("paymentMethods isteği: %v", q)
	}
}
