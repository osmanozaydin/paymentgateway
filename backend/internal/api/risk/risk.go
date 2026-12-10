// Package risk, ödeme yönlendirilmeden önce çalışan üye işyeri tanımlı risk kurallarını içerir:
// kara liste (BIN, IP, e-posta, ülke kaynağı), hız sınırı (aynı kart/IP/e-posta ile kısa sürede çok deneme)
// ve 3D karar yönetimi (belirli ödemelerde 3D Secure zorunlu).
package risk

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	ActionBlock      = "block"
	ActionRequire3DS = "require_3ds"
)

// Conditions boş alan = "fark etmez". Tüm dolu alanlar birlikte sağlanmalıdır.
type Conditions struct {
	BINs       []string `json:"bins,omitempty"`       // kart numarası öneki (6–8 hane)
	IPs        []string `json:"ips,omitempty"`        // tek IP veya CIDR (192.0.2.0/24)
	Emails     []string `json:"emails,omitempty"`     // tam adres veya "@alanadi.com"
	Origins    []string `json:"origins,omitempty"`    // domestic | foreign
	Brands     []string `json:"brands,omitempty"`     // visa | mastercard | troy | amex
	CardTypes  []string `json:"cardTypes,omitempty"`  // credit | debit | prepaid
	Currencies []string `json:"currencies,omitempty"` // TRY | USD | EUR | GBP
	MinAmount  *int64   `json:"minAmount,omitempty"`  // kuruş
	MaxAmount  *int64   `json:"maxAmount,omitempty"`
}

// Velocity: aynı anahtarla pencere içinde en az Max ödeme denemesi yapılmışsa kural tetiklenir.
type Velocity struct {
	Key           string `json:"key"` // card | ip | email
	Max           int    `json:"max"`
	WindowMinutes int    `json:"windowMinutes"`
}

type Rule struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Priority   int        `json:"priority"`
	Active     bool       `json:"active"`
	Action     string     `json:"action"`
	Conditions Conditions `json:"conditions"`
	Velocity   *Velocity  `json:"velocity,omitempty"`
	Hits       int64      `json:"hits"`
	LastHitAt  *time.Time `json:"lastHitAt,omitempty"`
}

// Input bir ödemenin risk değerlendirme girdisidir (tam kart numarası içermez).
type Input struct {
	Mode     string
	BIN      string // kartın ilk 8 hanesi (BIN kuralları için)
	KeyBIN   string // ödeme kaydında saklanan BIN (hız sınırı sayacı bununla eşleşir)
	Last4    string
	Brand    string
	CardType string
	Origin   string
	Currency string
	Amount   int64
	IP       string
	Email    string
}

// Decision değerlendirmenin sonucudur. Action boşsa ödeme olağan akışla devam eder.
type Decision struct {
	Action   string `json:"action,omitempty"`
	RuleID   string `json:"ruleId,omitempty"`
	RuleName string `json:"ruleName,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

func (c Conditions) matches(in Input) (bool, string) {
	var why []string
	if len(c.BINs) > 0 {
		ok := false
		for _, b := range c.BINs {
			if b != "" && strings.HasPrefix(in.BIN, b) {
				ok, why = true, append(why, "BIN "+b)
				break
			}
		}
		if !ok {
			return false, ""
		}
	}
	if len(c.IPs) > 0 {
		if !ipMatches(c.IPs, in.IP) {
			return false, ""
		}
		why = append(why, "IP "+in.IP)
	}
	if len(c.Emails) > 0 {
		if !emailMatches(c.Emails, in.Email) {
			return false, ""
		}
		why = append(why, "e-posta "+in.Email)
	}
	in1 := func(list []string, v, label string) bool {
		if len(list) == 0 {
			return true
		}
		if slices.Contains(list, v) {
			why = append(why, label+" "+v)
			return true
		}
		return false
	}
	if !in1(c.Origins, in.Origin, "kart kaynağı") || !in1(c.Brands, in.Brand, "marka") || !in1(c.CardTypes, in.CardType, "kart türü") || !in1(c.Currencies, in.Currency, "para birimi") {
		return false, ""
	}
	if c.MinAmount != nil && in.Amount < *c.MinAmount {
		return false, ""
	}
	if c.MaxAmount != nil && in.Amount > *c.MaxAmount {
		return false, ""
	}
	if c.MinAmount != nil || c.MaxAmount != nil {
		why = append(why, "tutar aralığı")
	}
	return true, strings.Join(why, ", ")
}

func ipMatches(list []string, ip string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return false
	}
	for _, x := range list {
		x = strings.TrimSpace(x)
		if strings.Contains(x, "/") {
			if p, err := netip.ParsePrefix(x); err == nil && p.Contains(addr) {
				return true
			}
		} else if a, err := netip.ParseAddr(x); err == nil && a == addr {
			return true
		}
	}
	return false
}

func emailMatches(list []string, email string) bool {
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" {
		return false
	}
	for _, x := range list {
		x = strings.ToLower(strings.TrimSpace(x))
		if x == e || (strings.HasPrefix(x, "@") && strings.HasSuffix(e, x)) {
			return true
		}
	}
	return false
}

// Counter hız sınırı için yakın dönem deneme sayısını verir.
type Counter interface {
	CountRecent(ctx context.Context, merchantID, mode, key string, in Input, since time.Time) (int, error)
}

// Evaluate kuralları öncelik sırasıyla değerlendirir; ilk tetiklenen kural kazanır.
// Hız sınırı sayacı hata verirse kural tetiklenmiş sayılmaz (kesinti yüzünden ödeme engellenmez).
func Evaluate(ctx context.Context, rules []Rule, counter Counter, merchantID string, in Input, now time.Time) Decision {
	sorted := append([]Rule{}, rules...)
	slices.SortStableFunc(sorted, func(a, b Rule) int { return a.Priority - b.Priority })
	for _, r := range sorted {
		if !r.Active {
			continue
		}
		ok, why := r.Conditions.matches(in)
		if !ok {
			continue
		}
		if v := r.Velocity; v != nil && v.Max > 0 && v.WindowMinutes > 0 {
			if counter == nil || velocityValue(v.Key, in) == "" {
				continue
			}
			n, err := counter.CountRecent(ctx, merchantID, in.Mode, v.Key, in, now.Add(-time.Duration(v.WindowMinutes)*time.Minute))
			if err != nil || n < v.Max {
				continue
			}
			label := map[string]string{"card": "aynı kartla", "ip": "aynı IP'den", "email": "aynı e-postayla"}[v.Key]
			why = strings.TrimPrefix(why+", ", ", ") + label + " son " + itoa(v.WindowMinutes) + " dakikada " + itoa(n) + " deneme"
		}
		return Decision{Action: r.Action, RuleID: r.ID, RuleName: r.Name, Reason: why}
	}
	return Decision{}
}

func velocityValue(key string, in Input) string {
	switch key {
	case "card":
		if in.KeyBIN != "" && in.Last4 != "" {
			return in.KeyBIN + in.Last4
		}
	case "ip":
		return in.IP
	case "email":
		return in.Email
	}
	return ""
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// ruleCache üye işyeri başına kural listesini kısa süre önbellekte tutar.
type ruleCache struct {
	mu   sync.Mutex
	data map[string]cached
}

type cached struct {
	rules   []Rule
	expires time.Time
}
