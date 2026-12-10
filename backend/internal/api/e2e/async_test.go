package e2e

import (
	"context"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/vpos"
)

// fakeAsync: tahsilatı 3D sırasında kendisi tamamlayan (PayTR/Tosla benzeri) sağlayıcı. Tarayıcı dönüşü sonucu kesinleştirmez;
// sonuç imzalı bildirimle ya da sorguyla gelir.
type fakeAsync struct{}

var asyncPaid sync.Map // orderID -> tutar (kuruş)

func (fakeAsync) Definition() vpos.Definition {
	return vpos.Definition{Code: "fakeasync", Name: "Async Test", Group: vpos.GroupPSP, Family: "fakeasync", Description: "test",
		CredentialFields: []vpos.CredentialField{{Key: "secret", Label: "Sır", Required: true, Secret: true}},
		Capabilities:     []vpos.Capability{vpos.CapSale3D, vpos.CapSearch}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY}}
}
func (fakeAsync) ConfirmsAsync() bool { return true }
func (fakeAsync) Begin3DS(_ context.Context, _ *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: "https://psp.example/pay", Method: "POST",
		Fields: map[string]string{"oid": req.OrderID, "cb": req.CallbackURL}}, State: map[string]string{}}, nil
}
func (fakeAsync) Complete3DS(context.Context, *vpos.Env, *vpos.ThreeDSRequest, map[string]string, map[string]string) *vpos.TxResult {
	return &vpos.TxResult{Status: vpos.StatusPending, Pending: true, Code: "VERIFYING", Message: "bekleniyor"}
}
func (fakeAsync) Search(_ context.Context, _ *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	if v, ok := asyncPaid.Load(req.OrderID); ok {
		return &vpos.SearchResult{Found: true, State: vpos.SearchApproved, Amount: v.(int64), AuthCode: "ASYNC"}
	}
	return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown}
}
func (fakeAsync) NotifyOrderID(form map[string]string) string { return form["oid"] }
func (fakeAsync) NotifyReply() string                         { return "OK" }
func (fakeAsync) VerifyNotify(env *vpos.Env, form map[string]string) (*vpos.NotifyResult, bool) {
	if form["sig"] != env.Creds["secret"] {
		return nil, false
	}
	amt, _ := strconv.ParseInt(form["amount"], 10, 64)
	return &vpos.NotifyResult{OrderID: form["oid"], Approved: form["status"] == "success", Amount: amt, Code: form["code"]}, true
}

func init() { vpos.Register(fakeAsync{}) }

func (h *harness) addAsyncAccount() {
	h.t.Helper()
	prio := 5
	if _, err := h.accounts.Create(context.Background(), h.mid, accounts.CreateInput{ProviderCode: "fakeasync", Name: "Async", Environment: "test",
		Credentials: map[string]string{"secret": "s3cr3t"}, Priority: &prio, SecureMode: "optional"}); err != nil {
		h.t.Fatalf("async hesap: %v", err)
	}
}

func (h *harness) status(id string) string {
	h.t.Helper()
	_, d := h.do("GET", "/v1/payments/"+id, nil)
	return str(d, "status")
}

func TestAsyncProviderPendingThenNotify(t *testing.T) {
	h := setup(t)
	h.addAsyncAccount()
	code, p := h.do("POST", "/v1/payments", map[string]any{"amount": 4200, "card": card()})
	if code != 201 || str(p, "status") != "requires_action" {
		t.Fatalf("requires_action bekleniyordu: %d %v", code, p)
	}
	id := str(p, "id")
	fields := p["nextAction"].(map[string]any)["fields"].(map[string]any)
	oid, cb := fields["oid"].(string), fields["cb"].(string)
	// Tarayıcı dönüşü sonucu kesinleştirmez: ödeme reddedilmez, "pending" kalır.
	res, err := noRedirect().PostForm(cb, url.Values{"r": {"ok"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if s := h.status(id); s != "pending" {
		t.Fatalf("pending bekleniyordu: %s", s)
	}
	notify := func(v url.Values) (int, string) {
		r, err := noRedirect().PostForm(h.srv.URL+"/v1/notify/fakeasync", v)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if c, _ := notify(url.Values{"oid": {oid}, "sig": {"yanlis"}, "status": {"success"}, "amount": {"4200"}}); c != 400 {
		t.Fatalf("geçersiz imzalı bildirim 400 olmalı: %d", c)
	}
	if s := h.status(id); s != "pending" {
		t.Fatalf("geçersiz bildirim durumu değiştirmemeli: %s", s)
	}
	if c, body := notify(url.Values{"oid": {oid}, "sig": {"s3cr3t"}, "status": {"success"}, "amount": {"4200"}}); c != 200 || body != "OK" {
		t.Fatalf("geçerli bildirim OK dönmeli: %d %q", c, body)
	}
	if s := h.status(id); s != "captured" {
		t.Fatalf("bildirimle captured bekleniyordu: %s", s)
	}
	// Tekrar gelen bildirim idempotent
	if c, body := notify(url.Values{"oid": {oid}, "sig": {"s3cr3t"}, "status": {"failed"}}); c != 200 || body != "OK" || h.status(id) != "captured" {
		t.Fatalf("kesinleşmiş ödemeye gelen bildirim durumu değiştirmemeli: %d %q %s", c, body, h.status(id))
	}
	if c, _ := notify(url.Values{"oid": {"YOKBOYLE"}, "sig": {"s3cr3t"}}); c != 404 {
		t.Fatalf("bilinmeyen sipariş 404 olmalı: %d", c)
	}
}

func TestAsyncProviderAbandoned3DIsReconciledNotExpired(t *testing.T) {
	h := setup(t)
	h.addAsyncAccount()
	_, p := h.do("POST", "/v1/payments", map[string]any{"amount": 7700, "card": card()})
	id := str(p, "id")
	oid := p["nextAction"].(map[string]any)["fields"].(map[string]any)["oid"].(string)
	// Müşteri dönmedi ama tahsilat sağlayıcıda tamamlandı; 1 saat geçti.
	asyncPaid.Store(oid, int64(7700))
	if _, err := h.db.Exec(context.Background(), `update payments set updated_at = now() - interval '1 hour' where id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pay.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := h.status(id); s != "pending" {
		t.Fatalf("zaman aşımına uğratılmamalı, sorgu için pending'e alınmalı: %s", s)
	}
	if _, err := h.db.Exec(context.Background(), `update payments set updated_at = now() - interval '5 minutes' where id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pay.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := h.status(id); s != "captured" {
		t.Fatalf("sorgu ile captured bekleniyordu: %s", s)
	}
	// Normal (senkron) sağlayıcıda terk edilen 3D ise yine zaman aşımına uğrar.
	syncAcc := h.addAccount("3D POS", "approve", 1)
	_, p2 := h.do("POST", "/v1/payments", map[string]any{"amount": 1000, "card": card(), "accountId": syncAcc})
	if !strings.HasPrefix(str(p2, "status"), "requires_action") {
		t.Fatalf("requires_action bekleniyordu: %v", p2)
	}
	if _, err := h.db.Exec(context.Background(), `update payments set updated_at = now() - interval '1 hour' where id=$1`, str(p2, "id")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pay.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := h.status(str(p2, "id")); s != "failed" {
		t.Fatalf("senkron sağlayıcıda terk edilen 3D failed olmalı: %s", s)
	}
}
