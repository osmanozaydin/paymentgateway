package e2e

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/api/merchants"
	"paymentgateway/internal/api/payments"
)

func nonSecure(amount int64, extra map[string]any) map[string]any {
	b := map[string]any{"amount": amount, "currency": "TRY", "installment": 1, "secure": false, "card": card(), "merchantOrderId": "ORD-1"}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func TestNonSecureSaleCapturedWithCommission(t *testing.T) {
	h := setup(t)
	h.addAccount("Ana POS", "approve", 10, accounts.Rate{CardType: "credit", Origin: "domestic", Installment: 1, Rate: 1.95})
	code, p := h.do("POST", "/v1/payments", nonSecure(100000, nil))
	if code != 201 || str(p, "status") != "captured" {
		t.Fatalf("captured bekleniyordu: %d %v", code, p)
	}
	if str(p, "commission", "amount") != "1950" || str(p, "commission", "net") != "98050" {
		t.Fatalf("komisyon 1950 / net 98050 bekleniyordu: %v", p["commission"])
	}
	if str(p, "card", "last4") != "4242" || str(p, "authCode") != "AUTH1" {
		t.Fatalf("kart/auth bilgisi hatalı: %v", p)
	}
	// kart verisi hiçbir yerde dönmemeli
	if strings := str(p, "card", "number"); strings != "<nil>" && strings != "" {
		t.Fatalf("kart numarası dönmemeli")
	}
	// Detay: deneme kaydı var
	code, d := h.do("GET", "/v1/payments/"+str(p, "id"), nil)
	if code != 200 || len(d["attempts"].([]any)) != 1 {
		t.Fatalf("1 deneme bekleniyordu: %d %v", code, d["attempts"])
	}
}

func TestDeclineIsNotRetriedOnOtherAccount(t *testing.T) {
	h := setup(t)
	h.addAccount("Reddeden", "decline", 10)
	h.addAccount("Yedek", "approve", 20)
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 402 || str(p, "status") != "declined" || str(p, "error", "code") != "51" {
		t.Fatalf("banka reddi ilk hesapta kesinleşmeli: %d %v", code, p)
	}
	if calls := fakeCalls(); len(calls) != 1 {
		t.Fatalf("yalnızca 1 sağlayıcı çağrısı bekleniyordu (red için failover yok): %v", calls)
	}
}

func TestFailoverOnConnectFailure(t *testing.T) {
	h := setup(t)
	h.addAccount("Kapalı", "connect_fail", 10)
	h.addAccount("Yedek", "approve", 20)
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 201 || str(p, "status") != "captured" {
		t.Fatalf("yedek hesapta onay bekleniyordu: %d %v", code, p)
	}
	_, d := h.do("GET", "/v1/payments/"+str(p, "id"), nil)
	if att := d["attempts"].([]any); len(att) != 2 {
		t.Fatalf("2 deneme (biri hata) bekleniyordu: %v", att)
	}
}

func TestAmbiguousTimeoutQueriesBeforeFailover(t *testing.T) {
	h := setup(t)
	// Sorgu "işlem yok" derse failover güvenli
	h.addAccount("Zaman aşımı", "ambiguous_notfound", 10)
	h.addAccount("Yedek", "approve", 20)
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 201 || str(p, "status") != "captured" {
		t.Fatalf("işlem yok → failover ile onay bekleniyordu: %d %v", code, p)
	}
	calls := strings.Join(fakeCalls(), ",")
	if !strings.Contains(calls, "ambiguous_notfound:search:") {
		t.Fatalf("failover öncesi sorgu yapılmalıydı: %s", calls)
	}
}

func TestAmbiguousTimeoutFoundApprovedDoesNotDoubleCharge(t *testing.T) {
	h := setup(t)
	h.addAccount("Zaman aşımı ama onaylı", "ambiguous_approved", 10)
	h.addAccount("Yedek", "approve", 20)
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 201 || str(p, "status") != "captured" || str(p, "authCode") != "AUTHQ" {
		t.Fatalf("sorgu ile onay bekleniyordu: %d %v", code, p)
	}
	for _, c := range fakeCalls() {
		if strings.HasPrefix(c, "approve:") {
			t.Fatalf("yedek hesaba çağrı yapılmamalıydı (çifte çekim): %v", fakeCalls())
		}
	}
}

func TestAmbiguousUnknownStopsAndStaysPending(t *testing.T) {
	h := setup(t)
	h.addAccount("Belirsiz", "ambiguous_unknown", 10)
	h.addAccount("Yedek", "approve", 20)
	code, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if code != 201 || str(p, "status") != "pending" || str(p, "error", "kind") != "unknown_outcome" {
		t.Fatalf("pending/unknown_outcome bekleniyordu: %d %v", code, p)
	}
	for _, c := range fakeCalls() {
		if strings.HasPrefix(c, "approve:") {
			t.Fatalf("sonuç belirsizken yedek hesaba gidilmemeli: %v", fakeCalls())
		}
	}
}

func TestThreeDSFlowThroughCallback(t *testing.T) {
	h := setup(t)
	h.addAccount("3D POS", "approve", 10, accounts.Rate{CardType: "credit", Origin: "domestic", Installment: 3, Rate: 2.5})
	body := map[string]any{"amount": 30000, "currency": "TRY", "installment": 3, "card": card(), "returnUrl": "http://merchant.test/return", "merchantOrderId": "ORD-3D"}
	code, p := h.do("POST", "/v1/payments", body)
	if code != 201 || str(p, "status") != "requires_action" {
		t.Fatalf("requires_action bekleniyordu: %d %v", code, p)
	}
	na, _ := p["nextAction"].(map[string]any)
	fields, _ := na["fields"].(map[string]any)
	if str(na, "kind") != "form" || str(na, "action") != "https://bank.example/3d" || fields["cb"] == nil {
		t.Fatalf("3D formu hatalı: %v", na)
	}
	// Banka dönüşü: yanlış token reddedilir
	cb := fields["cb"].(string)
	bad := cb[:strings.LastIndex(cb, "/")+1] + "yanlis"
	res, err := noRedirect().PostForm(bad, url.Values{"mdStatus": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 403 {
		t.Fatalf("yanlış token 403 olmalı: %d", res.StatusCode)
	}
	// Doğru token ile başarılı dönüş → return_url'e yönlendirme
	res, err = noRedirect().PostForm(cb, url.Values{"mdStatus": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	loc := res.Header.Get("Location")
	if res.StatusCode != 303 || !strings.HasPrefix(loc, "http://merchant.test/return") || !strings.Contains(loc, "status=captured") {
		t.Fatalf("return_url yönlendirmesi bekleniyordu: %d %s", res.StatusCode, loc)
	}
	_, d := h.do("GET", "/v1/payments/"+str(p, "id"), nil)
	if str(d, "status") != "captured" || str(d, "authCode") != "AUTH3D" {
		t.Fatalf("captured bekleniyordu: %v", d)
	}
	if str(d, "commission", "amount") != "750" { // %2.5 × 300 TL
		t.Fatalf("komisyon 750 bekleniyordu: %v", d["commission"])
	}
	// Aynı callback'in tekrarı (yenileme) çifte işlem yaratmamalı
	res, _ = noRedirect().PostForm(cb, url.Values{"mdStatus": {"1"}})
	if res.StatusCode != 303 {
		t.Fatalf("tekrar callback idempotent olmalı: %d", res.StatusCode)
	}
	if n := countCalls("complete3ds"); n != 1 {
		t.Fatalf("complete3ds tek kez çağrılmalı, %d", n)
	}
}

func TestThreeDSFailedIsDeclined(t *testing.T) {
	h := setup(t)
	h.addAccount("3D POS", "approve", 10)
	code, p := h.do("POST", "/v1/payments", map[string]any{"amount": 1000, "card": card()})
	if code != 201 || str(p, "status") != "requires_action" {
		t.Fatalf("requires_action bekleniyordu: %d %v", code, p)
	}
	cb := p["nextAction"].(map[string]any)["fields"].(map[string]any)["cb"].(string)
	res, _ := noRedirect().PostForm(cb, url.Values{"mdStatus": {"0"}})
	_ = res.Body.Close()
	_, d := h.do("GET", "/v1/payments/"+str(p, "id"), nil)
	if str(d, "status") != "declined" || str(d, "error", "kind") != "3ds_failed" {
		t.Fatalf("3D başarısız → declined bekleniyordu: %v", d)
	}
}

func TestPreauthCaptureCancelRefund(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 10)
	_, p := h.do("POST", "/v1/payments", nonSecure(20000, map[string]any{"kind": "preauth"}))
	if str(p, "status") != "authorized" {
		t.Fatalf("authorized bekleniyordu: %v", p)
	}
	id := str(p, "id")
	// kapamadan iade edilemez
	if code, _ := h.do("POST", "/v1/payments/"+id+"/refund", map[string]any{"amount": 100}); code != 409 {
		t.Fatalf("authorized ödeme iade edilemez (409): %d", code)
	}
	code, c := h.do("POST", "/v1/payments/"+id+"/capture", map[string]any{"amount": 15000})
	if code != 200 || str(c, "payment", "status") != "captured" || str(c, "payment", "capturedAmount") != "15000" {
		t.Fatalf("kısmi kapama bekleniyordu: %d %v", code, c)
	}
	// kısmi iade → partially_refunded, fazlası reddedilir
	code, r := h.do("POST", "/v1/payments/"+id+"/refund", map[string]any{"amount": 5000})
	if code != 200 || str(r, "payment", "status") != "partially_refunded" || str(r, "payment", "refundedAmount") != "5000" {
		t.Fatalf("kısmi iade bekleniyordu: %d %v", code, r)
	}
	if code, _ := h.do("POST", "/v1/payments/"+id+"/refund", map[string]any{"amount": 10001}); code != 422 {
		t.Fatalf("iade edilebilir tutarı aşan istek 422 olmalı: %d", code)
	}
	code, r = h.do("POST", "/v1/payments/"+id+"/refund", nil) // kalan tam iade
	if code != 200 || str(r, "payment", "status") != "refunded" {
		t.Fatalf("tam iade bekleniyordu: %d %v", code, r)
	}
	// iade edilmiş ödeme iptal edilemez
	if code, _ := h.do("POST", "/v1/payments/"+id+"/cancel", nil); code != 409 {
		t.Fatalf("iade edilmiş ödeme iptal edilemez (409): %d", code)
	}
	// Hareket defteri: capture + 2 refund
	_, d := h.do("GET", "/v1/payments/"+id, nil)
	if n := len(d["transactions"].([]any)); n != 3 {
		t.Fatalf("3 hareket bekleniyordu: %d", n)
	}
}

func TestCancelSale(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 10)
	_, p := h.do("POST", "/v1/payments", nonSecure(1000, nil))
	code, c := h.do("POST", "/v1/payments/"+str(p, "id")+"/cancel", nil)
	if code != 200 || str(c, "payment", "status") != "cancelled" {
		t.Fatalf("iptal bekleniyordu: %d %v", code, c)
	}
}

func TestRefundDeclinedKeepsPaymentState(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "refund_decline", 10) // satışı onaylar, iadeyi reddeder
	_, p := h.do("POST", "/v1/payments", nonSecure(4000, nil))
	if str(p, "status") != "captured" {
		t.Fatalf("captured bekleniyordu: %v", p)
	}
	id := str(p, "id")
	code, r := h.do("POST", "/v1/payments/"+id+"/refund", map[string]any{"amount": 1000})
	if code != 422 || str(r, "error", "code") != "provider_declined" {
		t.Fatalf("provider_declined (422) bekleniyordu: %d %v", code, r)
	}
	_, d := h.do("GET", "/v1/payments/"+id, nil)
	if str(d, "status") != "captured" || str(d, "refundedAmount") != "0" {
		t.Fatalf("reddedilen iade ödeme durumunu değiştirmemeli: %v", d)
	}
	txns := d["transactions"].([]any)
	if len(txns) != 1 || str(txns[0].(map[string]any), "status") != "declined" {
		t.Fatalf("reddedilen iade defterde görünmeli: %v", txns)
	}
}

func TestIdempotencyKeyReturnsSamePayment(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 10)
	c1, p1 := h.do("POST", "/v1/payments", nonSecure(1000, nil), "Idempotency-Key", "abc-123")
	c2, p2 := h.do("POST", "/v1/payments", nonSecure(1000, nil), "Idempotency-Key", "abc-123")
	if c1 != 201 || str(p1, "id") != str(p2, "id") || c2 != 201 {
		t.Fatalf("aynı anahtar aynı ödemeyi döndürmeli: %d/%d %s %s", c1, c2, str(p1, "id"), str(p2, "id"))
	}
	if n := countCalls("sale"); n != 1 {
		t.Fatalf("sağlayıcıya tek çağrı bekleniyordu: %d", n)
	}
}

func TestNoRouteWhenInstallmentNotEnabled(t *testing.T) {
	h := setup(t)
	// Komisyon tablosu yalnızca tek çekim tanımlı → 6 taksit uygun hesap yok
	h.addAccount("POS", "approve", 10, accounts.Rate{CardType: "credit", Origin: "domestic", Installment: 1, Rate: 1.5})
	code, p := h.do("POST", "/v1/payments", nonSecure(1000, map[string]any{"installment": 6}))
	if code != 402 || str(p, "error", "kind") != "no_route" {
		t.Fatalf("no_route bekleniyordu: %d %v", code, p)
	}
}

func TestValidation(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 10)
	bad := nonSecure(0, nil)
	bad["card"] = map[string]any{"number": "1234567890123456", "expMonth": "13", "expYear": "2001", "cvv": "1"}
	code, e := h.do("POST", "/v1/payments", bad)
	if code != 422 {
		t.Fatalf("422 bekleniyordu: %d %v", code, e)
	}
	details := e["error"].(map[string]any)["details"].(map[string]any)
	for _, f := range []string{"amount", "card.number", "card.expMonth", "card.cvv"} {
		if _, ok := details[f]; !ok {
			t.Errorf("%s için doğrulama hatası bekleniyordu: %v", f, details)
		}
	}
	// Kimliksiz istek
	res, _ := noRedirect().Post(h.srv.URL+"/v1/payments", "application/json", strings.NewReader("{}"))
	if res.StatusCode != 401 {
		t.Fatalf("kimliksiz istek 401 olmalı: %d", res.StatusCode)
	}
}

func TestPointsSaleAndInquiry(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 10)
	code, p := h.do("POST", "/v1/payments", nonSecure(10000, map[string]any{"points": map[string]any{"amount": 2500}}))
	if code != 201 || str(p, "pointsUsed") != "2500" {
		t.Fatalf("puanlı satış bekleniyordu: %d %v", code, p)
	}
	code, q := h.do("POST", "/v1/payments/points/inquiry", map[string]any{"card": card()})
	if code != 200 || str(q, "totalAmount") != "12550" || str(q, "providerCode") != "fake" {
		t.Fatalf("puan sorgusu bekleniyordu: %d %v", code, q)
	}
}

func TestQueryReconcilesPendingPayment(t *testing.T) {
	h := setup(t)
	h.addAccount("Belirsiz", "ambiguous_unknown", 10)
	_, p := h.do("POST", "/v1/payments", nonSecure(5000, nil))
	if str(p, "status") != "pending" {
		t.Fatalf("pending bekleniyordu: %v", p)
	}
	code, q := h.do("POST", "/v1/payments/"+str(p, "id")+"/query", nil)
	if code != 200 || str(q, "bank", "state") == "" {
		t.Fatalf("sorgu bekleniyordu: %d %v", code, q)
	}
}

func TestReportsSummaryAggregates(t *testing.T) {
	h := setup(t)
	h.addAccount("A", "approve", 10, accounts.Rate{CardType: "credit", Origin: "domestic", Installment: 1, Rate: 2.0})
	_, p1 := h.do("POST", "/v1/payments", nonSecure(10000, nil))
	_, p2 := h.do("POST", "/v1/payments", nonSecure(20000, nil))
	h.do("POST", "/v1/payments/"+str(p2, "id")+"/refund", map[string]any{"amount": 5000})
	h.addAccount("Reddeden", "decline", 5) // önceliği yüksek: sonraki işlem reddedilir
	h.do("POST", "/v1/payments", nonSecure(3000, nil))
	_ = p1
	now := time.Now()
	rep, err := h.reports.Build(t.Context(), h.mid, "", now.Add(-24*time.Hour), now.Add(24*time.Hour), false)
	if err != nil {
		t.Fatalf("rapor: %v", err)
	}
	s := rep.Summary
	if s.Count != 3 || s.SuccessCount != 2 || s.FailedCount != 1 {
		t.Fatalf("sayımlar hatalı: %+v", s)
	}
	if s.GrossVolume != 30000 || s.RefundedVolume != 5000 || s.NetVolume != 25000 {
		t.Fatalf("hacim hatalı: %+v", s)
	}
	if s.Commission != 600 { // %2 × 300 TL
		t.Fatalf("komisyon 600 bekleniyordu: %d", s.Commission)
	}
	if s.SuccessRate < 66 || s.SuccessRate > 67 {
		t.Fatalf("başarı oranı ~66.7 bekleniyordu: %f", s.SuccessRate)
	}
	if len(rep.Daily) != 1 || rep.Daily[0].Volume != 30000 || len(rep.Providers) == 0 || len(rep.Installs) == 0 {
		t.Fatalf("kırılımlar hatalı: %+v", rep)
	}
}

func TestAdminAndScopeIsolation(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 10)
	_, p := h.do("POST", "/v1/payments", nonSecure(1000, nil))
	// Başka bir üye işyeri bu ödemeyi göremez
	other, err := h.merchants.ResolveMerchant(t.Context(), &authn.Principal{TenantID: "ten_other", TenantName: "Diğer"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = h.merchants.SetStatus(t.Context(), other, merchants.StatusActive, true)
	k, err := h.merchants.CreateKey(t.Context(), other, "x", merchants.CreateKeyInput{Name: "x", Mode: "test"})
	if err != nil {
		t.Fatal(err)
	}
	old := h.key
	h.key = k.Secret
	code, _ := h.do("GET", "/v1/payments/"+str(p, "id"), nil)
	if code != 404 {
		t.Fatalf("başka üye işyerinin ödemesi 404 olmalı: %d", code)
	}
	code, l := h.do("GET", "/v1/payments", nil)
	if code != 200 || str(l, "total") != "0" {
		t.Fatalf("liste boş olmalı: %d %v", code, l)
	}
	h.key = old
}

// 3D dönüşünde kart gerektiren sağlayıcı: kart yalnızca mühürlü ve tek kullanımlık saklanır.
func TestThreeDSNeedsCardIsSealedAndConsumed(t *testing.T) {
	h := setup(t)
	h.addAccount("PayFlex benzeri", "needs_card", 10)
	code, p := h.do("POST", "/v1/payments", map[string]any{"amount": 2500, "card": card()})
	if code != 201 || str(p, "status") != "requires_action" {
		t.Fatalf("requires_action bekleniyordu: %d %v", code, p)
	}
	id := str(p, "id")
	stateOf := func() string {
		var s string
		if err := h.db.QueryRow(context.Background(), `select state::text from payments where id=$1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	st := stateOf()
	if !strings.Contains(st, "cardSealed") {
		t.Fatalf("mühürlü kart durumda olmalı: %s", st)
	}
	if strings.Contains(st, "4242424242424242") || strings.Contains(st, "\"123\"") {
		t.Fatalf("kart düz metin saklanmamalı: %s", st)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), "cardSealed") || strings.Contains(string(b), "4242424242424242") {
		t.Fatalf("yanıtta kart/mühür sızmamalı: %s", b)
	}
	cb := p["nextAction"].(map[string]any)["fields"].(map[string]any)["cb"].(string)
	res, _ := noRedirect().PostForm(cb, url.Values{"mdStatus": {"1"}})
	_ = res.Body.Close()
	_, d := h.do("GET", "/v1/payments/"+id, nil)
	if str(d, "status") != "captured" {
		t.Fatalf("kart iletilerek captured olmalı: %v", d)
	}
	if strings.Contains(stateOf(), "cardSealed") {
		t.Fatalf("callback sonrası mühürlü kart silinmiş olmalı: %s", stateOf())
	}
}

func TestAbandonedThreeDSDropsSealedCard(t *testing.T) {
	h := setup(t)
	h.addAccount("PayFlex benzeri", "needs_card", 10)
	_, p := h.do("POST", "/v1/payments", map[string]any{"amount": 2500, "card": card()})
	id := str(p, "id")
	if _, err := h.db.Exec(context.Background(), `update payments set updated_at = now() - interval '1 hour' where id=$1`, id); err != nil {
		t.Fatal(err)
	}
	n, err := payments.NewRepo(h.db).ExpireRequiresAction(context.Background(), 10*time.Minute, nil)
	if err != nil || n != 1 {
		t.Fatalf("1 ödeme süresi dolmalı: n=%d err=%v", n, err)
	}
	var s string
	_ = h.db.QueryRow(context.Background(), `select state::text from payments where id=$1`, id).Scan(&s)
	if strings.Contains(s, "cardSealed") {
		t.Fatalf("terk edilen ödemede mühürlü kart silinmeli: %s", s)
	}
}
// Sigorta (ilk 8 / son 4 + kimlik): kart verisi yok, 3D'siz; hesap 3D zorunlu olsa da bu yönteme uygulanmaz.
func TestInsuranceSale(t *testing.T) {
	h := setup(t)
	h.addAccount("POS", "approve", 10)
	body := map[string]any{"amount": 8000, "currency": "TRY", "installment": 1, "merchantOrderId": "POL-1",
		"insurance": map[string]any{"cardFirst8": "4938 4101", "cardLast4": "5591", "identityNumber": "74924239426"}}
	code, p := h.do("POST", "/v1/payments", body)
	if code != 201 || str(p, "status") != "captured" || str(p, "card", "last4") != "5591" || str(p, "secure") != "false" {
		t.Fatalf("sigorta tahsilatı bekleniyordu: %d %v", code, p)
	}
	found := false
	for _, c := range fakeCalls() {
		if strings.Contains(c, ":insurance:49384101:5591:74924239426:") {
			found = true
		}
	}
	if !found {
		t.Fatalf("sağlayıcıya kısmi kart iletilmedi: %v", fakeCalls())
	}
	bad := map[string]any{"amount": 8000, "currency": "USD", "card": card(),
		"insurance": map[string]any{"cardFirst8": "4938410", "cardLast4": "5591", "identityNumber": "123"}}
	code, e := h.do("POST", "/v1/payments", bad)
	if code != 422 {
		t.Fatalf("422 bekleniyordu: %d %v", code, e)
	}
	details := e["error"].(map[string]any)["details"].(map[string]any)
	for _, f := range []string{"insurance.cardFirst8", "insurance.identityNumber", "card", "currency"} {
		if _, ok := details[f]; !ok {
			t.Errorf("%s için doğrulama hatası bekleniyordu: %v", f, details)
		}
	}
}
