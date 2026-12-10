// Package bins, kart BIN'lerinden banka / marka / tür / köken bilgisini çözer.
// Sorgular bellek içi indeksten yapılır (sıcak yolda veritabanı yok); veri seed + yönetici içe aktarma + sağlayıcı sorgularıyla büyür.
package bins

import (
	"strings"
	"sync"

	"paymentgateway/internal/vpos"
)

// Entry bir BIN kaydıdır.
type Entry struct {
	BIN        string `db:"bin" json:"bin"`
	Brand      string `db:"brand" json:"brand"`
	CardType   string `db:"card_type" json:"cardType"`
	Family     string `db:"family" json:"family"`
	IssuerKey  string `db:"issuer_key" json:"issuerKey"`
	IssuerName string `db:"issuer_name" json:"issuerName"`
	Country    string `db:"country" json:"country"`
	Source     string `db:"source" json:"source"`
}

// Info çözümleme sonucu.
type Info struct {
	vpos.CardInfo
	IssuerName string `json:"issuerName,omitempty"`
	Country    string `json:"country,omitempty"`
	// Known: BIN veritabanında bulundu. false ise marka yalnızca IIN aralığından tahmin edilmiştir ve köken bilinmez.
	Known bool `json:"known"`
}

// Index bellek içi BIN indeksidir (eşzamanlı okuma güvenli).
type Index struct {
	mu sync.RWMutex
	m  map[string]Entry
}

func NewIndex() *Index { return &Index{m: map[string]Entry{}} }

// Replace indeksi bütünüyle değiştirir.
func (ix *Index) Replace(entries []Entry) {
	m := make(map[string]Entry, len(entries))
	for _, e := range entries {
		m[e.BIN] = e
	}
	ix.mu.Lock()
	ix.m = m
	ix.mu.Unlock()
}

// Put tek kayıt ekler/günceller.
func (ix *Index) Put(e Entry) {
	ix.mu.Lock()
	ix.m[e.BIN] = e
	ix.mu.Unlock()
}

func (ix *Index) Len() int {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return len(ix.m)
}

// Resolve kart numarası (veya ilk hanelerinden) bilgi çözer: önce 8 hane, sonra 6 hane eşleşmesi.
func (ix *Index) Resolve(pan string) Info {
	d := digits(pan)
	if len(d) < 6 {
		return Info{}
	}
	ix.mu.RLock()
	var e Entry
	var ok bool
	if len(d) >= 8 {
		e, ok = ix.m[d[:8]]
	}
	if !ok {
		e, ok = ix.m[d[:6]]
	}
	ix.mu.RUnlock()
	if !ok {
		brand := DetectBrand(d)
		return Info{CardInfo: vpos.CardInfo{BIN: d[:6], Brand: brand}, Known: false}
	}
	origin := "domestic"
	if e.Country != "" && e.Country != "TR" {
		origin = "foreign"
	}
	return Info{
		CardInfo:   vpos.CardInfo{BIN: e.BIN, Brand: e.Brand, Type: e.CardType, Family: e.Family, IssuerKey: e.IssuerKey, Origin: origin},
		IssuerName: e.IssuerName, Country: e.Country, Known: true,
	}
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DetectBrand IIN aralıklarından kart markasını tahmin eder.
func DetectBrand(d string) string {
	has := func(prefixes ...string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(d, p) {
				return true
			}
		}
		return false
	}
	num := func(n int) int {
		if len(d) < n {
			return -1
		}
		v := 0
		for _, c := range d[:n] {
			v = v*10 + int(c-'0')
		}
		return v
	}
	switch {
	case has("9792"):
		return "troy"
	case has("34", "37"):
		return "amex"
	case has("4"):
		return "visa"
	case (num(2) >= 51 && num(2) <= 55) || (num(4) >= 2221 && num(4) <= 2720):
		return "mastercard"
	case has("50") || (num(2) >= 56 && num(2) <= 69 && !has("62", "65", "60")):
		return "maestro"
	case has("36", "38", "39") || (num(3) >= 300 && num(3) <= 305):
		return "diners"
	case has("6011", "65", "644", "645", "646", "647", "648", "649"):
		return "discover"
	case num(4) >= 3528 && num(4) <= 3589:
		return "jcb"
	case has("62"):
		return "unionpay"
	}
	return ""
}

// NormalizeBrand veri kaynağındaki marka adını küçük harfli standarda çevirir.
func NormalizeBrand(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.Contains(s, "american"):
		return "amex"
	case strings.Contains(s, "diners"):
		return "diners"
	case strings.Contains(s, "master"):
		return "mastercard"
	case strings.Contains(s, "maestro"):
		return "maestro"
	case strings.Contains(s, "visa"):
		return "visa"
	case strings.Contains(s, "troy"):
		return "troy"
	case strings.Contains(s, "discover"):
		return "discover"
	case strings.Contains(s, "jcb"):
		return "jcb"
	case strings.Contains(s, "union"):
		return "unionpay"
	}
	return s
}

// NormalizeType kart türünü credit/debit/prepaid'e çevirir.
func NormalizeType(typ, category string) string {
	t, c := strings.ToLower(strings.TrimSpace(typ)), strings.ToLower(strings.TrimSpace(category))
	switch {
	case strings.Contains(c, "prepaid") || strings.Contains(t, "prepaid"):
		return "prepaid"
	case strings.Contains(t, "debit"):
		return "debit"
	default:
		return "credit"
	}
}

// issuerRules: sıra önemlidir (özel olan önce). Anahtar sözcük → issuer_key.
var issuerRules = []struct{ contains, key string }{
	{"ZIRAAT KATILIM", "ziraatkatilim"},
	{"VAKIF KATILIM", "vakifkatilim"},
	{"KUVEYT", "kuveytturk"},
	{"ALBARAKA", "albaraka"},
	{"TURKIYE FINANS", "turkiyefinans"},
	{"TFKB", "turkiyefinans"},
	{"EMLAK KATILIM", "emlakkatilim"},
	{"ASYA KATILIM", "asyakatilim"},
	{"GARANTI", "garanti"},
	{"IS BANKASI", "isbank"},
	{"ISBANK", "isbank"},
	{"AKTIF", "aktif"},
	{"AKBANK", "akbank"},
	{"YAPI VE KREDI", "yapikredi"},
	{"YAPI KREDI", "yapikredi"},
	{"ZIRAAT", "ziraat"},
	{"VAKIFLAR", "vakifbank"},
	{"VAKIFBANK", "vakifbank"},
	{"HALK", "halkbank"},
	{"DENIZBANK", "denizbank"},
	{"QNB", "qnb"},
	{"FINANSBANK", "qnb"},
	{"ENPARA", "qnb"},
	{"TURK EKONOMI", "teb"},
	{"TEB", "teb"},
	{"ING BANK", "ing"},
	{"ING", "ing"},
	{"SEKERBANK", "sekerbank"},
	{"HSBC", "hsbc"},
	{"ODEA", "odeabank"},
	{"FIBABANKA", "fibabanka"},
	{"ANADOLUBANK", "anadolubank"},
	{"ALTERNATIF", "alternatifbank"},
	{"BURGAN", "burgan"},
	{"ICBC", "icbc"},
	{"CITIBANK", "citibank"},
	{"PAPARA", "papara"},
	{"SIPAY", "sipay"},
	{"TURK ELEKTRONIK PARA", "param"},
	{"TURKCELL ODEME", "paycell"},
	{"ININAL", "ininal"},
	{"PALADYUM", "paladyum"},
	{"BIRLESIK ODEME", "birlesikodeme"},
	{"IKTISAT", "iktisat"},
	{"GOLDEN GLOBAL", "goldenglobal"},
	{"TOPRAKBANK", "toprakbank"},
}

// IssuerKeyFromName veri kaynağındaki banka adından issuer_key üretir ("" = bilinmeyen).
func IssuerKeyFromName(name string) string {
	n := strings.ToUpper(strings.TrimSpace(name))
	// Türkçe karakterleri sadeleştir
	n = strings.NewReplacer("İ", "I", "Ş", "S", "Ğ", "G", "Ü", "U", "Ö", "O", "Ç", "C").Replace(n)
	// "ING" gibi kısa anahtarların yanlış eşleşmesini önlemek için kelime sınırı kontrolü
	for _, r := range issuerRules {
		if !strings.Contains(n, r.contains) {
			continue
		}
		if len(r.contains) <= 3 && !hasWord(n, r.contains) {
			continue
		}
		return r.key
	}
	return ""
}

func hasWord(s, w string) bool {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') }) {
		if f == w {
			return true
		}
	}
	return false
}
