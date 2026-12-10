package e2e

import (
	"context"
	"strings"
	"testing"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/checkout"
)

func TestInstallmentFeePassthrough(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	h.addAccount("POS", "approve", 1,
		accounts.Rate{CardType: "credit", Origin: "domestic", Installment: 1, Rate: 1.5},
		accounts.Rate{CardType: "credit", Origin: "domestic", Installment: 3, Rate: 4.5})

	pathOf := func(url string) string {
		i := strings.Index(url, "/c/")
		if i < 0 {
			t.Fatalf("ödeme sayfası adresi hatalı: %q", url)
		}
		return url[i:]
	}
	total := func(base string, installment float64) float64 {
		_, r := h.do("GET", base+"/installments?bin=424242", nil)
		for _, o := range r["options"].([]any) {
			m := o.(map[string]any)
			if m["installment"] == installment {
				return m["total"].(float64)
			}
		}
		t.Fatalf("%v taksit seçeneği bulunamadı: %v", installment, r)
		return 0
	}

	// Varsayılan: yansıtma kapalı, tüm taksitlerde tutar sabit.
	s1, err := h.checkout.CreateSession(ctx, h.mid, "test", checkout.SessionInput{Amount: 30000, Currency: "TRY", MaxInstallment: 3, ExpiresInMin: 60})
	if err != nil {
		t.Fatal(err)
	}
	b1 := pathOf(s1.URL)
	if t1, t3 := total(b1, 1), total(b1, 3); t1 != 30000 || t3 != 30000 {
		t.Fatalf("yansıtma kapalıyken tutar sabit kalmalı: 1x=%v 3x=%v", t1, t3)
	}

	// Üye işyeri yansıtmayı açar: yeni oturumda tek çekim(1.5%) ile 3 taksit(4.5%) arasındaki %3 fark eklenir.
	if _, err := h.merchants.UpdateSettings(ctx, h.mid, map[string]any{"installmentFeePassthrough": true}); err != nil {
		t.Fatal(err)
	}
	s2, err := h.checkout.CreateSession(ctx, h.mid, "test", checkout.SessionInput{Amount: 30000, Currency: "TRY", MaxInstallment: 3, ExpiresInMin: 60})
	if err != nil {
		t.Fatal(err)
	}
	b2 := pathOf(s2.URL)
	t1, t3 := total(b2, 1), total(b2, 3)
	if t1 != 30000 {
		t.Fatalf("tek çekimde fark olmamalı (taban oran): %v", t1)
	}
	if want := 30900.0; t3 != want { // 30000 + round(30000*3.0%) = 30900
		t.Fatalf("3 taksitte %%3 fark eklenmeliydi: beklenen %v, gelen %v", want, t3)
	}

	// Ayarı kapatınca (yeni oturum) tutar tekrar sabitlenir.
	if _, err := h.merchants.UpdateSettings(ctx, h.mid, map[string]any{"installmentFeePassthrough": false}); err != nil {
		t.Fatal(err)
	}
	s3, err := h.checkout.CreateSession(ctx, h.mid, "test", checkout.SessionInput{Amount: 30000, Currency: "TRY", MaxInstallment: 3, ExpiresInMin: 60})
	if err != nil {
		t.Fatal(err)
	}
	if t3 := total(pathOf(s3.URL), 3); t3 != 30000 {
		t.Fatalf("yansıtma kapatılınca tutar sabit olmalı: %v", t3)
	}

	if _, err := h.merchants.UpdateSettings(ctx, h.mid, map[string]any{"unknownKey": true}); err == nil {
		t.Fatal("bilinmeyen ayar reddedilmeli")
	}
	if _, err := h.merchants.UpdateSettings(ctx, h.mid, map[string]any{"installmentFeePassthrough": "evet"}); err == nil {
		t.Fatal("yanlış türde değer reddedilmeli")
	}
}
