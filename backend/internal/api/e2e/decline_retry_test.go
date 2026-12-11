package e2e

import (
	"context"
	"strings"
	"testing"

	"paymentgateway/internal/api/routing"
)

func calledBehaviors() []string {
	var out []string
	for _, c := range fakeCalls() {
		out = append(out, strings.SplitN(c, ":", 2)[0])
	}
	return out
}

func TestSoftDeclineRetriedOnNextPOS(t *testing.T) {
	h := setup(t)
	h.addAccount("Erişilemeyen banka", "soft_decline", 10)
	h.addAccount("Yedek", "approve", 20)
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 201 || str(p, "status") != "captured" {
		t.Fatalf("geçici red sonrası yedek POS'ta onay bekleniyordu: %d %v", code, p)
	}
	_, d := h.do("GET", "/v1/payments/"+str(p, "id"), nil)
	att := d["attempts"].([]any)
	if len(att) != 2 || str(att[0].(map[string]any), "status") != "declined" || str(att[0].(map[string]any), "code") != "91" {
		t.Fatalf("ilk deneme 91 ile reddedilmiş görünmeli: %v", att)
	}
}

func TestSoftDeclineRetriedOnlyOnce(t *testing.T) {
	h := setup(t)
	h.addAccount("A", "soft_decline", 10)
	h.addAccount("B", "soft_decline", 20)
	h.addAccount("C", "approve", 30)
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 402 || str(p, "status") != "declined" || str(p, "error", "code") != "91" {
		t.Fatalf("ikinci geçici redde durulmalı: %d %v", code, p)
	}
	if got := calledBehaviors(); len(got) != 2 {
		t.Fatalf("en fazla 1 yeniden deneme (2 çağrı) bekleniyordu: %v", got)
	}
}

func TestSoftDeclineThenTechnicalFailureEndsDeclined(t *testing.T) {
	h := setup(t)
	h.addAccount("A", "soft_decline", 10)
	h.addAccount("B", "connect_fail", 20)
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 402 || str(p, "status") != "declined" || str(p, "error", "code") != "91" {
		t.Fatalf("yedek POS'a ulaşılamazsa ödeme ilk redle sonuçlanmalı: %d %v", code, p)
	}
	if str(p, "provider", "accountId") == "" {
		t.Fatalf("reddeden hesap ödemeye bağlanmalı: %v", p)
	}
}

func TestSoftDeclineRetryCanBeDisabledPerRule(t *testing.T) {
	h := setup(t)
	h.addAccount("A", "soft_decline", 10)
	h.addAccount("B", "approve", 20)
	off := false
	if _, err := h.routing.Create(context.Background(), h.mid, routing.RuleInput{Name: "Yeniden deneme kapalı", Steps: []routing.Step{{Type: "priority"}},
		Failover: &routing.Failover{Enabled: true, MaxAttempts: 3, RetryDeclines: &off}}); err != nil {
		t.Fatal(err)
	}
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 402 || str(p, "error", "code") != "91" {
		t.Fatalf("kural kapalıyken yeniden denenmemeli: %d %v", code, p)
	}
	if got := calledBehaviors(); len(got) != 1 {
		t.Fatalf("tek çağrı bekleniyordu: %v", got)
	}
}
