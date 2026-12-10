package akbank

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

// Referans vektörler: mewebstudio/pos AkbankPosCryptTest (banka örnek verileri).
const testSecret = "3230323330393034313735303032363031353172675f357637355f3273387373745f7233725f73323333383737335f323272383774767276327672323531355f"

func TestFormHashReferenceVector(t *testing.T) {
	f := map[string]string{
		"paymentModel": "3D", "txnCode": "3000", "merchantSafeId": "2023090417500272654BD9A49CF07574", "terminalSafeId": "2023090417500284633D137A249DBBEB",
		"orderId": "20240404A4B0", "lang": "TR", "amount": "1.01", "ccbRewardAmount": "1.00", "pcbRewardAmount": "1.00", "xcbRewardAmount": "1.00",
		"currencyCode": "949", "installCount": "1", "okUrl": "http://localhost/akbankpos/3d/response.php", "failUrl": "http://localhost/akbankpos/3d/response.php",
		"emailAddress": "test@test.com", "randomNumber": "AEDDD8688E11A3DC588DAB2ED59B2F64D45E798761CEFF17F4DB47581072697890180C4195986250F89C2C67A04A3B96F0AC66AE99B49BB7BEE618FBD621C4CD",
		"requestDateTime": "2024-04-04T21:11:41.000", "creditCard": "4355093000315232", "expiredDate": "1135", "cvv": "665",
	}
	if got := formHash(testSecret, f); got != "ilR2mCExklKEti+2x61A8pcOfzJ5z5M6xMYmmU8ClaKaDuxKooFuH3v7XW/ba25xlTDqGN1H//i0zTiJl5YnfA==" {
		t.Fatalf("3D form hash referans vektörle uyuşmuyor: %s", got)
	}
}

func cbVector() map[string]string {
	return map[string]string{
		"txnCode": "1000", "responseCode": "VPS-0000", "responseMessage": "BAŞARILI", "hostResponseCode": "00", "hostMessage": "000 ONAY KODU XXXXXX",
		"txnDateTime": "2024-04-18T20:27:45.000", "merchantSafeId": "2023090417500272654BD9A49CF07574", "terminalSafeId": "2023090417500284633D137A249DBBEB",
		"cardHolderName": "TD**", "orderId": "2024041811DA", "authCode": "306456", "rrn": "411024360235", "batchNumber": "43", "stan": "86",
		"additionalInstallCount": "0", "deferingMonth": "2", "ccbEarnedRewardAmount": "0.01", "ccbBalanceRewardAmount": "215.62", "ccbRewardDesc": "CHIP PARA",
		"pcbEarnedRewardAmount": "0.00", "pcbBalanceRewardAmount": "0.00", "pcbRewardDesc": "", "xcbEarnedRewardAmount": "0.00", "xcbBalanceRewardAmount": "0.00", "xcbRewardDesc": "",
		"hashParams": "txnCode+responseCode+responseMessage+hostResponseCode+hostMessage+txnDateTime+merchantSafeId+terminalSafeId+orderId+cardHolderName+authCode+rrn+batchNumber+stan+additionalInstallCount+deferingMonth+ccbEarnedRewardAmount+ccbBalanceRewardAmount+ccbRewardDesc+pcbEarnedRewardAmount+pcbBalanceRewardAmount+xcbEarnedRewardAmount+xcbBalanceRewardAmount",
		"hash":       "PO/pybfGrY7fesPoAq2U2B1bkpudx659yMyjTnnfP/Cw5MKR1t7mKvRnZdPBxu9nCC7qJFdr3mJSPTdMwYc3SA==",
	}
}

func TestCallbackHashReferenceVector(t *testing.T) {
	cb := cbVector()
	if !checkCallbackHash(testSecret, cb) {
		t.Fatal("banka örnek callback imzası doğrulanmalı")
	}
	cb["authCode"] = "999999"
	if checkCallbackHash(testSecret, cb) {
		t.Fatal("değiştirilmiş callback reddedilmeli")
	}
	cb = cbVector()
	cb["hashParams"] = ""
	if checkCallbackHash(testSecret, cb) {
		t.Fatal("hashParams olmayan callback reddedilmeli")
	}
}

type fake struct {
	resp    []string
	status  int
	bodies  []string
	headers []http.Header
	urls    []string
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.bodies, f.headers, f.urls = append(f.bodies, string(b)), append(f.headers, r.Header.Clone()), append(f.urls, r.URL.String())
	out := `{"responseCode":"VPS-9999"}`
	if len(f.resp) > 0 {
		out, f.resp = f.resp[0], f.resp[1:]
	}
	st := f.status
	if st == 0 {
		st = 200
	}
	return &http.Response{StatusCode: st, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(out))}, nil
}

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "akbank", Environment: vpos.EnvTest, HTTP: d,
		Creds: vpos.Credentials{"merchantSafeId": "2023090417500272654BD9A49CF07574", "terminalSafeId": "2023090417500284633D137A249DBBEB", "secretKey": testSecret}}
}

var card = vpos.Card{Number: "4355093000315232", ExpMonth: "11", ExpYear: "2035", CVV: "665", Holder: "Test"}

func TestSaleSignsBodyAndMaps(t *testing.T) {
	f := &fake{resp: []string{`{"responseCode":"VPS-0000","txnCode":"1000","order":{"orderId":"O1"},"transaction":{"authCode":"A1","rrn":"R1","batchNumber":"4"}}`}}
	res := (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{OrderID: "O1", Amount: 12050, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card, Customer: vpos.Customer{IP: "1.2.3.4"}})
	if !res.Approved() || res.AuthCode != "A1" || res.RRN != "R1" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	if f.urls[0] != "https://apipre.akbank.com/api/v1/payment/virtualpos/transaction/process" {
		t.Fatalf("test URL'si hatalı: %s", f.urls[0])
	}
	if want := hash(testSecret, f.bodies[0]); f.headers[0].Get("auth-hash") != want {
		t.Fatalf("auth-hash gövdenin HMAC-SHA512 değeri olmalı")
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(f.bodies[0]), &body)
	tx := body["transaction"].(map[string]any)
	cd := body["card"].(map[string]any)
	if body["txnCode"] != "1000" || tx["amount"] != "120.50" || tx["installCount"] != float64(3) || tx["currencyCode"] != float64(949) || cd["expireDate"] != "1135" {
		t.Fatalf("istek alanları hatalı: %s", f.bodies[0])
	}
	if l := len(body["randomNumber"].(string)); l != 128 {
		t.Fatalf("randomNumber 128 karakter olmalı: %d", l)
	}
	dec := (&Adapter{}).Sale(context.Background(), env(&fake{resp: []string{`{"responseCode":"VPS-1234","hostMessage":"YETERSIZ BAKIYE"}`}}), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if dec.Status != vpos.StatusDeclined || dec.Message != "YETERSIZ BAKIYE" {
		t.Fatalf("red bekleniyordu: %+v", dec)
	}
	cfg := (&Adapter{}).Sale(context.Background(), env(&fake{status: 401, resp: []string{`{"code":"401","message":"Unauthorized"}`}}), &vpos.PaymentRequest{OrderID: "O", Amount: 100, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card})
	if cfg.ErrorKind != vpos.ErrConfig {
		t.Fatalf("401 yapılandırma hatası olmalı: %+v", cfg)
	}
}

func TestBegin3DSFormIsSignedAndComplete(t *testing.T) {
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "2024041811DA", Amount: 5000, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api/cb"}
	b, fail := a.Begin3DS(context.Background(), env(&fake{}), req)
	if fail != nil {
		t.Fatal(fail)
	}
	fl := b.Init.Fields
	if b.Init.Action != "https://virtualpospaymentgatewaypre.akbank.com/securepay" || fl["paymentModel"] != "3D_PAY" || fl["txnCode"] != "3000" || fl["amount"] != "50.00" || fl["okUrl"] != "https://api/cb" || fl["failUrl"] != "https://api/cb" {
		t.Fatalf("3D formu hatalı: %+v", b.Init)
	}
	h := fl["hash"]
	delete(fl, "hash")
	if formHash(testSecret, fl) != h {
		t.Fatal("form imzası yeniden hesaplanınca tutmalı")
	}
	pre := *req
	pre.Kind = "preauth"
	if b2, _ := a.Begin3DS(context.Background(), env(&fake{}), &pre); b2.Init.Fields["txnCode"] != "3004" {
		t.Fatal("ön provizyon 3004 olmalı")
	}

	// Banka örnek callback'i: doğru sipariş → onay; farklı sipariş → ret
	cb := cbVector()
	ok := *req
	ok.OrderID = "2024041811DA"
	r := a.Complete3DS(context.Background(), env(&fake{}), &ok, cb, nil)
	if !r.Approved() || r.AuthCode != "306456" || r.RRN != "411024360235" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	bad := ok
	bad.OrderID = "BASKA"
	if r := a.Complete3DS(context.Background(), env(&fake{}), &bad, cb, nil); r.Approved() || r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("sipariş uyuşmazlığı reddedilmeli: %+v", r)
	}
	tampered := cbVector()
	tampered["responseCode"] = "VPS-0000"
	tampered["authCode"] = "1"
	if r := a.Complete3DS(context.Background(), env(&fake{}), &ok, tampered, nil); r.Approved() {
		t.Fatalf("imzası bozuk callback onaylanmamalı: %+v", r)
	}
}

func TestFollowUpsAndSearch(t *testing.T) {
	ok := `{"responseCode":"VPS-0000","order":{"orderId":"O1"},"transaction":{"authCode":"A","rrn":"R"}}`
	f := &fake{resp: []string{ok, ok, ok}}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "O1", Currency: vpos.TRY, CustomerIP: "1.1.1.1"}
	if !a.PostAuth(context.Background(), env(f), &vpos.PostAuthRequest{FollowUp: fu, Amount: 500}).Approved() ||
		!a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: fu}).Approved() ||
		!a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 250}).Approved() {
		t.Fatal("takip işlemleri onaylanmalı")
	}
	for i, code := range []string{"1005", "1003", "1002"} {
		if !strings.Contains(f.bodies[i], `"txnCode":"`+code+`"`) || !strings.Contains(f.bodies[i], `"orderId":"O1"`) {
			t.Fatalf("%s isteği hatalı: %s", code, f.bodies[i])
		}
	}
	sf := &fake{resp: []string{`{"responseCode":"VPS-0000","txnDetailList":[{"txnCode":"1000","responseCode":"VPS-0000","txnStatus":"R","amount":50.5,"authCode":"A","rrn":"R"}]}`}}
	r := a.Search(context.Background(), env(sf), &vpos.SearchRequest{FollowUp: fu})
	if !r.Found || r.State != vpos.SearchRefunded || r.Amount != 5050 || !strings.Contains(sf.bodies[0], `"txnCode":"1010"`) {
		t.Fatalf("iade edilmiş sipariş bekleniyordu: %+v", r)
	}
	nf := a.Search(context.Background(), env(&fake{resp: []string{`{"responseCode":"VPS-1105","responseMessage":"Kayit bulunamadi"}`}}), &vpos.SearchRequest{FollowUp: fu})
	if nf.Found || nf.ErrorKind != "" {
		t.Fatalf("bulunamadı bekleniyordu: %+v", nf)
	}
}
