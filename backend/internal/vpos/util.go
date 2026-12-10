package vpos

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"context"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ---------- Hash / HMAC ----------

func MD5Hex(s string) string  { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
func SHA1Hex(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
func SHA1B64(s string) string {
	h := sha1.Sum([]byte(s))
	return base64.StdEncoding.EncodeToString(h[:])
}
func SHA256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
func SHA256B64(s string) string {
	h := sha256.Sum256([]byte(s))
	return base64.StdEncoding.EncodeToString(h[:])
}
func SHA512Hex(s string) string {
	h := sha512.Sum512([]byte(s))
	return hex.EncodeToString(h[:])
}
func SHA512B64(s string) string {
	h := sha512.Sum512([]byte(s))
	return base64.StdEncoding.EncodeToString(h[:])
}
func HMACSHA256Hex(key, data string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(data))
	return hex.EncodeToString(m.Sum(nil))
}
func HMACSHA256B64(key, data string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}
func HMACSHA512B64(key, data string) string {
	m := hmac.New(sha512.New, []byte(key))
	m.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// SafeEqual sabit zamanlı karşılaştırma.
func SafeEqual(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// SafeEqualFold büyük/küçük harf duyarsız (hex çıktıları için) sabit zamanlı karşılaştırma.
func SafeEqualFold(a, b string) bool { return SafeEqual(strings.ToLower(a), strings.ToLower(b)) }

// ---------- Money ----------

// Decimal 1234 -> "12.34"
func Decimal(minor int64) string {
	neg := minor < 0
	if neg {
		minor = -minor
	}
	s := fmt.Sprintf("%d.%02d", minor/100, minor%100)
	if neg {
		return "-" + s
	}
	return s
}

// DecimalComma 1234 -> "12,34"
func DecimalComma(minor int64) string { return strings.Replace(Decimal(minor), ".", ",", 1) }

// ParseMinor "12.34" | "12,34" | "1.234,56" -> 1234
func ParseMinor(v string) int64 {
	s := strings.TrimSpace(v)
	if s == "" {
		return 0
	}
	if strings.Contains(s, ",") && strings.Contains(s, ".") {
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			s = strings.ReplaceAll(s, ".", "")
			s = strings.Replace(s, ",", ".", 1)
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	} else if strings.Contains(s, ",") {
		s = strings.Replace(s, ",", ".", 1)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	if f < 0 {
		return int64(f*100 - 0.5)
	}
	return int64(f*100 + 0.5)
}

// ParseMinorInt zaten kuruş cinsinden tamsayı metnini okur: "1234" -> 1234 (ondalık içermez).
func ParseMinorInt(v string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	return n
}

// MinorStr tamsayı kuruş metni: 1234 -> "1234"
func MinorStr(minor int64) string { return strconv.FormatInt(minor, 10) }

var currencyNum = map[Currency]string{TRY: "949", USD: "840", EUR: "978", GBP: "826"}

// ISONum para biriminin ISO-4217 sayısal kodu.
func ISONum(c Currency) string { return currencyNum[c] }

// ---------- Text ----------

var trFold = strings.NewReplacer("ç", "c", "Ç", "C", "ğ", "g", "Ğ", "G", "ı", "i", "İ", "I", "ö", "o", "Ö", "O", "ş", "s", "Ş", "S", "ü", "u", "Ü", "U")

// ASCIIFold Türkçe karakterleri sadeleştirir, ASCII dışını atar (eski bankalar için).
func ASCIIFold(s string) string {
	s = trFold.Replace(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r <= 0x7E {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var nonDigit = regexp.MustCompile(`\D+`)

func DigitsOnly(s string) string { return nonDigit.ReplaceAllString(s, "") }

// MaskPAN "411111******1111"
func MaskPAN(pan string) string {
	d := DigitsOnly(pan)
	if len(d) < 10 {
		return strings.Repeat("*", len(d))
	}
	return d[:6] + strings.Repeat("*", len(d)-10) + d[len(d)-4:]
}

// Luhn kart numarası doğrulaması.
func Luhn(num string) bool {
	d := DigitsOnly(num)
	if len(d) < 12 || len(d) > 19 {
		return false
	}
	sum, alt := 0, false
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if alt {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		alt = !alt
	}
	return sum%10 == 0
}

const alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// RandomAlnum kriptografik rastgele A-Z0-9 dizgesi.
func RandomAlnum(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alnum[int(b[i])%len(alnum)]
	}
	return string(b)
}

// NewOrderID bankalara gönderilen benzersiz sipariş kodu (20 karakter): "PG" + zaman + rastgele.
func NewOrderID() string {
	ts := strings.ToUpper(strconv.FormatInt(time.Now().UnixMilli(), 36))
	return ("PG" + ts + RandomAlnum(20))[:20]
}

// NatCaseCompare PHP strnatcasecmp eşdeğeri (NestPay hash sıralaması).
func NatCaseCompare(a, b string) int {
	ta, tb := natTokens(strings.ToLower(a)), natTokens(strings.ToLower(b))
	for i := 0; i < len(ta) && i < len(tb); i++ {
		x, y := ta[i], tb[i]
		xd, yd := isDigitTok(x), isDigitTok(y)
		if xd && yd {
			xn, _ := strconv.ParseUint(x, 10, 64)
			yn, _ := strconv.ParseUint(y, 10, 64)
			if xn != yn {
				if xn < yn {
					return -1
				}
				return 1
			}
		} else if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return len(ta) - len(tb)
}

func isDigitTok(s string) bool { return s != "" && unicode.IsDigit(rune(s[0])) }

func natTokens(s string) []string {
	var out []string
	start := 0
	for i := 1; i <= len(s); i++ {
		if i == len(s) || unicode.IsDigit(rune(s[i])) != unicode.IsDigit(rune(s[i-1])) {
			out = append(out, s[start:i])
			start = i
		}
	}
	return out
}

// SortedKeys map anahtarlarını verilen karşılaştırıcıyla sıralar.
func SortedKeys(m map[string]string, cmp func(a, b string) int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return cmp(keys[i], keys[j]) < 0 })
	return keys
}

// ---------- HTML / form ----------

// AutoPostHTML tarayıcıyı bankaya POST ile yönlendiren, kendiliğinden gönderilen form sayfası.
func AutoPostHTML(action string, fields map[string]string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="tr"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Bankaya yönlendiriliyorsunuz</title></head>`)
	b.WriteString(`<body onload="document.forms[0].submit()"><form method="POST" action="` + html.EscapeString(action) + `">`)
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(`<input type="hidden" name="` + html.EscapeString(k) + `" value="` + html.EscapeString(fields[k]) + `">`)
	}
	b.WriteString(`<noscript><button type="submit">Devam</button></noscript></form></body></html>`)
	return b.String()
}

// FormEncode url-encoded gövde (anahtar sırası korunmaz; sıralı çıktı için Values kullanın).
func FormEncode(m map[string]string) string {
	v := url.Values{}
	for k, val := range m {
		v.Set(k, val)
	}
	return v.Encode()
}

// FormFields form verisini map'e çevirir.
func ParseForm(s string) map[string]string {
	out := map[string]string{}
	v, _ := url.ParseQuery(s)
	for k := range v {
		out[k] = v.Get(k)
	}
	return out
}

// ---------- Sonuç yardımcıları ----------

func Approved(r TxResult) *TxResult {
	r.Status = StatusApproved
	return &r
}
func Declined(msg, code string, r TxResult) *TxResult {
	r.Status, r.ErrorKind, r.Message, r.Code = StatusDeclined, ErrDeclined, msg, code
	return &r
}
func Failure(kind ErrorKind, msg, code string, r TxResult) *TxResult {
	r.Status, r.ErrorKind, r.Message, r.Code = StatusError, kind, msg, code
	r.Retryable = kind == ErrTechnical
	return &r
}
func Unsupported(op string) *TxResult {
	return Failure(ErrUnsupported, "Bu sağlayıcıda '"+op+"' işlemi desteklenmiyor", "UNSUPPORTED", TxResult{})
}

// FromError bir Go hatasını standart TxResult'a çevirir.
//
// Belirsiz sonuç (Ambiguous): istek bankaya ulaşmış olabilir ama yanıt alınamadı/çözülemedi (zaman aşımı, 5xx, bozuk yanıt).
// Bu durumda başka bir POS'a failover YAPILMAZ (çifte çekim riski); önce işlem sorgulanır.
func FromError(err error) *TxResult {
	var ce *ConfigError
	var ne *NetError
	switch {
	case asConfig(err, &ce):
		return Failure(ErrConfig, ce.Msg, "CONFIG", TxResult{})
	case errors.As(err, &ne) && !ne.Sent:
		return Failure(ErrTechnical, err.Error(), "CONNECT", TxResult{}) // Retryable=true: istek hiç gitmedi
	case errors.As(err, &ne):
		r := Failure(ErrTechnical, err.Error(), "TIMEOUT", TxResult{})
		r.Retryable, r.Ambiguous = false, true
		return r
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		r := Failure(ErrTechnical, err.Error(), "TIMEOUT", TxResult{})
		r.Retryable, r.Ambiguous = false, true
		return r
	default:
		r := Failure(ErrTechnical, err.Error(), "ADAPTER_ERROR", TxResult{})
		r.Retryable, r.Ambiguous = false, true
		return r
	}
}

func asConfig(err error, target **ConfigError) bool {
	for err != nil {
		if ce, ok := err.(*ConfigError); ok {
			*target = ce
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

var authErrorWords = []string{"hash", "token", "mac ", "imza", "signature", "yetki", "unauthor", "kullanıcı", "kullanici", "username", "user name", "şifre", "sifre",
	"password", "parola", "kimlik", "credential", "guid", "merchant", "üye işyeri", "uye isyeri", "terminal", "client", "api key", "apikey"}

// LooksLikeAuthError sağlayıcının sorgu hatası metninin kimlik/yetki hatası olup olmadığını tahmin eder
// ("sipariş bulunamadı" ile "kimlik bilgisi hatalı" yanıtlarını ayırmak için; panelde "Doğrula" bu ayrıma dayanır).
func LooksLikeAuthError(texts ...string) bool {
	s := strings.ToLower(strings.Join(texts, " ") + " ")
	if strings.Contains(s, "bulunamad") || strings.Contains(s, "not found") || strings.Contains(s, "notfound") {
		return false
	}
	for _, w := range authErrorWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// ---------- Redaction ----------

var sensitiveKey = regexp.MustCompile(`(?i)pass|pwd|secret|key|cvv|cvc|cv2|^pan$|cardnumber|card_number|cardno|^number$|expir|token|hash|store|signature|authorization|inquiryvalue|identityno`)

// Redact ham yanıtlardaki hassas alanları maskeler.
func Redact(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch t := v.(type) {
		case map[string]any:
			out[k] = Redact(t)
		case string:
			if sensitiveKey.MatchString(k) {
				out[k] = "***"
			} else {
				out[k] = t
			}
		default:
			out[k] = v
		}
	}
	return out
}

// RedactStrings map[string]string için Redact.
func RedactStrings(m map[string]string) map[string]any {
	a := make(map[string]any, len(m))
	for k, v := range m {
		a[k] = v
	}
	return Redact(a)
}
