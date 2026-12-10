package e2e

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/api/payments"
)

func noSecure() *bool { f := false; return &f }

func TestCardVaultSaveReuseAndRecurring(t *testing.T) {
	h := setup(t)
	acc := h.addAccount("POS", "approve", 1)
	ctx := context.Background()

	// 1) Ödemeyle kart kaydı (3D'siz)
	code, p := h.do("POST", "/v1/payments", map[string]any{"amount": 1000, "card": card(), "secure": false, "saveCard": true, "customerRef": "cus_1"})
	if code != 201 || str(p, "status") != "captured" || str(p, "cardId") == "" {
		t.Fatalf("kartlı ödeme captured + cardId bekleniyordu: %d %v", code, p)
	}
	cardID := str(p, "cardId")

	// Kart numarası veritabanında düz metin olarak bulunmamalı
	var enc, fp string
	if err := h.db.QueryRow(ctx, `select pan_enc, fingerprint from cards where id=$1`, cardID).Scan(&enc, &fp); err != nil {
		t.Fatal(err)
	}
	if enc == "" || strings.Contains(enc, "4242424242424242") || len(fp) != 64 || strings.Contains(fp, "4242424242424242") {
		t.Fatalf("kart numarası şifreli saklanmalı: %q", enc)
	}
	code, c := h.do("GET", "/v1/cards/"+cardID, nil)
	if code != 200 || str(c, "last4") != "4242" || str(c, "status") != "active" || c["number"] != nil || c["panEnc"] != nil {
		t.Fatalf("kart görünümü hatalı: %d %v", code, c)
	}

	// 2) Aynı kart aynı müşteri için tekrar kaydedilirse aynı kayıt kullanılır
	_, p2 := h.do("POST", "/v1/payments", map[string]any{"amount": 500, "card": card(), "secure": false, "saveCard": true, "customerRef": "cus_1"})
	if str(p2, "cardId") != cardID {
		t.Fatalf("tekrar kayıt aynı kartı döndürmeli: %s != %s", str(p2, "cardId"), cardID)
	}
	var n int
	_ = h.db.QueryRow(ctx, `select count(*) from cards where customer_ref='cus_1'`).Scan(&n)
	if n != 1 {
		t.Fatalf("tek kart kaydı bekleniyordu: %d", n)
	}

	// 3) Kayıtlı kartla CVV'siz ödeme
	code, p3 := h.do("POST", "/v1/payments", map[string]any{"amount": 750, "cardId": cardID, "secure": false})
	if code != 201 || str(p3, "status") != "captured" || str(p3, "cardId") != cardID || str(p3, "card", "last4") != "4242" {
		t.Fatalf("kayıtlı kartla ödeme captured olmalı: %d %v", code, p3)
	}

	// 4) Üye işyeri başlatımlı tekrarlayan tahsilat: idempotent
	in := payments.ChargeInput{MerchantID: h.mid, Mode: "test", CardID: cardID, Amount: 9900, Currency: "TRY", Description: "Aylık", IdempotencyKey: "rec:1:1:1"}
	a, err := h.pay.ChargeStoredCard(ctx, in)
	if err != nil || a.Status != "captured" || a.Secure {
		t.Fatalf("tekrarlayan tahsilat 3D'siz captured olmalı: %v %+v", err, a)
	}
	b, err := h.pay.ChargeStoredCard(ctx, in)
	if err != nil || b.ID != a.ID {
		t.Fatalf("aynı anahtar aynı ödemeyi döndürmeli: %v", err)
	}
	if code, d := h.do("POST", "/v1/payments", map[string]any{"amount": 100, "recurring": true, "card": card()}); code != 422 {
		t.Fatalf("cardId'siz recurring 422 olmalı: %d %v", code, d)
	}
	if code, d := h.do("POST", "/v1/payments", map[string]any{"amount": 100, "cardId": cardID, "saveCard": true, "customerRef": "x"}); code != 422 {
		t.Fatalf("cardId + saveCard 422 olmalı: %d %v", code, d)
	}

	// 5) Reddedilen ödemenin kartı kaydedilmez
	dec := h.addAccount("Ret", "decline", 2)
	_, p5 := h.do("POST", "/v1/payments", map[string]any{"amount": 100, "card": card(), "secure": false, "saveCard": true, "customerRef": "cus_2", "accountId": dec})
	if str(p5, "status") != "declined" || p5["cardId"] != nil {
		t.Fatalf("ret sonrası kart kaydı olmamalı: %v", p5)
	}
	_ = h.db.QueryRow(ctx, `select count(*) from cards where customer_ref='cus_2'`).Scan(&n)
	if n != 0 {
		t.Fatalf("reddedilen ödemenin kartı silinmeli: %d", n)
	}

	// 6) Doğrudan kayıt + listeleme + silme
	code, sc := h.do("POST", "/v1/cards", payments.SaveCardInput{Card: payments.CardInput{Number: "5555555555554444", ExpMonth: "1", ExpYear: "39", CVV: "999"}, CustomerRef: "cus_1"})
	if code != 201 || str(sc, "last4") != "4444" || str(sc, "expYear") != "2039" {
		t.Fatalf("doğrudan kart kaydı: %d %v", code, sc)
	}
	_, list := h.do("GET", "/v1/cards?customerRef=cus_1", nil)
	if items, _ := list["data"].([]any); len(items) != 2 {
		t.Fatalf("2 kart bekleniyordu: %v", list)
	}
	if code, _ := h.do("DELETE", "/v1/cards/"+cardID, nil); code != 204 && code != 200 {
		t.Fatalf("kart silinemedi: %d", code)
	}
	_ = h.db.QueryRow(ctx, `select pan_enc from cards where id=$1`, cardID).Scan(&enc)
	if enc != "" {
		t.Fatal("silinen kartın şifreli numarası temizlenmeli")
	}
	if code, _ := h.do("POST", "/v1/payments", map[string]any{"amount": 100, "cardId": cardID, "secure": false}); code != 422 {
		t.Fatalf("silinen kartla ödeme 422 olmalı: %d", code)
	}
	if _, err := h.pay.ChargeStoredCard(ctx, payments.ChargeInput{MerchantID: h.mid, Mode: "test", CardID: cardID, Amount: 100}); err == nil {
		t.Fatal("silinen kartla tekrarlayan tahsilat hata vermeli")
	}
	// Başka ortamda (live) kullanılamaz
	if _, err := h.pay.ChargeStoredCard(ctx, payments.ChargeInput{MerchantID: h.mid, Mode: "live", CardID: str(sc, "id"), Amount: 100}); err == nil {
		t.Fatal("test kartı canlı ortamda kullanılamamalı")
	}
	_ = acc
}

func TestCardVaultSaveWith3DS(t *testing.T) {
	h := setup(t)
	h.addAccount("3D POS", "approve", 1)
	code, p := h.do("POST", "/v1/payments", map[string]any{"amount": 2500, "card": card(), "saveCard": true, "customerRef": "cus_3d"})
	if code != 201 || str(p, "status") != "requires_action" {
		t.Fatalf("requires_action bekleniyordu: %d %v", code, p)
	}
	cardID := str(p, "cardId")
	// 3D tamamlanmadan kart kullanılamaz
	if code, _ := h.do("POST", "/v1/payments", map[string]any{"amount": 100, "cardId": cardID, "secure": false}); code != 422 {
		t.Fatalf("bekleyen kart kullanılamamalı: %d", code)
	}
	cb := p["nextAction"].(map[string]any)["fields"].(map[string]any)["cb"].(string)
	res, err := noRedirect().PostForm(cb, url.Values{"mdStatus": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	_, d := h.do("GET", "/v1/payments/"+str(p, "id"), nil)
	if str(d, "status") != "captured" || str(d, "cardId") == "" {
		t.Fatalf("3D sonrası captured + kart bekleniyordu: %v", d)
	}
	if code, c := h.do("GET", "/v1/cards/"+str(d, "cardId"), nil); code != 200 || str(c, "customerRef") != "cus_3d" {
		t.Fatalf("3D sonrası kart aktif olmalı: %d %v", code, c)
	}
	// 3D başarısızsa kart silinir
	_, p2 := h.do("POST", "/v1/payments", map[string]any{"amount": 2500, "card": card(), "saveCard": true, "customerRef": "cus_3d_fail"})
	cb2 := p2["nextAction"].(map[string]any)["fields"].(map[string]any)["cb"].(string)
	res, _ = noRedirect().PostForm(cb2, url.Values{"mdStatus": {"0"}})
	_ = res.Body.Close()
	var n int
	_ = h.db.QueryRow(context.Background(), `select count(*) from cards where customer_ref='cus_3d_fail'`).Scan(&n)
	if n != 0 {
		t.Fatalf("başarısız 3D'de kart silinmeli: %d", n)
	}
}
