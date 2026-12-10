package e2e

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/api/billing"
	"paymentgateway/internal/api/merchants"
)

// payCheckout barındırılan ödeme sayfasında kartla (3D) öder.
func (h *harness) payCheckout(checkoutURL string) {
	h.t.Helper()
	i := strings.Index(checkoutURL, "/c/")
	if i < 0 {
		h.t.Fatalf("ödeme sayfası adresi hatalı: %q", checkoutURL)
	}
	code, r := h.do("POST", checkoutURL[i:]+"/pay", map[string]any{"card": card()})
	if code != 200 || str(r, "status") != "requires_action" {
		h.t.Fatalf("ödeme sayfası 3D başlatmalıydı: %d %v", code, r)
	}
	cb := r["nextAction"].(map[string]any)["fields"].(map[string]any)["cb"].(string)
	res, err := noRedirect().PostForm(cb, url.Values{"mdStatus": {"1"}})
	if err != nil {
		h.t.Fatal(err)
	}
	_ = res.Body.Close()
}

func TestPlatformSubscriptionCollection(t *testing.T) {
	h := setup(t)
	h.addAccount("Platform POS", "approve", 1) // h.mid platformun kendi tahsilat hesabı
	ctx := context.Background()

	sub, err := h.merchants.ResolveMerchant(ctx, &authn.Principal{TenantID: "ten_beta", TenantName: "Beta"})
	if err != nil {
		t.Fatal(err)
	}
	legal, office, tax := "Beta Ticaret A.Ş.", "Beşiktaş", "9876543210"
	if _, err := h.merchants.UpdateProfile(ctx, sub, merchants.ProfileUpdate{LegalName: &legal, TaxOffice: &office, TaxNumber: &tax}); err != nil {
		t.Fatal(err)
	}
	h.billing.SetGateway(&billing.Gateway{Pay: h.pay, Checkout: h.checkout, MerchantID: h.mid, Mode: "test", PanelURL: "http://panel.test"})
	act := billing.Actor{By: "owner@beta.test", IP: "203.0.113.9"}
	subscribe := func(code string) *billing.SubscribeResult {
		t.Helper()
		res, err := h.billing.Subscribe(ctx, sub, billing.SubscribeInput{PlanCode: code, AcceptAgreement: true, AgreementVersion: billing.AgreementVersion}, act)
		if err != nil {
			t.Fatalf("%s aboneliği: %v", code, err)
		}
		return res
	}
	state := func() (*billing.Subscription, string, *billing.BillingState) {
		t.Helper()
		s, _, _ := h.billing.Current(ctx, sub)
		st, err := h.billing.Billing(ctx, sub, s)
		if err != nil {
			t.Fatal(err)
		}
		s, p, _ := h.billing.Current(ctx, sub)
		return s, p.Code, st
	}
	periodPast := func() {
		t.Helper()
		if _, err := h.db.Exec(ctx, `update subscriptions set current_period_end = now() - interval '1 minute', next_retry_at = null where merchant_id=$1`, sub); err != nil {
			t.Fatal(err)
		}
	}

	// 1) Ücretli pakete ilk geçiş: ödeme sayfası (KDV dahil tutar), ödeme onaylanana dek paket değişmez.
	res := subscribe("start")
	if res.Status != "payment_required" || res.CheckoutURL == "" || res.Invoice.Total != 180000 || res.Invoice.VAT != 30000 || res.Invoice.Kind != "new" {
		t.Fatalf("ödeme gerekmeliydi (1.500 + %%20 KDV = 1.800 TL): %+v", res)
	}
	if _, code, _ := state(); code != "free" {
		t.Fatalf("ödeme öncesi paket değişmemeli: %s", code)
	}
	h.payCheckout(res.CheckoutURL)
	s, code, st := state()
	if code != "start" || s.Status != "active" || s.CurrentPeriodEnd == nil || s.CardID == nil {
		t.Fatalf("ödeme sonrası paket ve dönem başlamalı, kart kaydedilmeli: %s %+v", code, s)
	}
	if d := time.Until(*s.CurrentPeriodEnd); d < 27*24*time.Hour || d > 32*24*time.Hour {
		t.Fatalf("dönem ~1 ay olmalı: %v", d)
	}
	if st.Card == nil || st.Card.Last4 != "4242" || len(st.Invoices) != 1 || st.Invoices[0].Status != "paid" || st.Invoices[0].PaymentID == nil {
		t.Fatalf("tahsilat özeti hatalı: %+v", st)
	}
	changes, _ := h.billing.Changes(ctx, sub)
	if len(changes) != 1 || changes[0].PlanCode != "start" || !strings.Contains(changes[0].Note, res.Invoice.ID) {
		t.Fatalf("sözleşme onayı ödeme sonrası kayda geçmeli: %+v", changes)
	}
	periodEnd := *s.CurrentPeriodEnd

	// 2) Yükseltme: kalan gün oranında fark kayıtlı karttan hemen çekilir, dönem korunur.
	res = subscribe("business")
	if res.Status != "active" || res.Invoice == nil || res.Invoice.Kind != "upgrade" || res.Invoice.Status != "paid" {
		t.Fatalf("yükseltme kayıtlı karttan tahsil edilmeliydi: %+v", res)
	}
	if res.Invoice.Subtotal < 95000 || res.Invoice.Subtotal > 100000 {
		t.Fatalf("fark ~1.000 TL olmalı: %d", res.Invoice.Subtotal)
	}
	s, code, _ = state()
	if code != "business" || s.PriceMonthly != 250000 || !s.CurrentPeriodEnd.Equal(periodEnd) {
		t.Fatalf("yükseltmede dönem korunmalı: %s %+v", code, s)
	}

	// 3) Düşürme: ödeme yok, sınır hemen; yeni ücret sonraki dönemde.
	res = subscribe("start")
	if res.Status != "active" || res.Invoice != nil {
		t.Fatalf("düşürme ödemesiz uygulanmalı: %+v", res)
	}
	if s, code, _ = state(); code != "start" || s.PriceMonthly != 150000 || !s.CurrentPeriodEnd.Equal(periodEnd) {
		t.Fatalf("düşürme: %s %+v", code, s)
	}

	// 4) Dönem sonu: kayıtlı karttan yenilenir.
	periodPast()
	if n, err := h.billing.RunCollection(ctx); err != nil || n != 1 {
		t.Fatalf("1 yenileme bekleniyordu: %d %v", n, err)
	}
	s, _, st = state()
	if s.Status != "active" || !s.CurrentPeriodEnd.After(time.Now().Add(27*24*time.Hour)) || st.Invoices[0].Kind != "renewal" || st.Invoices[0].Status != "paid" || st.Invoices[0].Total != 180000 {
		t.Fatalf("yenileme tahsil edilmeliydi: %+v / %+v", s, st.Invoices[0])
	}

	// 5) Kart kullanılamazsa gecikmeye düşer; müşteri ödeme sayfasından öder, yeni kart kaydedilir.
	if _, err := h.db.Exec(ctx, `update cards set status='deleted', pan_enc='' where id=$1`, *s.CardID); err != nil {
		t.Fatal(err)
	}
	oldCard := *s.CardID
	periodPast()
	h.billing.RunCollection(ctx)
	s, code, st = state()
	if s.Status != "past_due" || s.PastDueSince == nil || s.RetryCount != 1 || code != "start" || st.Invoices[0].Status != "failed" {
		t.Fatalf("gecikme durumu bekleniyordu (paket korunur): %s %+v %+v", code, s, st.Invoices[0])
	}
	payURL, err := h.billing.PayInvoice(ctx, sub, st.Invoices[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	h.payCheckout(payURL)
	s, _, st = state()
	if s.Status != "active" || s.PastDueSince != nil || s.CardID == nil || *s.CardID == oldCard || st.Invoices[0].Status != "paid" {
		t.Fatalf("elle ödeme sonrası abonelik düzelmeli, yeni kart kaydedilmeli: %+v %+v", s, st.Invoices[0])
	}

	// 6) 15 gün ödenmezse varsayılan pakete düşer.
	if _, err := h.db.Exec(ctx, `update cards set status='deleted', pan_enc='' where id=$1`, *s.CardID); err != nil {
		t.Fatal(err)
	}
	periodPast()
	h.billing.RunCollection(ctx)
	if _, err := h.db.Exec(ctx, `update subscriptions set past_due_since = now() - interval '16 days', next_retry_at = now() - interval '1 minute' where merchant_id=$1`, sub); err != nil {
		t.Fatal(err)
	}
	h.billing.RunCollection(ctx)
	s, code, _ = state()
	if code != "free" || s.Source != "system" || s.CurrentPeriodEnd != nil || s.Status != "active" {
		t.Fatalf("ödenmeyen abonelik varsayılan pakete geçmeliydi: %s %+v", code, s)
	}
	if n, _ := h.billing.RunCollection(ctx); n != 0 {
		t.Fatal("ücretsiz pakette yenileme olmamalı")
	}

	// 7) Kart güncelleme: 1 TL doğrulama alınır, kart kaydedilir ve tutar iade edilir.
	cu, err := h.billing.UpdateCard(ctx, sub)
	if err != nil {
		t.Fatal(err)
	}
	h.payCheckout(cu)
	s, _, st = state()
	if st.Card == nil || s.CardID == nil {
		t.Fatalf("kart güncellenmeliydi: %+v", st)
	}
	var refunded int64
	_ = h.db.QueryRow(ctx, `select refunded_amount from payments where metadata->>'pgw_invoice' in (select id from billing_invoices where merchant_id=$1 and kind='card_update')`, sub).Scan(&refunded)
	if refunded != 100 {
		t.Fatalf("doğrulama tutarı iade edilmeli: %d", refunded)
	}
	for _, inv := range st.Invoices {
		if inv.Kind == "card_update" {
			t.Fatal("kart doğrulaması tahsilat listesinde görünmemeli")
		}
	}
}
