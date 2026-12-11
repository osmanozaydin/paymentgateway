package vpos

import "testing"

func TestClassifyDecline(t *testing.T) {
	cases := []struct {
		prov, code, msg string
		want            DeclineClass
	}{
		{"nestpay", "51", "Yetersiz bakiye", DeclineHard},
		{"nestpay", "51", "", DeclineHard},
		{"garanti", "0051", "", DeclineHard},
		{"nestpay", "91", "Kart bankasına ulaşılamıyor", DeclineSoft},
		{"nestpay", "96", "", DeclineSoft},
		{"posnet", "0096", "", DeclineSoft},
		{"payfor", "58", "", DeclineSoft},
		{"nestpay", "05", "Onaylanmadı", DeclineHard},
		{"nestpay", "54", "", DeclineHard},
		{"nestpay", "N7", "", DeclineHard},
		{"nestpay", "96", "Kart limiti yetersiz", DeclineHard}, // mesajdaki kesin işaret önceliklidir
		{"paytr", "DECLINED", "Sistem hatası, tekrar deneyin", DeclineSoft},
		{"paytr", "DECLINED", "İşlem reddedildi", DeclineUnknown},
		{"moka", "PaymentDealer.DoDirectPayment3dRequest.InvalidRequest", "", DeclineUnknown},
		{"stripe", "issuer_not_available", "", DeclineSoft},
		{"stripe", "insufficient_funds", "", DeclineHard},
		{"stripe", "generic_decline", "", DeclineUnknown},
		{"adyen", "9", "Issuer Unavailable", DeclineSoft},
		{"adyen", "12", "Not enough balance", DeclineHard},
		{"adyen", "4", "Acquirer Error", DeclineSoft},
	}
	for _, c := range cases {
		if got := ClassifyDecline(c.prov, c.code, c.msg); got != c.want {
			t.Errorf("%s %q %q: %s, beklenen %s", c.prov, c.code, c.msg, got, c.want)
		}
	}
}
