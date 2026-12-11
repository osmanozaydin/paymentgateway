package stripe

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

func env(f *testkit.Fake, key string) *vpos.Env {
	return &vpos.Env{ProviderCode: "stripe", Environment: vpos.EnvTest, HTTP: f, Creds: vpos.Credentials{"secretKey": key}}
}

var card = vpos.Card{Number: "4242424242424242", ExpMonth: "04", ExpYear: "2030", CVV: "123", Holder: "Jane Doe"}

func form(s string) url.Values { v, _ := url.ParseQuery(s); return v }

const okPI = `{"id":"pi_1","object":"payment_intent","status":"succeeded","amount":1875,"currency":"usd","metadata":{"order_id":"PG1"},"latest_charge":{"id":"ch_1","amount_refunded":0}}`

func TestSale(t *testing.T) {
	f := &testkit.Fake{Default: okPI}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 1875, Currency: vpos.USD, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{Email: "a@b.c"}}
	r := a.Sale(context.Background(), env(f, "sk_test_x"), req)
	if !r.Approved() || r.Refs["paymentIntent"] != "pi_1" || r.Refs["charge"] != "ch_1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	h := f.Heads[0]
	if f.URLs()[0] != "https://api.stripe.com/v1/payment_intents" || h.Get("Authorization") != "Bearer sk_test_x" || h.Get("Idempotency-Key") != "pi-PG1" {
		t.Fatalf("istek: %v %v", f.URLs(), h)
	}
	v := form(f.Last())
	if v.Get("amount") != "1875" || v.Get("currency") != "usd" || v.Get("confirm") != "true" || v.Get("error_on_requires_action") != "true" ||
		v.Get("payment_method_data[card][number]") != card.Number || v.Get("payment_method_data[card][exp_month]") != "4" || v.Get("metadata[order_id]") != "PG1" || v.Get("capture_method") != "" {
		t.Fatalf("gövde: %v", v)
	}

	f.Default = `{"error":{"type":"card_error","code":"card_declined","decline_code":"insufficient_funds","message":"Your card has insufficient funds."}}`
	f.Status = 402
	if r := a.Sale(context.Background(), env(f, "sk_test_x"), req); r.Status != vpos.StatusDeclined || r.Code != "insufficient_funds" {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	f.Status = 401
	f.Default = `{"error":{"type":"invalid_request_error","message":"Invalid API Key provided"}}`
	if r := a.Sale(context.Background(), env(f, "sk_test_x"), req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", r)
	}
	if r := a.Sale(context.Background(), env(f, "sk_live_x"), req); r.ErrorKind != vpos.ErrConfig || !strings.Contains(r.Message, "canlı") {
		t.Fatalf("test ortamında canlı anahtar reddedilmeli: %+v", r)
	}
	req.Installment = 3
	if r := a.Sale(context.Background(), env(f, "sk_test_x"), req); r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("taksit reddedilmeli: %+v", r)
	}
}

func TestThreeDSAndPreauth(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{
		"/v1/payment_intents":      `{"id":"pi_2","status":"requires_action","next_action":{"type":"redirect_to_url","redirect_to_url":{"url":"https://hooks.stripe.com/3d/abc"}}}`,
		"/v1/payment_intents/pi_2": `{"id":"pi_2","status":"requires_capture","amount":10000,"currency":"eur","metadata":{"order_id":"PG2"},"latest_charge":{"id":"ch_2"}}`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.EUR, Installment: 1, Kind: "preauth", Card: card}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f, "sk_test_x"), req)
	if fail != nil || b.Init.Kind != vpos.ThreeDSRedirect || b.Init.URL != "https://hooks.stripe.com/3d/abc" || b.State["paymentIntent"] != "pi_2" {
		t.Fatalf("3D başlangıcı: %+v %+v", b, fail)
	}
	if v := form(f.Last()); v.Get("return_url") != "https://api.test/cb" || v.Get("payment_method_options[card][request_three_d_secure]") != "any" || v.Get("capture_method") != "manual" {
		t.Fatalf("3D gövdesi: %v", v)
	}
	r := a.Complete3DS(context.Background(), env(f, "sk_test_x"), req, map[string]string{"payment_intent": "pi_2"}, b.State)
	if !r.Approved() || r.Refs["paymentIntent"] != "pi_2" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if f.Paths[len(f.Paths)-1] != "/v1/payment_intents/pi_2" {
		t.Fatalf("sonuç Stripe'tan okunmalı: %v", f.Paths)
	}
	if r := a.Complete3DS(context.Background(), env(f, "sk_test_x"), req, map[string]string{"payment_intent": "pi_evil"}, b.State); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("başka ödemenin dönüşü reddedilmeli: %+v", r)
	}
	other := *req
	other.Amount = 1
	if r := a.Complete3DS(context.Background(), env(f, "sk_test_x"), &other, nil, b.State); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("tutar uyuşmazlığı reddedilmeli: %+v", r)
	}
	f.Resp["/v1/payment_intents/pi_2"] = `{"id":"pi_2","status":"requires_payment_method","amount":10000,"currency":"eur","metadata":{"order_id":"PG2"},"last_payment_error":{"type":"card_error","code":"payment_intent_authentication_failure","message":"3DS failed"}}`
	if r := a.Complete3DS(context.Background(), env(f, "sk_test_x"), req, nil, b.State); r.Approved() {
		t.Fatalf("başarısız 3D onaylanmamalı: %+v", r)
	}
}

func TestFollowUpsAndSearch(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{
		"/capture":                 `{"id":"pi_3","status":"succeeded"}`,
		"/cancel":                  `{"id":"pi_3","status":"canceled"}`,
		"/v1/refunds":              `{"id":"re_1","status":"succeeded"}`,
		"/v1/payment_intents/pi_3": `{"id":"pi_3","status":"requires_capture","amount":1000}`,
	}}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PG3", Refs: map[string]string{"paymentIntent": "pi_3"}}
	if r := a.PostAuth(context.Background(), env(f, "sk_test_x"), &vpos.PostAuthRequest{FollowUp: fu, Amount: 700}); !r.Approved() || form(f.Last()).Get("amount_to_capture") != "700" {
		t.Fatalf("kapama: %+v %s", r, f.Last())
	}
	if r := a.Cancel(context.Background(), env(f, "sk_test_x"), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() || f.Paths[len(f.Paths)-1] != "/v1/payment_intents/pi_3/cancel" {
		t.Fatalf("yakalanmamış ödeme iptal edilmeli: %+v %v", r, f.Paths)
	}
	f.Resp["/v1/payment_intents/pi_3"] = `{"id":"pi_3","status":"succeeded","amount":1000}`
	if r := a.Cancel(context.Background(), env(f, "sk_test_x"), &vpos.CancelRequest{FollowUp: fu}); !r.Approved() || f.Paths[len(f.Paths)-1] != "/v1/refunds" {
		t.Fatalf("yakalanmış ödeme tam iade edilmeli: %+v %v", r, f.Paths)
	}
	if r := a.Refund(context.Background(), env(f, "sk_test_x"), &vpos.RefundRequest{FollowUp: fu, Amount: 250}); !r.Approved() || form(f.Last()).Get("amount") != "250" {
		t.Fatalf("iade: %+v", r)
	}
	for body, want := range map[string]vpos.SearchState{
		`{"id":"pi_3","status":"succeeded","amount":1000,"latest_charge":{"amount_refunded":0}}`:    vpos.SearchApproved,
		`{"id":"pi_3","status":"succeeded","amount":1000,"latest_charge":{"amount_refunded":400}}`:  vpos.SearchPartiallyRefunded,
		`{"id":"pi_3","status":"succeeded","amount":1000,"latest_charge":{"amount_refunded":1000}}`: vpos.SearchRefunded,
		`{"id":"pi_3","status":"requires_capture","amount":1000}`:                                   vpos.SearchPreauth,
		`{"id":"pi_3","status":"canceled","amount":1000}`:                                           vpos.SearchCancelled,
	} {
		f.Resp["/v1/payment_intents/pi_3"] = body
		if r := a.Search(context.Background(), env(f, "sk_test_x"), &vpos.SearchRequest{FollowUp: fu}); r.State != want {
			t.Fatalf("%s: %+v", body, r)
		}
	}
	f.Resp["/v1/payment_intents/search"] = `{"data":[{"id":"pi_9","status":"succeeded","amount":500}]}`
	if r := a.Search(context.Background(), env(f, "sk_test_x"), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PG9"}}); r.State != vpos.SearchApproved || !strings.Contains(f.URLs()[len(f.URLs())-1], "order_id") {
		t.Fatalf("sipariş no ile arama: %+v %v", r, f.URLs())
	}
}

func TestWallet(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{
		"/v1/payment_intents":        `{"id":"pi_w","status":"succeeded","amount":5000,"currency":"usd","metadata":{"order_id":"PGW"}}`,
		"/v1/account":                `{"id":"acct_1","country":"ie"}`,
		"/v1/payment_method_domains": `{"data":[]}`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGW", Amount: 5000, Currency: vpos.USD, Installment: 1, Kind: "sale",
		Wallet: &vpos.WalletToken{Type: vpos.WalletApplePay, Token: "pm_1AbcdEFGhij"}}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f, "sk_test_x"), req)
	if fail != nil || b.Init.URL != "https://api.test/cb" {
		t.Fatalf("cüzdan ödemesi hemen sonuçlanmalı: %+v %+v", b, fail)
	}
	v := form(f.Last())
	if v.Get("payment_method") != "pm_1AbcdEFGhij" || v.Get("payment_method_data[card][number]") != "" || v.Get("payment_method_options[card][request_three_d_secure]") != "automatic" || v.Get("metadata[wallet]") != "apple_pay" {
		t.Fatalf("cüzdan gövdesi: %v", v)
	}
	req.Wallet = &vpos.WalletToken{Type: vpos.WalletGooglePay, Token: "tok_1Abcdefgh"}
	a.Begin3DS(context.Background(), env(f, "sk_test_x"), req)
	if v := form(f.Last()); v.Get("payment_method_data[card][token]") != "tok_1Abcdefgh" || v.Get("payment_method") != "" {
		t.Fatalf("Google Pay jetonu: %v", v)
	}
	req.Wallet.Token = "4242424242424242"
	if _, r := a.Begin3DS(context.Background(), env(f, "sk_test_x"), req); r == nil || r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("geçersiz jeton reddedilmeli: %+v", r)
	}

	e := env(f, "sk_test_wallet")
	if _, err := a.WalletConfig(context.Background(), e, vpos.WalletQuery{Domain: "api.test"}); err != vpos.ErrWalletOff {
		t.Fatalf("yayınlanabilir anahtar yoksa cüzdan kapalı olmalı: %v", err)
	}
	e.Creds["publishableKey"] = "pk_live_x"
	if _, err := a.WalletConfig(context.Background(), e, vpos.WalletQuery{}); err == nil {
		t.Fatal("test ortamında canlı yayınlanabilir anahtar reddedilmeli")
	}
	e.Creds["publishableKey"] = "pk_test_abc"
	cfg, err := a.WalletConfig(context.Background(), e, vpos.WalletQuery{Domain: "api.test"})
	if err != nil || cfg.Public["publishableKey"] != "pk_test_abc" || cfg.Public["country"] != "IE" || cfg.Public["secretKey"] != nil {
		t.Fatalf("cüzdan ayarı: %+v %v", cfg, err)
	}
	if f.Paths[len(f.Paths)-1] != "/v1/payment_method_domains" || form(f.Last()).Get("domain_name") != "api.test" {
		t.Fatalf("alan adı kaydedilmeli: %v %s", f.Paths, f.Last())
	}
	n := len(f.Paths)
	a.WalletConfig(context.Background(), e, vpos.WalletQuery{Domain: "api.test"})
	if len(f.Paths) != n {
		t.Fatalf("hesap ve alan adı önbellekten gelmeli: %v", f.Paths[n:])
	}
}
