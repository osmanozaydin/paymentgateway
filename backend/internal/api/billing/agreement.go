package billing

import (
	"fmt"
	"strconv"
	"strings"
)

// AgreementVersion sözleşme metninin sürümü. Metin değiştiğinde artırılmalıdır: panel eski sürümle gelen onayları reddeder.
const AgreementVersion = "2026-09-23"

const AgreementTitle = "Abonelik Sözleşmesi"

// FormatTRY kuruş tutarını "1.500,00 TL" biçimine çevirir.
func FormatTRY(kurus int64) string {
	neg := kurus < 0
	if neg {
		kurus = -kurus
	}
	whole, frac := strconv.FormatInt(kurus/100, 10), kurus%100
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	s := fmt.Sprintf("%s,%02d TL", b.String(), frac)
	if neg {
		s = "-" + s
	}
	return s
}

// LimitText günlük sınırın okunur hali.
func LimitText(limit *int64) string {
	if limit == nil {
		return "sınırsız"
	}
	return "günde en fazla " + formatInt(*limit) + " canlı işlem"
}

func formatInt(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

// agreementTemplate sözleşme metnini üretir. Biçim: "## " ile başlayan satırlar başlık, boş satır paragraf ayırıcıdır.
// party/plan nil ise (sitede yayımlanan genel metin) ilgili alanlar açıklama ile doldurulur ve tüm paketler listelenir.
func (s *Service) agreementTemplate(party *Party, p *Plan, plans []Plan) string {
	c := s.company
	auto := s.gw != nil // otomatik kart tahsilatı etkin mi
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...); b.WriteString("\n") }

	w("Sürüm: %s", AgreementVersion)
	w("")
	w("## 1. Taraflar")
	w("")
	provider := "Hizmet Sağlayıcı: " + c.Title
	if c.Address != "" {
		provider += ", adres: " + c.Address
	}
	if c.TaxOffice != "" || c.TaxNumber != "" {
		provider += ", vergi dairesi/no: " + orDash(c.TaxOffice) + " / " + orDash(c.TaxNumber)
	}
	if c.Mersis != "" {
		provider += ", MERSİS no: " + c.Mersis
	}
	if c.Email != "" {
		provider += ", e-posta: " + c.Email
	}
	w("%s (bundan sonra \"Sağlayıcı\").", provider)
	w("")
	if party != nil {
		w("Abone: %s (görünen ad: %s), vergi dairesi/no: %s / %s, e-posta: %s, telefon: %s (bundan sonra \"Abone\").",
			orDash(party.LegalName), orDash(party.Name), orDash(party.TaxOffice), orDash(party.TaxNumber), orDash(party.Email), orDash(party.Phone))
	} else {
		w("Abone: Panel üzerinden bu sözleşmeyi elektronik olarak onaylayan ve Firma Ayarları'nda unvan ve vergi bilgileri kayıtlı olan tüzel veya gerçek kişi tacir (bundan sonra \"Abone\").")
	}
	w("")
	w("Abone, hizmeti ticari veya mesleki faaliyeti kapsamında aldığını; 6502 sayılı Tüketicinin Korunması Hakkında Kanun kapsamında tüketici olmadığını kabul eder.")
	w("")
	w("## 2. Tanımlar")
	w("")
	w("Platform: Sağlayıcı'nın paymentgateway.com.tr alan adı ve alt alan adları üzerinden sunduğu ödeme orkestrasyon yazılımı, Panel ve API.")
	w("Panel: Abone'nin hesabını, sanal POS tanımlarını ve aboneliğini yönettiği web arayüzü.")
	w("İşlem: Canlı modda Platform üzerinden başlatılan her ödeme isteği (onaylanan, reddedilen veya teknik nedenle tamamlanamayan). Test modundaki istekler, iade, iptal, ön provizyon kapama ve sorgulama işlemleri İşlem sayılmaz.")
	w("Gün: Türkiye saatiyle 00:00:00 ile 23:59:59 arası.")
	w("Paket: Günlük İşlem sınırı ve aylık abonelik ücreti Panel'de ve paymentgateway.com.tr/fiyatlandirma adresinde ilan edilen abonelik planı.")
	w("")
	w("## 3. Sözleşmenin konusu")
	w("")
	w("Bu sözleşmenin konusu, Abone'nin kendi adına bankalar ve ödeme kuruluşlarıyla kurduğu sanal POS ilişkilerini tek bir yazılım arayüzünden yönetmesini sağlayan Platform'un, seçilen Paket kapsamında Abone'nin kullanımına sunulmasıdır.")
	w("")
	w("Sağlayıcı bir ödeme kuruluşu veya elektronik para kuruluşu değildir; fon kabul etmez, tutmaz ve aktarmaz. Tahsilatlar, Abone ile ilgili banka veya ödeme kuruluşu arasındaki sözleşme kapsamında doğrudan Abone'nin hesabına yapılır. Banka ve ödeme kuruluşlarının komisyon ve ücretleri Abone ile bu kuruluşlar arasındadır ve abonelik ücretine dahil değildir.")
	w("")
	w("## 4. Paket ve ücret")
	w("")
	if p != nil {
		price := "ücretsiz"
		if p.PriceMonthly > 0 {
			price = "aylık " + FormatTRY(p.PriceMonthly) + " + KDV"
		}
		w("Seçilen Paket: %s. Günlük İşlem sınırı: %s. Abonelik ücreti: %s.", p.Name, LimitText(p.DailyLimit), price)
	} else {
		w("Abone'nin Panel'de seçtiği Paket geçerlidir. Sözleşmenin yayımlandığı tarihte ilan edilen Paketler:")
		for _, pl := range plans {
			price := "ücretsiz"
			if pl.PriceMonthly > 0 {
				price = "aylık " + FormatTRY(pl.PriceMonthly) + " + KDV"
			}
			w("- %s: %s; %s.", pl.Name, LimitText(pl.DailyLimit), price)
		}
	}
	w("")
	if auto {
		w("Ücretli Paketlerde abonelik ücreti, KDV eklenerek aylık dönemler halinde dönem başında peşin tahsil edilir ve Abone'nin Firma Ayarları'ndaki unvan ve vergi bilgileriyle faturalandırılır. Aylık dönem, ilk ödemenin onaylandığı gün başlar ve izleyen ayın aynı günü sona erer.")
		w("")
		w("İlk ödeme, Panel'den yönlendirilen 3D Secure korumalı ödeme sayfasında Abone'nin kartıyla yapılır. Abone bu ödemeyle; kartının sonraki dönem ücretlerinin ve paket farklarının tahsili amacıyla Sağlayıcı tarafından şifreli olarak saklanmasına ve her dönem başında bu karttan kart sahibinin ayrıca onayı alınmaksızın (3D Secure'suz) otomatik tahsilat yapılmasına onay verir. Kart doğrulama kodu (CVV) saklanmaz. Abone kayıtlı kartını Panel'den değiştirebilir; kart doğrulaması için çekilen 1,00 TL aynı gün iade edilir.")
	} else {
		w("Ücretli Paketlerde abonelik ücreti aylık dönemler halinde, dönem başında Abone'nin Firma Ayarları'ndaki unvan ve vergi bilgileriyle faturalandırılır ve fatura tarihinden itibaren 7 (yedi) gün içinde faturada belirtilen hesaba ödenir. Ücrete KDV dahil değildir.")
	}
	w("")
	w("Sağlayıcı Paket ücretlerini ve sınırlarını değiştirebilir. Mevcut Abone aleyhine olan değişiklikler en az 30 (otuz) gün önceden Panel veya e-posta ile bildirilir; Abone değişikliği kabul etmezse yürürlük tarihine kadar başka bir Pakete geçebilir veya sözleşmeyi feshedebilir.")
	w("")
	w("## 5. Günlük İşlem sınırı")
	w("")
	w("Sınırlı Paketlerde bir Gün içindeki İşlem sayısı Paket sınırına ulaştığında, o Gün sonuna kadar yeni canlı ödeme istekleri Platform tarafından reddedilir (API yanıtı: HTTP 429, hata kodu daily_limit_exceeded). Bu durum mevcut ödemelerin iade, iptal, kapama ve sorgulama işlemlerini etkilemez. Sınır her Gün 00:00'da sıfırlanır.")
	w("")
	w("Sınıra ulaşılması nedeniyle alınamayan ödemelerden Sağlayıcı sorumlu değildir. Abone, işlem hacmine uygun Paketi seçmekle ve Panel'deki kullanım göstergesini izlemekle yükümlüdür.")
	w("")
	w("## 6. Paket değişikliği")
	w("")
	if auto {
		w("Abone Paketini Panel üzerinden dilediği zaman değiştirebilir. Daha yüksek ücretli bir Pakete geçişte, içinde bulunulan dönemin kalan gün sayısı oranındaki ücret farkı (KDV dahil) hemen tahsil edilir ve yeni Paket ödeme onaylandığı anda geçerli olur; dönem bitiş tarihi değişmez. Ücretsiz Paketten ücretli Pakete geçişte yeni dönem ödemenin onaylandığı gün başlar. Daha düşük ücretli bir Pakete geçişte yeni Paketin sınırı hemen, yeni ücret bir sonraki dönemden itibaren uygulanır; içinde bulunulan dönem için ücret iadesi yapılmaz.")
	} else {
		w("Abone Paketini Panel üzerinden dilediği zaman değiştirebilir; yeni Paketin sınırı değişiklik anında geçerli olur. Daha yüksek ücretli bir Pakete geçişte, değişikliğin yapıldığı dönem için ücret farkı kalan gün sayısı oranında ayrıca faturalandırılır. Daha düşük ücretli bir Pakete geçişte yeni ücret bir sonraki fatura döneminden itibaren uygulanır; içinde bulunulan dönem için ücret iadesi yapılmaz.")
	}
	w("")
	w("## 7. Tarafların yükümlülükleri")
	w("")
	w("Abone; Firma Ayarları'ndaki bilgilerin doğru ve güncel olmasından, 6493 sayılı Ödeme ve Menkul Kıymet Mutabakat Sistemleri, Ödeme Hizmetleri ve Elektronik Para Kuruluşları Hakkında Kanun başta olmak üzere ilgili mevzuata, bankaların ve kart kuruluşlarının kurallarına uygun faaliyet göstermekten, API anahtarlarının ve Panel erişim bilgilerinin gizliliğinden, kendi banka ve ödeme kuruluşu sözleşmelerinden doğan yükümlülüklerden sorumludur. Abone Platform'u hukuka aykırı mal veya hizmet satışında kullanamaz.")
	w("")
	w("Sağlayıcı; Platform'u makul özen ve güvenlik önlemleriyle işletir, CVV bilgisini saklamaz, kart numaralarını yalnızca Abone'nin (veya bu sözleşme kapsamında Sağlayıcı'nın) talimatıyla şifreli olarak saklar, Abone'nin sanal POS kimlik bilgilerini şifreli olarak saklar ve Abone verilerini bu sözleşmenin amacı dışında kullanmaz.")
	w("")
	w("## 8. Hizmet seviyesi ve sorumluluk")
	w("")
	w("Sağlayıcı Platform'un kesintisiz çalışması için makul çabayı gösterir; ancak planlı bakım, üçüncü taraf banka ve ödeme kuruluşu sistemleri, internet altyapısı ve mücbir sebeplerden kaynaklanan kesintilerden sorumlu değildir.")
	w("")
	w("Sağlayıcı'nın bu sözleşmeden doğan toplam sorumluluğu, kast ve ağır ihmal halleri saklı kalmak üzere, zarara yol açan olaydan önceki 12 (on iki) ayda Abone'nin Sağlayıcı'ya ödediği abonelik ücretleri toplamı ile sınırlıdır. Dolaylı zararlar ve kâr kaybı sorumluluk kapsamı dışındadır.")
	w("")
	w("## 9. Kişisel verilerin korunması")
	w("")
	w("Abone'nin müşterilerine ait kişisel veriler bakımından Abone veri sorumlusu, Sağlayıcı ise 6698 sayılı Kişisel Verilerin Korunması Kanunu kapsamında veri işleyendir. Sağlayıcı bu verileri yalnızca ödeme işlemlerinin yürütülmesi ve yasal yükümlülükler için, gerekli teknik ve idari tedbirleri alarak işler.")
	w("")
	w("## 10. Süre ve fesih")
	w("")
	if auto {
		w("Sözleşme elektronik onay anında yürürlüğe girer ve belirsiz sürelidir; ücretli Paketlerde aylık dönemler halinde kendiliğinden yenilenir ve ücret kayıtlı karttan otomatik tahsil edilir. Abone, Panel üzerinden ücretsiz Pakete geçerek ücretli aboneliğini dilediği zaman sonlandırabilir; bu durumda sonraki dönemler için tahsilat yapılmaz, ücretsiz Paketin sınırı hemen uygulanır ve içinde bulunulan dönem için iade yapılmaz.")
		w("")
		w("Dönem ücreti kayıtlı karttan tahsil edilemezse tahsilat 24 (yirmi dört) saat arayla yeniden denenir ve Abone Panel'de bilgilendirilir; Abone bu süreçte Panel'den başka bir kartla ödeme yapabilir. Ücretin vadesinden itibaren 15 (on beş) gün içinde ödenmemesi halinde Abone otomatik olarak ücretsiz Pakete geçirilir. Taraflardan birinin bu sözleşmeye esaslı aykırılığı halinde diğer taraf sözleşmeyi derhal feshedebilir.")
	} else {
		w("Sözleşme elektronik onay anında yürürlüğe girer ve belirsiz sürelidir; ücretli Paketlerde aylık dönemler halinde kendiliğinden yenilenir. Abone, Panel üzerinden ücretsiz Pakete geçerek veya yazılı bildirimle ücretli aboneliğini dönem sonu itibarıyla sonlandırabilir.")
		w("")
		w("Abonelik ücretinin vadesinden itibaren 15 (on beş) gün içinde ödenmemesi halinde Sağlayıcı, bildirimde bulunarak Abone'yi ücretsiz Pakete geçirebilir veya hesabı askıya alabilir. Taraflardan birinin bu sözleşmeye esaslı aykırılığı halinde diğer taraf sözleşmeyi derhal feshedebilir.")
	}
	w("")
	w("## 11. Elektronik onay ve delil sözleşmesi")
	w("")
	w("Bu sözleşme Panel üzerinden elektronik ortamda onaylanır. Onay anındaki tarih-saat, onaylayan kullanıcı, IP adresi, tarayıcı bilgisi ve onaylanan metnin kendisi Sağlayıcı tarafından saklanır. Taraflar, bu kayıtların 6100 sayılı Hukuk Muhakemeleri Kanunu'nun 193. maddesi uyarınca kesin delil teşkil ettiğini kabul eder.")
	w("")
	w("## 12. Uyuşmazlıkların çözümü")
	w("")
	w("Bu sözleşme Türk hukukuna tabidir. Uyuşmazlıkların çözümünde %s mahkemeleri ve icra daireleri yetkilidir.", c.Jurisdiction)
	w("")
	w("## 13. Yürürlük")
	w("")
	w("Abone, sözleşmenin tamamını okuduğunu, anladığını ve Panel'deki onay kutusunu işaretleyerek kabul ettiğini beyan eder.")
	return strings.TrimRight(b.String(), "\n")
}
