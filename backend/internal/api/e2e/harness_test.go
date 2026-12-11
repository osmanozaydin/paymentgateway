// Package e2e, ödeme hattını gerçek PostgreSQL'e karşı uçtan uca sınar.
// Çalıştırmak için: PGW_TEST_DB=postgres://...  (yoksa testler atlanır). Her test kendi şemasında çalışır.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/api/billing"
	"paymentgateway/internal/api/bins"
	"paymentgateway/internal/api/checkout"
	"paymentgateway/internal/api/merchants"
	"paymentgateway/internal/api/payments"
	"paymentgateway/internal/api/recurring"
	"paymentgateway/internal/api/reports"
	"paymentgateway/internal/api/risk"
	"paymentgateway/internal/api/routing"
	"paymentgateway/internal/api/webhooks"
	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/kernel"
)

// ---------- Test sağlayıcısı: davranışı hesap kimlik bilgisindeki "behavior" alanıyla belirlenir ----------

type fakeProvider struct{}

var (
	fakeMu   sync.Mutex
	fakeSeen = map[string]string{} // orderID -> davranış (search için)
	fakeLog  []string              // çağrı sırası: "<behavior>:<op>:<orderID>"
)

func fakeReset() { fakeMu.Lock(); fakeSeen = map[string]string{}; fakeLog = nil; fakeMu.Unlock() }
func fakeCalls() []string {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return append([]string{}, fakeLog...)
}

func (fakeProvider) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "fake", Name: "Test Sağlayıcı", Group: vpos.GroupBank, Family: "fake", IssuerKey: "garanti", Description: "test",
		CredentialFields: []vpos.CredentialField{{Key: "behavior", Label: "Davranış", Required: true}, {Key: "secret", Label: "Sır", Secret: true}},
		Capabilities:     vpos.AllCapabilities, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY},
	}
}

func note(env *vpos.Env, op, order string) string {
	b := env.Creds["behavior"]
	fakeMu.Lock()
	fakeLog = append(fakeLog, b+":"+op+":"+order)
	fakeMu.Unlock()
	return b
}

func (fakeProvider) Sale(_ context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	op := "sale"
	if req.PartialCard != nil {
		if req.Card.Number != "" {
			return vpos.Failure(vpos.ErrConfig, "sigortada tam kart gönderilmemeli", "CFG", vpos.TxResult{})
		}
		op = "insurance:" + req.PartialCard.First8 + ":" + req.PartialCard.Last4 + ":" + req.PartialCard.IdentityNo
	}
	b := note(env, op, req.OrderID)
	fakeMu.Lock()
	fakeSeen[req.OrderID] = b
	fakeMu.Unlock()
	switch b {
	case "approve", "refund_decline":
		return vpos.Approved(vpos.TxResult{Code: "00", AuthCode: "AUTH1", RRN: "RRN" + req.OrderID, ProviderTxID: "TX1", Refs: map[string]string{"orderId": req.OrderID}, PointsUsed: pts(req)})
	case "decline":
		return vpos.Declined("Yetersiz bakiye", "51", vpos.TxResult{})
	case "soft_decline":
		return vpos.Declined("Kart bankasına ulaşılamıyor", "91", vpos.TxResult{})
	case "connect_fail":
		return vpos.FromError(&vpos.NetError{Host: "bank", Err: fmt.Errorf("dial tcp: refused"), Sent: false})
	case "ambiguous_notfound", "ambiguous_unknown", "ambiguous_approved":
		return vpos.FromError(&vpos.NetError{Host: "bank", Err: fmt.Errorf("timeout"), Sent: true})
	}
	return vpos.Failure(vpos.ErrConfig, "bilinmeyen davranış", "CFG", vpos.TxResult{})
}

func pts(req *vpos.PaymentRequest) int64 {
	if req.Points != nil {
		return req.Points.Amount
	}
	return 0
}

func (fakeProvider) Begin3DS(_ context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	b := note(env, "begin3ds", req.OrderID)
	fakeMu.Lock()
	fakeSeen[req.OrderID] = b
	fakeMu.Unlock()
	if b == "connect_fail" {
		return nil, vpos.FromError(&vpos.NetError{Host: "bank", Err: fmt.Errorf("dial"), Sent: false})
	}
	return &vpos.ThreeDSBegin{
		Init:  vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: "https://bank.example/3d", Method: "POST", Fields: map[string]string{"oid": req.OrderID, "cb": req.CallbackURL}},
		State:     map[string]string{"model": "3d_pay"},
		NeedsCard: b == "needs_card",
	}, nil
}

func (fakeProvider) Complete3DS(_ context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, _ map[string]string) *vpos.TxResult {
	note(env, "complete3ds", req.OrderID)
	if env.Creds["behavior"] == "needs_card" && req.Card.Number != "4242424242424242" {
		return vpos.Failure(vpos.ErrTechnical, "kart bilgisi iletilmedi", "NO_CARD", vpos.TxResult{})
	}
	if cb["mdStatus"] != "1" {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama başarısız", "MD_"+cb["mdStatus"], vpos.TxResult{})
	}
	return vpos.Approved(vpos.TxResult{Code: "00", AuthCode: "AUTH3D", RRN: "RRN3D" + req.OrderID, Refs: map[string]string{"orderId": req.OrderID}})
}

func (fakeProvider) PostAuth(_ context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	note(env, "postauth", req.OrderID)
	return vpos.Approved(vpos.TxResult{Code: "00", RRN: "CAP" + req.OrderID})
}
func (fakeProvider) Cancel(_ context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	note(env, "cancel", req.OrderID)
	return vpos.Approved(vpos.TxResult{Code: "00"})
}
func (fakeProvider) Refund(_ context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	note(env, "refund", req.OrderID)
	if env.Creds["behavior"] == "refund_decline" {
		return vpos.Declined("İade reddedildi", "05", vpos.TxResult{})
	}
	return vpos.Approved(vpos.TxResult{Code: "00", RRN: "REF" + req.OrderID})
}
func (fakeProvider) Search(_ context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	b := note(env, "search", req.OrderID)
	switch b {
	case "ambiguous_notfound":
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown}
	case "ambiguous_approved":
		return &vpos.SearchResult{Found: true, State: vpos.SearchApproved, AuthCode: "AUTHQ", RRN: "RRNQ"}
	case "ambiguous_unknown":
		return &vpos.SearchResult{ErrorKind: vpos.ErrTechnical, Message: "sorgu zaman aşımı"}
	}
	return &vpos.SearchResult{Found: true, State: vpos.SearchApproved}
}
func (fakeProvider) PointsInquiry(_ context.Context, env *vpos.Env, req *vpos.PointsInquiryRequest) *vpos.PointsInquiryResult {
	note(env, "pointsinquiry", req.OrderID)
	return &vpos.PointsInquiryResult{OK: true, Balances: []vpos.PointBalance{{Name: "BNS", Value: "12550", AmountMinor: 12550}}, TotalAmount: 12550}
}

func init() { vpos.Register(fakeProvider{}) }

// ---------- Harness ----------

type harness struct {
	t         *testing.T
	srv       *httptest.Server
	db        *dbx.DB
	merchants *merchants.Service
	billing   *billing.Service
	accounts  *accounts.Service
	routing   *routing.Service
	risk      *risk.Service
	reports   *reports.Module
	pay       *payments.Service
	recurring *recurring.Service
	checkout  *checkout.Module
	mid       string
	key       string // test modu API anahtarı
}

func setup(t *testing.T) *harness {
	t.Helper()
	base := os.Getenv("PGW_TEST_DB")
	if base == "" {
		t.Skip("PGW_TEST_DB tanımlı değil; entegrasyon testi atlandı")
	}
	fakeReset()
	ctx := context.Background()
	schema := fmt.Sprintf("t_%d", time.Now().UnixNano())
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `create schema `+schema); err != nil {
		t.Fatal(err)
	}
	admin.Close()
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	db, err := dbx.Open(ctx, base+sep+"pool_max_conns=1", 1)
	if err != nil {
		t.Fatal(err)
	}
	// Tek bağlantılı havuz: oturum düzeyinde search_path bu teste özel şemayı gösterir.
	if _, err := db.Exec(ctx, `set search_path to `+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		if a, err := pgxpool.New(ctx, base); err == nil {
			_, _ = a.Exec(ctx, `drop schema `+schema+` cascade`)
			a.Close()
		}
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	secret, err := cryptox.NewSecretBox("1:"+strings.Repeat("ab", 32), 1)
	if err != nil {
		t.Fatal(err)
	}
	auditMod := audit.NewModule(db, log)
	merchantsMod := merchants.NewModule(db, auditMod.Svc)
	billingMod := billing.NewModule(db, func(ctx context.Context, id string) (*billing.Party, error) {
		m, err := merchantsMod.Svc.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		return &billing.Party{Name: m.Name, LegalName: m.LegalName, TaxOffice: m.TaxOffice, TaxNumber: m.TaxNumber, Email: m.Email}, nil
	}, billing.Company{Title: "Test Sağlayıcı A.Ş."}, auditMod.Svc)
	accountsMod := accounts.NewModule(db, secret, auditMod.Svc)
	binsMod := bins.NewModule(db, log, auditMod.Svc)
	routingMod := routing.NewModule(db, accountsMod.Svc, binsMod.Index, auditMod.Svc)
	riskMod := risk.NewModule(db, auditMod.Svc)
	billingMod.Collect = true // testler cloud sürümünü doğrular
	whSvc := webhooks.NewService(db, secret, log, true)
	webhooksMod := webhooks.NewModule(whSvc, auditMod.Svc)
	router := httpx.NewRouter(log)
	router.Use(httpx.RequestID(0), httpx.Recover(log))

	srv := httptest.NewUnstartedServer(router)
	srv.Start()
	t.Cleanup(srv.Close)

	paySvc := payments.NewService(payments.Config{DB: db, Router: routingMod.Svc, Accounts: accountsMod.Svc, Bins: binsMod.Index, Events: whSvc, Quota: billingMod.Svc, Risk: riskMod.Svc, Log: log, Secret: secret, PublicURL: srv.URL})
	routingMod.Svc.SetStats(payments.NewRepo(db))
	paymentsMod := payments.NewModule(paySvc, auditMod.Svc)
	checkoutMod := checkout.NewModule(db, paySvc, paymentsMod, binsMod.Index, routingMod.Svc, merchantsMod.Svc, log, srv.URL)
	reportsMod := reports.NewModule(db)
	recurringMod := recurring.NewModule(db, paySvc, whSvc, log, auditMod.Svc)
	auth := &authn.Authenticator{Keys: merchantsMod.Svc, Tenants: merchantsMod.Svc, Log: log}
	for _, m := range []interface{ SetAuthenticator(*authn.Authenticator) }{merchantsMod, billingMod, accountsMod, binsMod, routingMod, riskMod, webhooksMod, paymentsMod, checkoutMod, reportsMod, recurringMod} {
		m.SetAuthenticator(auth)
	}
	mods := []kernel.Module{auditMod, merchantsMod, billingMod, accountsMod, binsMod, routingMod, riskMod, webhooksMod, paymentsMod, checkoutMod, reportsMod, recurringMod}
	for _, m := range mods {
		if mp, ok := m.(kernel.MigrationsProvider); ok {
			if err := dbx.Migrate(ctx, db, log, m.Name(), mp.Migrations()); err != nil {
				t.Fatalf("migrasyon %s: %v", m.Name(), err)
			}
		}
	}
	if err := binsMod.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for _, m := range mods {
		if rp, ok := m.(kernel.RouteProvider); ok {
			rp.Routes(router)
		}
	}

	h := &harness{t: t, srv: srv, db: db, merchants: merchantsMod.Svc, billing: billingMod.Svc, accounts: accountsMod.Svc, routing: routingMod.Svc, risk: riskMod.Svc, reports: reportsMod, pay: paySvc, recurring: recurringMod.Svc, checkout: checkoutMod}
	h.mid, err = merchantsMod.Svc.ResolveMerchant(ctx, &authn.Principal{TenantID: "ten_test", TenantName: "Acme Ltd"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := merchantsMod.Svc.SetStatus(ctx, h.mid, merchants.StatusActive, true); err != nil {
		t.Fatal(err)
	}
	k, err := merchantsMod.Svc.CreateKey(ctx, h.mid, "test", merchants.CreateKeyInput{Name: "e2e", Mode: "test"})
	if err != nil {
		t.Fatal(err)
	}
	h.key = k.Secret
	return h
}

// addAccount test sağlayıcısıyla hesap ve (varsa) komisyon tablosu ekler.
func (h *harness) addAccount(name, behavior string, priority int, rates ...accounts.Rate) string {
	h.t.Helper()
	ctx := context.Background()
	v, err := h.accounts.Create(ctx, h.mid, accounts.CreateInput{
		ProviderCode: "fake", Name: name, Environment: "test", Credentials: map[string]string{"behavior": behavior, "secret": "s3cr3t"},
		Priority: &priority, SecureMode: "optional",
	})
	if err != nil {
		h.t.Fatalf("hesap oluşturulamadı: %v", err)
	}
	if len(rates) > 0 {
		if _, err := h.accounts.ReplaceRates(ctx, h.mid, v.ID, rates); err != nil {
			h.t.Fatalf("komisyon yazılamadı: %v", err)
		}
	}
	return v.ID
}

func (h *harness) do(method, path string, body any, headers ...string) (int, map[string]any) {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	req.Header.Set("Authorization", "Bearer "+h.key)
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	raw, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

func noRedirect() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// countCalls test sağlayıcısına yapılan belirli türdeki çağrıları sayar.
func countCalls(op string) int {
	n := 0
	for _, c := range fakeCalls() {
		if strings.Contains(c, ":"+op+":") {
			n++
		}
	}
	return n
}

func card() map[string]any {
	y := time.Now().Year() + 2
	return map[string]any{"number": "4242424242424242", "expMonth": "12", "expYear": fmt.Sprint(y), "cvv": "123", "holder": "TEST KULLANICI"}
}

func str(m map[string]any, path ...string) string {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = mm[p]
	}
	if s, ok := cur.(string); ok {
		return s
	}
	return fmt.Sprint(cur)
}
