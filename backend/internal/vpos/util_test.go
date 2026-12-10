package vpos

import "testing"

func TestLooksLikeAuthError(t *testing.T) {
	for _, s := range []string{"paytr_token gecersiz", "Hash hatalı", "Kullanıcı adı veya şifre hatalı", "G Kimlik doğrulama başarısız", "HashDataError", "MAC doğrulanamadı "} {
		if !LooksLikeAuthError(s) {
			t.Errorf("kimlik hatası sayılmalı: %q", s)
		}
	}
	for _, s := range []string{"Siparis bulunamadi", "merchant_oid ile odeme bulunamadi", "OrderNotFound", "İşlem kaydı yok", ""} {
		if LooksLikeAuthError(s) {
			t.Errorf("kimlik hatası sayılmamalı: %q", s)
		}
	}
}
