package e2e

import (
	"context"
	"strings"
	"testing"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/billing"
	"paymentgateway/internal/api/merchants"
)

func i64(n int64) *int64 { return &n }

// liveSetup canlı API anahtarı ve canlı test hesabı hazırlar; varsayılan paketin günlük sınırını 2'ye indirir.
func liveSetup(t *testing.T) (*harness, string) {
	h := setup(t)
	ctx := context.Background()
	prio := 10
	if _, err := h.accounts.Create(ctx, h.mid, accounts.CreateInput{ProviderCode: "fake", Name: "Canlı POS", Environment: "live",
		Credentials: map[string]string{"behavior": "approve", "secret": "s"}, Priority: &prio, SecureMode: "optional"}); err != nil {
		t.Fatalf("canlı hesap: %v", err)
	}
	k, err := h.merchants.CreateKey(ctx, h.mid, "test", merchants.CreateKeyInput{Name: "live", Mode: "live"})
	if err != nil {
		t.Fatalf("canlı anahtar: %v", err)
	}
	if _, err := h.billing.UpdatePlan(ctx, "free", billing.PlanInput{Name: "Ücretsiz", DailyLimit: i64(2), Active: true, IsDefault: true, SortOrder: 10}); err != nil {
		t.Fatalf("paket güncellenemedi: %v", err)
	}
	return h, k.Secret
}

func TestDailyLimitBlocksLivePaymentsOnly(t *testing.T) {
	h, live := liveSetup(t)
	h.addAccount("Test POS", "approve", 10)
	auth := func() []string { return []string{"Authorization", "Bearer " + live} }

	for i := 0; i < 2; i++ {
		if code, p := h.do("POST", "/v1/payments", nonSecure(1000, nil), append(auth(), "Idempotency-Key", "k"+string(rune('a'+i)))...); code != 201 {
			t.Fatalf("%d. canlı ödeme kabul edilmeliydi: %d %v", i+1, code, p)
		}
	}
	code, p := h.do("POST", "/v1/payments", nonSecure(1000, nil), auth()...)
	if code != 429 || str(p, "error", "code") != "daily_limit_exceeded" {
		t.Fatalf("3. canlı ödeme günlük sınıra takılmalıydı: %d %v", code, p)
	}
	// Aynı Idempotency-Key ile tekrar gönderim yeni işlem sayılmaz, mevcut ödeme döner.
	if code, p := h.do("POST", "/v1/payments", nonSecure(1000, nil), append(auth(), "Idempotency-Key", "ka")...); code != 201 {
		t.Fatalf("tekrar gönderim sınıra takılmamalı: %d %v", code, p)
	}
	// Test modu sınırsızdır.
	if code, p := h.do("POST", "/v1/payments", nonSecure(1000, nil)); code != 201 {
		t.Fatalf("test modu sınırdan etkilenmemeli: %d %v", code, p)
	}
}

func TestSubscribeRequiresAgreementAndCompanyInfo(t *testing.T) {
	h, live := liveSetup(t)
	ctx := context.Background()
	act := billing.Actor{By: "owner@acme.test", IP: "203.0.113.5", UserAgent: "e2e"}

	if _, err := h.billing.Subscribe(ctx, h.mid, billing.SubscribeInput{PlanCode: "enterprise", AgreementVersion: billing.AgreementVersion}, act); err == nil {
		t.Fatal("sözleşme onayı olmadan abonelik olmamalı")
	}
	if _, err := h.billing.Subscribe(ctx, h.mid, billing.SubscribeInput{PlanCode: "enterprise", AcceptAgreement: true, AgreementVersion: "eski"}, act); err == nil {
		t.Fatal("eski sözleşme sürümüyle onay kabul edilmemeli")
	}
	if _, err := h.billing.Subscribe(ctx, h.mid, billing.SubscribeInput{PlanCode: "enterprise", AcceptAgreement: true, AgreementVersion: billing.AgreementVersion}, act); err == nil ||
		!strings.Contains(err.Error(), "validation_failed") {
		t.Fatalf("ücretli paket için firma bilgileri zorunlu olmalı: %v", err)
	}
	legal, office, tax := "Acme Ticaret Ltd. Şti.", "Kadıköy", "1234567890"
	if _, err := h.merchants.UpdateProfile(ctx, h.mid, merchants.ProfileUpdate{LegalName: &legal, TaxOffice: &office, TaxNumber: &tax}); err != nil {
		t.Fatal(err)
	}
	res, err := h.billing.Subscribe(ctx, h.mid, billing.SubscribeInput{PlanCode: "enterprise", AcceptAgreement: true, AgreementVersion: billing.AgreementVersion}, act)
	if err != nil || res.Status != "active" {
		t.Fatalf("abonelik başarısız (otomatik tahsilat kapalıyken hemen uygulanmalı): %v %+v", err, res)
	}
	sub := res.Subscription
	if sub.PlanCode != "enterprise" || sub.PriceMonthly != 750000 || sub.AcceptedAt == nil || sub.AcceptedIP != "203.0.113.5" || sub.AgreementHash == "" {
		t.Fatalf("abonelik kaydı eksik: %+v", sub)
	}
	changes, _ := h.billing.Changes(ctx, h.mid)
	if len(changes) != 1 {
		t.Fatalf("1 değişiklik kaydı bekleniyordu: %v", changes)
	}
	c, err := h.billing.Change(ctx, h.mid, changes[0].ID)
	if err != nil || !strings.Contains(c.AgreementText, "Acme Ticaret Ltd. Şti.") || !strings.Contains(c.AgreementText, "Kurumsal") || !strings.Contains(c.AgreementText, "7.500,00 TL") {
		t.Fatalf("onaylanan sözleşme metni saklanmalı: %v", err)
	}

	// Sınırsız pakette sınır yok.
	for i := 0; i < 4; i++ {
		if code, p := h.do("POST", "/v1/payments", nonSecure(1000, nil), "Authorization", "Bearer "+live); code != 201 {
			t.Fatalf("sınırsız pakette ödeme reddedilmemeli: %d %v", code, p)
		}
	}
	if _, err := h.billing.Subscribe(ctx, h.mid, billing.SubscribeInput{PlanCode: "enterprise", AcceptAgreement: true, AgreementVersion: billing.AgreementVersion}, act); err == nil {
		t.Fatal("aynı pakete yeniden abonelik reddedilmeli")
	}
}

func TestPlanManagement(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	// Yönetici gizli, sınırsız özel paket oluşturup atayabilir.
	p, err := h.billing.CreatePlan(ctx, billing.PlanInput{Code: "ozel-acme", Name: "Acme Özel", PriceMonthly: 1_000_000, Active: false})
	if err != nil || !p.Unlimited() {
		t.Fatalf("sınırsız özel paket oluşturulamadı: %v %+v", err, p)
	}
	if _, err := h.billing.CreatePlan(ctx, billing.PlanInput{Code: "ozel-acme", Name: "Kopya", Active: true}); err == nil {
		t.Fatal("aynı kodla ikinci paket olmamalı")
	}
	code, list := h.do("GET", "/v1/catalog/plans", nil)
	if code != 200 || strings.Contains(str(list, "data"), "ozel-acme") || !strings.Contains(str(list, "data"), "enterprise") {
		t.Fatalf("pasif paket sitede görünmemeli: %d %v", code, list)
	}
	if _, err := h.billing.Subscribe(ctx, h.mid, billing.SubscribeInput{PlanCode: "ozel-acme", AcceptAgreement: true, AgreementVersion: billing.AgreementVersion}, billing.Actor{}); err == nil {
		t.Fatal("üye işyeri pasif pakete kendisi geçememeli")
	}
	if _, err := h.billing.Assign(ctx, h.mid, billing.AssignInput{PlanCode: "ozel-acme", Note: "sözleşme ıslak imzalı"}, billing.Actor{By: "admin@pgw"}); err != nil {
		t.Fatalf("yönetici ataması başarısız: %v", err)
	}
	if err := h.billing.DeletePlan(ctx, "ozel-acme"); err == nil {
		t.Fatal("abonesi olan paket silinmemeli")
	}
	if err := h.billing.DeletePlan(ctx, "free"); err == nil {
		t.Fatal("varsayılan paket silinmemeli")
	}
	// Varsayılanı başka pakete taşıma tek varsayılan bırakır.
	if _, err := h.billing.UpdatePlan(ctx, "start", billing.PlanInput{Name: "Başlangıç", PriceMonthly: 150000, DailyLimit: i64(100), Active: true, IsDefault: true, SortOrder: 20}); err != nil {
		t.Fatal(err)
	}
	all, _ := h.billing.AdminPlans(ctx)
	defaults := 0
	for _, p := range all {
		if p.IsDefault {
			defaults++
		}
	}
	if defaults != 1 {
		t.Fatalf("tek varsayılan paket bekleniyordu: %d", defaults)
	}
	code, ag := h.do("GET", "/v1/catalog/agreements/subscription", nil)
	if code != 200 || !strings.Contains(str(ag, "text"), "Test Sağlayıcı A.Ş.") {
		t.Fatalf("genel sözleşme metni: %d %v", code, ag)
	}
}
