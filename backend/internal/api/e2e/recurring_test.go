package e2e

import (
	"context"
	"testing"
	"time"

	"paymentgateway/internal/api/payments"
)

func (h *harness) savedCard(ref string) string {
	h.t.Helper()
	code, c := h.do("POST", "/v1/cards", payments.SaveCardInput{Card: payments.CardInput{Number: "4242424242424242", ExpMonth: "12", ExpYear: "2040"}, CustomerRef: ref})
	if code != 201 {
		h.t.Fatalf("kart kaydedilemedi: %d %v", code, c)
	}
	return str(c, "id")
}

func (h *harness) makeDue(id string) {
	h.t.Helper()
	if _, err := h.db.Exec(context.Background(), `update recurring_payments set next_run_at = now() - interval '1 second' where id=$1`, id); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) runDue() int {
	h.t.Helper()
	n, err := h.recurring.RunDue(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return n
}

func TestRecurringChargesCyclesAndCompletes(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 1)
	cardID := h.savedCard("cus_r1")

	code, p := h.do("POST", "/v1/recurring", map[string]any{"cardId": cardID, "amount": 14900, "interval": "month", "maxRuns": 2, "description": "Pro üyelik"})
	if code != 201 || str(p, "status") != "active" || str(p, "customerRef") != "cus_r1" {
		t.Fatalf("plan oluşturulamadı: %d %v", code, p)
	}
	id := str(p, "id")
	start, _ := time.Parse(time.RFC3339Nano, str(p, "startAt"))

	if n := h.runDue(); n != 1 {
		t.Fatalf("1 vadeli plan bekleniyordu: %d", n)
	}
	_, g := h.do("GET", "/v1/recurring/"+id, nil)
	if str(g, "runCount") != "1" || str(g, "status") != "active" || str(g, "lastPaymentId") == "" {
		t.Fatalf("ilk dönem tahsil edilmeliydi: %v", g)
	}
	next, _ := time.Parse(time.RFC3339Nano, str(g, "nextRunAt"))
	if want := start.AddDate(0, 1, 0); next.Sub(want).Abs() > 72*time.Hour {
		t.Fatalf("sonraki tahsilat ~1 ay sonra olmalı: %v (başlangıç %v)", next, start)
	}
	_, pay := h.do("GET", "/v1/payments/"+str(g, "lastPaymentId"), nil)
	if str(pay, "status") != "captured" || str(pay, "amount") != "14900" || str(pay, "secure") != "false" || str(pay, "cardId") != cardID {
		t.Fatalf("tahsilat hatalı: %v", pay)
	}
	if n := h.runDue(); n != 0 {
		t.Fatalf("vadesi gelmemiş plan tahsil edilmemeli: %d", n)
	}

	// 2. dönem → maxRuns=2 ile tamamlanır
	h.makeDue(id)
	h.runDue()
	_, g = h.do("GET", "/v1/recurring/"+id, nil)
	if str(g, "runCount") != "2" || str(g, "status") != "completed" || g["nextRunAt"] != nil {
		t.Fatalf("plan tamamlanmalıydı: %v", g)
	}
	if runs, _ := g["runs"].([]any); len(runs) != 2 {
		t.Fatalf("2 deneme kaydı bekleniyordu: %v", g["runs"])
	}
	if code, _ := h.do("POST", "/v1/recurring/"+id+"/resume", nil); code != 409 {
		t.Fatalf("tamamlanan plan sürdürülememeli: %d", code)
	}
}

func TestRecurringRetriesThenPastDue(t *testing.T) {
	h := setup(t)
	h.addAccount("Ret", "decline", 1)
	cardID := h.savedCard("cus_r2")
	_, p := h.do("POST", "/v1/recurring", map[string]any{"cardId": cardID, "amount": 5000, "interval": "week", "maxRetries": 1})
	id := str(p, "id")

	h.runDue()
	_, g := h.do("GET", "/v1/recurring/"+id, nil)
	next, _ := time.Parse(time.RFC3339Nano, str(g, "nextRunAt"))
	if str(g, "status") != "active" || str(g, "retryCount") != "1" || time.Until(next) < 23*time.Hour {
		t.Fatalf("ret sonrası 24 saat sonra tekrar denenmeli: %v", g)
	}
	h.makeDue(id)
	h.runDue()
	_, g = h.do("GET", "/v1/recurring/"+id, nil)
	if str(g, "status") != "past_due" || str(g, "runCount") != "0" || str(g, "lastError") == "" {
		t.Fatalf("deneme hakkı bitince past_due olmalı: %v", g)
	}
	var n int
	_ = h.db.QueryRow(context.Background(), `select count(distinct idempotency_key) from payments where metadata->>'recurringId'=$1`, id).Scan(&n)
	if n != 2 {
		t.Fatalf("her deneme ayrı ödeme olmalı: %d", n)
	}
	if h.runDue() != 0 {
		t.Fatal("past_due plan otomatik tahsil edilmemeli")
	}

	// Kart güncellenip sürdürülünce hemen tekrar denenir; banka yine reddeder.
	card2 := h.savedCard("cus_r2b")
	if code, u := h.do("PATCH", "/v1/recurring/"+id, map[string]any{"cardId": card2, "amount": 6000}); code != 200 || str(u, "cardId") != card2 || str(u, "amount") != "6000" {
		t.Fatalf("plan güncellenemedi: %d %v", code, u)
	}
	if code, r := h.do("POST", "/v1/recurring/"+id+"/resume", nil); code != 200 || str(r, "status") != "active" || str(r, "retryCount") != "0" {
		t.Fatalf("sürdürme: %d %v", code, r)
	}
	if h.runDue() != 1 {
		t.Fatal("sürdürülen gecikmiş plan hemen denenmeli")
	}
	// Duraklat / iptal
	if code, r := h.do("POST", "/v1/recurring/"+id+"/pause", nil); code != 200 || str(r, "status") != "paused" {
		t.Fatalf("duraklatma: %d %v", code, r)
	}
	h.makeDue(id)
	if h.runDue() != 0 {
		t.Fatal("duraklatılan plan tahsil edilmemeli")
	}
	if code, r := h.do("POST", "/v1/recurring/"+id+"/cancel", nil); code != 200 || str(r, "status") != "cancelled" {
		t.Fatalf("iptal: %d %v", code, r)
	}
}

func TestRecurringDeletedCardGoesPastDue(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 1)
	cardID := h.savedCard("cus_r3")
	_, p := h.do("POST", "/v1/recurring", map[string]any{"cardId": cardID, "amount": 1000, "interval": "day"})
	id := str(p, "id")
	if code, _ := h.do("DELETE", "/v1/cards/"+cardID, nil); code >= 300 {
		t.Fatalf("kart silinemedi: %d", code)
	}
	h.runDue()
	_, g := h.do("GET", "/v1/recurring/"+id, nil)
	if str(g, "status") != "past_due" {
		t.Fatalf("silinen kartla plan hemen past_due olmalı: %v", g)
	}
	// Doğrulamalar
	if code, _ := h.do("POST", "/v1/recurring", map[string]any{"cardId": cardID, "amount": 1000, "interval": "day"}); code != 422 {
		t.Fatalf("silinen kartla plan oluşturulamamalı: %d", code)
	}
	if code, _ := h.do("POST", "/v1/recurring", map[string]any{"cardId": h.savedCard("x"), "amount": 1000, "interval": "hour"}); code != 422 {
		t.Fatalf("geçersiz aralık 422 olmalı: %d", code)
	}
}
