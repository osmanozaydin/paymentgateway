package e2e

import (
	"context"
	"testing"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/risk"
	"paymentgateway/internal/api/routing"
)

func TestRiskBlockStopsPaymentBeforeProvider(t *testing.T) {
	h := setup(t)
	h.addAccount("Ana POS", "approve", 10)
	if _, err := h.risk.Create(context.Background(), h.mid, risk.RuleInput{Name: "Şüpheli BIN", Action: risk.ActionBlock, Conditions: risk.Conditions{BINs: []string{"424242"}}}); err != nil {
		t.Fatal(err)
	}
	before := len(fakeCalls())
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if str(p, "status") != "failed" || str(p, "error", "code") != "RISK_BLOCKED" {
		t.Fatalf("risk engeli bekleniyordu: %d %v", code, p)
	}
	if len(fakeCalls()) != before {
		t.Fatal("engellenen ödeme sağlayıcıya gitmemeli")
	}
	rules, _ := h.risk.List(context.Background(), h.mid)
	if len(rules) != 1 || rules[0].Hits != 1 {
		t.Fatalf("kural isabet sayısı artmalı: %+v", rules)
	}
}

func TestRiskVelocityAndRequire3DS(t *testing.T) {
	h := setup(t)
	h.addAccount("Ana POS", "approve", 10)
	ctx := context.Background()
	if _, err := h.risk.Create(ctx, h.mid, risk.RuleInput{Name: "Kart başına saatte 2", Priority: ptr(1), Action: risk.ActionBlock,
		Velocity: &risk.Velocity{Key: "card", Max: 2, WindowMinutes: 60}}); err != nil {
		t.Fatal(err)
	}
	min := int64(50000)
	if _, err := h.risk.Create(ctx, h.mid, risk.RuleInput{Name: "500 TL üstü 3D", Priority: ptr(5), Action: risk.ActionRequire3DS,
		Conditions: risk.Conditions{MinAmount: &min}}); err != nil {
		t.Fatal(err)
	}
	// 1) Büyük tutar, secure=false istense de 3D'ye zorlanır.
	if code, p := h.do("POST", "/v1/payments", nonSecure(60000, nil)); str(p, "status") != "requires_action" {
		t.Fatalf("3D zorunlu olmalıydı: %d %v", code, p)
	}
	// 2) Küçük tutar normal tahsil edilir.
	if code, p := h.do("POST", "/v1/payments", nonSecure(1000, nil)); str(p, "status") != "captured" {
		t.Fatalf("küçük tutar tahsil edilmeliydi: %d %v", code, p)
	}
	// 3) Aynı kartla üçüncü deneme hız sınırına takılır.
	if code, p := h.do("POST", "/v1/payments", nonSecure(1000, nil)); str(p, "error", "code") != "RISK_BLOCKED" {
		t.Fatalf("hız sınırı engellemeliydi: %d %v", code, p)
	}
}

func TestSuccessRateRoutingUsesHistory(t *testing.T) {
	h := setup(t)
	bad := h.addAccount("Sık reddeden", "decline", 10)
	good := h.addAccount("Sağlam", "approve", 20)
	_ = bad
	// Geçmiş: reddeden hesaba 5 deneme (hepsi red) — öncelik sırası ilk onu seçer.
	for i := 0; i < 5; i++ {
		h.do("POST", "/v1/payments", nonSecure(1000, nil))
	}
	if _, err := h.routing.Create(context.Background(), h.mid, routing.RuleInput{Name: "Başarı oranı", Steps: []routing.Step{{Type: "success_rate"}}}); err != nil {
		t.Fatal(err)
	}
	code, p := h.do("POST", "/v1/payments", nonSecure(1000, nil))
	if str(p, "status") != "captured" || str(p, "provider", "accountId") != good {
		t.Fatalf("başarı oranı yüksek hesap seçilmeliydi: %d %v", code, p)
	}
	_ = accounts.Rate{}
}

func ptr(i int) *int { return &i }
