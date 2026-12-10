package odeal

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
	"paymentgateway/internal/vpos/providers/testkit"
)

func env(f *testkit.Fake) *vpos.Env {
	return &vpos.Env{ProviderCode: "odeal", Environment: vpos.EnvTest, HTTP: f, Creds: vpos.Credentials{"clientId": "cid", "clientSecret": "cs"}}
}

const tokenResp = `{"accessToken":"TOK","tokenType":"bearer","expiresIn":1799,"scope":"vpos"}`

var card = vpos.Card{Number: "4546711234567894", ExpMonth: "4", ExpYear: "2030", CVV: "000", Holder: "Ali Veli"}

func js(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSaleAndTokenCache(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{"/token": tokenResp, "/vpos/init-with-card": `{"result":{"id":991,"message":"Başarılı","success":true}}`}}
	a := &Adapter{}
	req := &vpos.PaymentRequest{OrderID: "PG1", Amount: 1875, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card, Customer: vpos.Customer{Phone: "+90 532 111 22 33"}}
	r := a.Sale(context.Background(), env(f), req)
	if !r.Approved() || r.Refs["id"] != "991" || r.Refs["externalId"] != "PG1" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if f.URLs()[0] != "https://auth-sandbox.odeal.com/api/v1/token" || f.URLs()[1] != "https://api-stg.odeal.com/vpos/init-with-card" {
		t.Fatalf("adresler: %v", f.URLs())
	}
	if tb := js(t, f.Bodies[0]); tb["grantType"] != "client_credentials" || tb["scope"] != "vpos" || tb["clientSecret"] != "cs" {
		t.Fatalf("token isteği: %v", tb)
	}
	b := js(t, f.Last())
	c := b["card"].(map[string]any)
	if f.Heads[1].Get("Authorization") != "Bearer TOK" || b["amount"] != 18.75 || b["externalId"] != "PG1" || b["phone"] != "5321112233" || c["month"] != "04" || c["year"] != "30" {
		t.Fatalf("ödeme isteği: %v %v", b, f.Heads[1])
	}
	a.Sale(context.Background(), env(f), req)
	if len(f.Paths) != 3 {
		t.Fatalf("token önbelleklenmeli: %v", f.Paths)
	}

	f.Resp["/vpos/init-with-card"] = `{"result":{"message":"Yetersiz bakiye","success":false}}`
	if r := a.Sale(context.Background(), env(f), req); r.Status != vpos.StatusDeclined || r.Message != "Yetersiz bakiye" {
		t.Fatalf("red bekleniyordu: %+v", r)
	}
	f.Resp["/vpos/init-with-card"] = `{"result":{"message":"3D zorunlu","force3DPayment":true,"success":false}}`
	if r := a.Sale(context.Background(), env(f), req); r.Code != "FORCE_3D" {
		t.Fatalf("3D zorunluluğu: %+v", r)
	}
}

func TestTokenRenewOn401(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{"/token": tokenResp}, Default: `{"result":{"success":true}}`}
	a := &Adapter{}
	a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: vpos.FollowUp{OrderID: "PG1"}})
	f.Status = 401
	r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: vpos.FollowUp{OrderID: "PG1"}})
	if r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yetki hatası bekleniyordu: %+v", r)
	}
	if n := strings.Count(strings.Join(f.Paths, ","), "/token"); n != 2 {
		t.Fatalf("401 sonrası token bir kez yenilenmeli: %v", f.Paths)
	}
}

func TestThreeDS(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{"/token": tokenResp,
		"/vpos/init-3d":      `{"result":{"id":992,"threeDFormHtml":"<form action=\"https://acs\"></form>","success":true}}`,
		"/vpos/check-status": `{"result":{"payment_status":"COMPLETED","order":{"auth_code":"A1","reference_id":"R1","id":"O1"}}}`}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PG2", Amount: 10000, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card}, CallbackURL: "https://api.test/cb"}
	b, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || b.Init.Kind != vpos.ThreeDSHTML || !strings.Contains(b.Init.HTML, "https://acs") || b.State["id"] != "992" {
		t.Fatalf("3D başlangıcı: %+v %+v", b, fail)
	}
	if body := js(t, f.Last()); body["returnUrl"] != "https://api.test/cb" || body["successRedirectUrl"] != "https://api.test/cb" || body["installment"] != 3.0 {
		t.Fatalf("3D isteği: %v", body)
	}
	// Sahte "COMPLETED" dönüşü tek başına onay sayılmaz; karar durum sorgusundan gelir.
	cb := map[string]string{"payment_status": "COMPLETED", "externalId": "PG2"}
	r := a.Complete3DS(context.Background(), env(f), req, cb, b.State)
	if !r.Approved() || r.AuthCode != "A1" || r.RRN != "R1" || r.Refs["id"] != "992" {
		t.Fatalf("onay bekleniyordu: %+v", r)
	}
	if body := js(t, f.Last()); body["externalId"] != "PG2" {
		t.Fatalf("durum sorgusu: %v", body)
	}
	f.Resp["/vpos/check-status"] = `{"result":{"payment_status":"FAILED"}}`
	if r := a.Complete3DS(context.Background(), env(f), req, cb, b.State); r.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("sorgu FAILED iken reddedilmeli: %+v", r)
	}
	f.Resp["/vpos/check-status"] = `{"result":{"payment_status":"PENDING"}}`
	if r := a.Complete3DS(context.Background(), env(f), req, cb, b.State); !r.Pending {
		t.Fatalf("beklemede bırakılmalı: %+v", r)
	}
}

func TestRefundAndSearch(t *testing.T) {
	f := &testkit.Fake{Resp: map[string]string{"/token": tokenResp, "/vpos/refund": `{"result":{"success":true}}`}}
	a := &Adapter{}
	fu := vpos.FollowUp{OrderID: "PG3", Refs: map[string]string{"id": "993", "externalId": "PG3"}}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: fu, Amount: 250}); !r.Approved() {
		t.Fatalf("iade: %+v", r)
	}
	if b := js(t, f.Last()); b["amount"] != 2.5 || b["externalId"] != "PG3" {
		t.Fatalf("iade isteği: %v", b)
	}
	for st, want := range map[string]vpos.SearchState{"COMPLETED": vpos.SearchApproved, "PARTIAL REFUND": vpos.SearchPartiallyRefunded, "PARTIAL_REFUND": vpos.SearchPartiallyRefunded,
		"CANCELLED": vpos.SearchCancelled, "FAILED": vpos.SearchDeclined, "NOTFOUND": vpos.SearchUnknown} {
		f.Resp["/vpos/check-status"] = `{"result":{"payment_status":"` + st + `"}}`
		if r := a.Search(context.Background(), env(f), &vpos.SearchRequest{FollowUp: fu}); r.State != want || r.Found != (st != "NOTFOUND") {
			t.Fatalf("%s: %+v", st, r)
		}
	}
}
