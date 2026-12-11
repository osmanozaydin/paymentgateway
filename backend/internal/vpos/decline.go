package vpos

import (
	"regexp"
	"strings"
)

// DeclineClass bir red yanıtının başka bir sanal POS'ta yeniden denenip denenemeyeceğini söyler.
type DeclineClass string

const (
	// DeclineHard: kararı kartı çıkaran banka verdi ya da sorun kartın kendisinde (yetersiz bakiye, çalıntı/kayıp kart,
	// süresi geçmiş kart, hatalı CVV, işleme kapalı kart...). Başka POS'ta denemek sonucu değiştirmez; Visa/Mastercard
	// kuralları da bu redlerin tekrarlanmasını yasaklar.
	DeclineHard DeclineClass = "hard"
	// DeclineSoft: sorun işlemi taşıyan tarafta (POS/acquirer ya da ağ): kart bankasına ulaşılamadı, sistem hatası,
	// işlem bu terminale kapalı... Başka bir bankanın POS'unda aynı ödeme onaylanabilir.
	DeclineSoft DeclineClass = "soft"
	// DeclineUnknown: sınıflandırılamadı; güvenli tarafta kalınır, yeniden denenmez.
	DeclineUnknown DeclineClass = "unknown"
)

// ISO 8583 yanıt kodları (Türk bankalarının çoğu ProcReturnCode / ReasonCode olarak bunları döner).
var (
	isoSoft = map[string]bool{
		"06": true, // genel hata
		"19": true, // işlemi tekrar girin
		"58": true, // işlem bu terminale/üye işyerine kapalı (acquirer tarafı)
		"68": true, // yanıt geç geldi
		"90": true, // gün sonu işlemi sürüyor
		"91": true, // kart bankasına ulaşılamıyor
		"92": true, // yönlendirme yapılamadı
		"96": true, // sistem hatası
		"98": true, // yinelenen iletim/sistem hatası
	}
	isoHard = map[string]bool{
		"01": true, "02": true, // bankanızı arayın
		"04": true, "07": true, // karta el koyun
		"05": true,             // onaylanmadı (kart bankası kararı)
		"12": true,             // geçersiz işlem
		"13": true,             // geçersiz tutar
		"14": true,             // geçersiz kart numarası
		"15": true,             // böyle bir kart bankası yok
		"33": true, "54": true, // süresi geçmiş kart
		"36": true, "62": true, // kısıtlı kart
		"38": true, "75": true, // şifre deneme limiti
		"41": true, "43": true, // kayıp / çalıntı kart
		"46": true,             // kapalı hesap
		"51": true,             // yetersiz bakiye
		"55": true,             // hatalı şifre
		"57": true,             // kart sahibine kapalı işlem
		"59": true,             // sahtecilik şüphesi
		"61": true, "65": true, // limit aşımı
		"63": true,             // güvenlik ihlali
		"78": true,             // kart aktif değil
		"82": true, "N7": true, // hatalı CVV
		"93": true,                         // yasal kısıt
		"R0": true, "R1": true, "R3": true, // talimat iptali
	}
	// Stripe decline_code değerleri.
	stripeSoft = map[string]bool{"issuer_not_available": true, "processing_error": true, "try_again_later": true, "reenter_transaction": true}
	// Adyen refusalReasonCode değerleri.
	adyenSoft = map[string]bool{"4": true /* Acquirer Error */, "9": true /* Issuer Unavailable */, "10": true /* Not supported */}
	adyenHard = map[string]bool{"2": true, "3": true, "5": true, "6": true, "7": true, "8": true, "11": true, "12": true, "14": true, "17": true, "20": true, "22": true, "24": true, "27": true, "28": true, "31": true}

	isoCodeRe = regexp.MustCompile(`^(?:0{0,2})([0-9]{2}|[A-Z][0-9])$`)

	hardWords = []string{"yetersiz", "bakiye", "insufficient", "limit", "çalıntı", "calinti", "kayıp", "kayip", "stolen", "lost", "süresi", "expired",
		"cvv", "cvc", "güvenlik kodu", "fraud", "sahte", "dolandır", "kapalı kart", "restricted", "pick up", "el koy", "3d", "authentication"}
	softWords = []string{"sistem hatası", "sistem hatasi", "system error", "system malfunction", "issuer unavailable", "issuer not available",
		"ulaşılamı", "ulasilami", "zaman aşımı", "timeout", "try again", "tekrar deneyin", "terminal", "acquirer error"}
)

// ClassifyDecline bir red yanıtını sınıflandırır. Kesin işaretler (kart/kart bankası kaynaklı) her zaman önceliklidir:
// emin olunamayan her durum DeclineHard ya da DeclineUnknown döner ve yeniden denenmez.
func ClassifyDecline(provider, code, message string) DeclineClass {
	c := strings.ToUpper(strings.TrimSpace(code))
	msg := strings.ToLower(message)
	for _, w := range hardWords {
		if strings.Contains(msg, w) {
			return DeclineHard
		}
	}
	switch provider {
	case "stripe":
		lc := strings.ToLower(strings.TrimSpace(code))
		if stripeSoft[lc] {
			return DeclineSoft
		}
		if lc != "" && lc != "generic_decline" {
			return DeclineHard
		}
	case "adyen":
		if adyenSoft[c] {
			return DeclineSoft
		}
		if adyenHard[c] {
			return DeclineHard
		}
	default:
		if m := isoCodeRe.FindStringSubmatch(c); m != nil {
			if isoHard[m[1]] {
				return DeclineHard
			}
			if isoSoft[m[1]] {
				return DeclineSoft
			}
		}
	}
	for _, w := range softWords {
		if strings.Contains(msg, w) {
			return DeclineSoft
		}
	}
	return DeclineUnknown
}
