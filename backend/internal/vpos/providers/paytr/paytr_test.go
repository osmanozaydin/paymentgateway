package paytr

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
	paths []string
	forms []url.Values
	resp  map[string]string
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	v, _ := url.ParseQuery(string(b))
	f.paths, f.forms = append(f.paths, r.URL.Path), append(f.forms, v)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(f.resp[r.URL.Path]))}, nil
}

// Referans kütüphanenin test hesabı: merchant_key / merchant_salt.
const mKey, mSalt = "wWwU8buJp6jo1r25", "YEUaNcdHXqyt7hjt"

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "paytr", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{"merchantId": "123456", "merchantKey": mKey, "merchantSalt": mSalt}}
}

func TestTokenGoldenVectors(t *testing.T) {
	cases := []struct {
		parts []string
		want  string
	}{
		{[]string{"123456", "127.0.0.1", "order-456", "test@example.com", "5000", "card", "0", "TL", "1", "1"}, "guwHEsodarZg3KTuihE7fpb+qAdKI0IQMUkrGFWZDO0="},
		{[]string{"123456", "order-789", "5000"}, "7ZqQEds0nem2gCqpLltwuNlmV9f7KHVlc73qeiNjwMg="},
		{[]string{"123456", "order-999"}, "mIFJNpzMuo/gd9pcPNBinujmMVlEkR3DHZ6stLoQo/s="},
	}
	for _, c := range cases {
		if got := Token(mKey, mSalt, c.parts...); got != c.want {
			t.Errorf("Token(%v) = %s, beklenen %s", c.parts, got, c.want)
		}
	}
	form := map[string]string{"hash": "ZDVOQUw4aDJhNR5dWYBC5bD95bLtSOtj9DzzSQ9sUHs=", "merchant_oid": "202606234E4E", "status": "success", "total_amount": "1001"}
	res, ok := (&Adapter{}).VerifyNotify(env(nil), form)
	if !ok || !res.Approved || res.Amount != 1001 || res.OrderID != "202606234E4E" {
		t.Fatalf("gerçek bildirim doğrulanmalı: %+v %v", res, ok)
	}
	form["total_amount"] = "1"
	if _, ok := (&Adapter{}).VerifyNotify(env(nil), form); ok {
		t.Fatal("değiştirilmiş bildirim reddedilmeli")
	}
}

var card = vpos.Card{Number: "4355084355084358", ExpMonth: "12", ExpYear: "2030", CVV: "000", Holder: "Ali Veli"}

func TestThreeDSFlowVerifiedByStatusQuery(t *testing.T) {
	f := &fake{resp: map[string]string{"/odeme/durum-sorgu": `{"status":"success","payment_amount":"100.25","payment_total":"100.25","auth_code":"778899","currency":"TL","taksit":"0","returns":[]}`}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGT1", Amount: 10025, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card,
		Customer: vpos.Customer{IP: "85.1.2.3", Email: "a@b.co"}, Description: "Sipariş"}, CallbackURL: "https://api.test/cb/p/t"}
	begin, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || begin.Init.Kind != vpos.ThreeDSForm || begin.Init.Action != "https://www.paytr.com/odeme" {
		t.Fatalf("3D formu: %+v %+v", begin, fail)
	}
	fl := begin.Init.Fields
	want := Token(mKey, mSalt, "123456", "85.1.2.3", "PGT1", "a@b.co", "100.25", "card", "0", "TL", "1", "0")
	if fl["paytr_token"] != want || fl["merchant_ok_url"] != "https://api.test/cb/p/t?r=ok" || fl["non_3d"] != "0" || fl["expiry_year"] != "30" ||
		fl["user_basket"] != `[[&#34;Siparis&#34;,&#34;100.25&#34;,1]]` {
		t.Fatalf("form alanları hatalı: %v", fl)
	}
	// Başarısız dönüş
	if r := a.Complete3DS(context.Background(), env(f), req, map[string]string{"r": "fail", "fail_message": "Kart limiti"}, nil); r.ErrorKind != vpos.Err3DSFailed || len(f.paths) != 0 {
		t.Fatalf("fail dönüşü 3D hatası olmalı: %+v", r)
	}
	// Başarılı dönüş durum sorgusuyla doğrulanır
	r := a.Complete3DS(context.Background(), env(f), req, map[string]string{"r": "ok"}, nil)
	if !r.Approved() || r.AuthCode != "778899" || f.paths[0] != "/odeme/durum-sorgu" || f.forms[0].Get("paytr_token") != Token(mKey, mSalt, "123456", "PGT1") {
		t.Fatalf("durum sorgusu ile onay bekleniyordu: %+v", r)
	}
	// Henüz görünmüyorsa reddedilmez, bekleyen kalır
	f.resp["/odeme/durum-sorgu"] = `{"status":"error","err_no":"003","err_msg":"Siparis bulunamadi"}`
	if r := a.Complete3DS(context.Background(), env(f), req, map[string]string{"r": "ok"}, nil); !r.Pending || r.Approved() || r.Status == vpos.StatusDeclined {
		t.Fatalf("bekleyen sonuç bekleniyordu: %+v", r)
	}
}

func TestRefundAndSearchRefundState(t *testing.T) {
	f := &fake{resp: map[string]string{
		"/odeme/iade":        `{"status":"success","merchant_oid":"PGT1","return_amount":"50.00"}`,
		"/odeme/durum-sorgu": `{"status":"success","payment_amount":"100.25","payment_total":"100.25","returns":[{"return_amount":"50.00"}]}`,
	}}
	a := &Adapter{}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: vpos.FollowUp{OrderID: "PGT1"}, Amount: 5000}); !r.Approved() ||
		f.forms[0].Get("return_amount") != "50.00" || f.forms[0].Get("paytr_token") != Token(mKey, mSalt, "123456", "PGT1", "50.00") {
		t.Fatalf("iade isteği hatalı: %+v %v", r, f.forms[0])
	}
	sr := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PGT1"}})
	if !sr.Found || sr.State != vpos.SearchPartiallyRefunded || sr.Refunded != 5000 {
		t.Fatalf("kısmi iade durumu bekleniyordu: %+v", sr)
	}
}
