// Package routing, ödemenin hangi sanal POS'a (ve hangi sırayla) gideceğini belirleyen kural motorunu içerir.
package routing

import (
	"math"
	"math/rand/v2"
	"slices"
	"sort"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/vpos"
)

// Conditions bir kuralın hangi ödemelere uygulanacağını belirler. Boş alan = "fark etmez".
type Conditions struct {
	Issuers        []string `json:"issuers,omitempty"`    // kart çıkaran banka anahtarları (garanti, isbank ...)
	CardTypes      []string `json:"cardTypes,omitempty"`  // credit | debit | prepaid
	Origins        []string `json:"origins,omitempty"`    // domestic | foreign
	Brands         []string `json:"brands,omitempty"`     // visa | mastercard | troy | amex ...
	Currencies     []string `json:"currencies,omitempty"` // TRY | USD | EUR | GBP
	MinAmount      *int64   `json:"minAmount,omitempty"`  // kuruş
	MaxAmount      *int64   `json:"maxAmount,omitempty"`
	MinInstallment *int     `json:"minInstallment,omitempty"`
	MaxInstallment *int     `json:"maxInstallment,omitempty"`
}

// Step aday hesap üreten bir adımdır.
//
//	issuer_bank : kartı çıkaran bankanın kendi POS'u (varsa)
//	account     : belirli bir hesap
//	priority    : öncelik sırasına göre (accountIds ile daraltılabilir)
//	lowest_cost : en düşük komisyon (accountIds ile daraltılabilir)
//	weighted    : ağırlığa göre dağıtım / yük dengeleme (accountIds ile daraltılabilir)
//	success_rate: son 24 saatteki onay oranı en yüksek hesap önce (Bayes düzeltmeli; accountIds ile daraltılabilir)
type Step struct {
	Type       string   `json:"type"`
	AccountID  string   `json:"accountId,omitempty"`
	AccountIDs []string `json:"accountIds,omitempty"`
}

var StepTypes = []string{"issuer_bank", "account", "priority", "lowest_cost", "weighted", "success_rate"}

// Failover hata sonrası sıradaki adaya geçiş ayarıdır.
type Failover struct {
	Enabled     bool `json:"enabled"`
	MaxAttempts int  `json:"maxAttempts"`
	// RetryDeclines: POS/acquirer kaynaklı geçici redde (kart bankasına ulaşılamadı, sistem hatası, işlem bu terminale
	// kapalı) ödeme bir kez sıradaki POS'ta denenir. Kart kaynaklı kesin redler asla tekrarlanmaz. Boşsa açık sayılır.
	RetryDeclines *bool `json:"retryDeclines,omitempty"`
}

// RetriesDeclines geçici redde yeniden denemenin açık olup olmadığını söyler (varsayılan: açık).
func (f Failover) RetriesDeclines() bool { return f.RetryDeclines == nil || *f.RetryDeclines }

// Rule kayıtlı bir yönlendirme kuralıdır.
type Rule struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Priority   int        `json:"priority"`
	Active     bool       `json:"active"`
	Conditions Conditions `json:"conditions"`
	Steps      []Step     `json:"steps"`
	Failover   Failover   `json:"failover"`
}

// Query bir ödemenin yönlendirme girdisidir.
type Query struct {
	Card        vpos.CardInfo
	Currency    string
	Amount      int64
	Installment int
	Secure      bool
	Capability  vpos.Capability
	// IgnoreSecure: ödeme olmayan işlemlerde 3D politikası denetlenmez.
	IgnoreSecure bool
	// SuccessStats: hesap kimliği → yakın dönem onay istatistiği (success_rate adımı için; boş olabilir).
	SuccessStats map[string]SuccessStat
}

// Candidate sıralı aday listesindeki bir hesaptır.
type Candidate struct {
	Account    *accounts.Runtime
	Rate       accounts.Rate
	HasRate    bool
	Commission int64 // kuruş (HasRate ise anlamlı)
	Reason     string
	// SuccessRate: success_rate adımında hesaplanan düzeltilmiş onay oranı (0–1).
	SuccessRate float64
}

// Decision motorun kararıdır.
type Decision struct {
	RuleID     string
	RuleName   string
	Candidates []Candidate
	// MaxAttempts: failover dahil en fazla kaç aday denenecek.
	MaxAttempts int
	// RetryDeclines: geçici redde (vpos.DeclineSoft) sıradaki adaya bir kez geçilir.
	RetryDeclines bool
}

func (c Conditions) matches(q Query) bool {
	if len(c.Issuers) > 0 && !slices.Contains(c.Issuers, q.Card.IssuerKey) {
		return false
	}
	if len(c.CardTypes) > 0 && !slices.Contains(c.CardTypes, q.Card.Type) {
		return false
	}
	if len(c.Origins) > 0 && !slices.Contains(c.Origins, q.Card.Origin) {
		return false
	}
	if len(c.Brands) > 0 && !slices.Contains(c.Brands, q.Card.Brand) {
		return false
	}
	if len(c.Currencies) > 0 && !slices.Contains(c.Currencies, q.Currency) {
		return false
	}
	if c.MinAmount != nil && q.Amount < *c.MinAmount {
		return false
	}
	if c.MaxAmount != nil && q.Amount > *c.MaxAmount {
		return false
	}
	if c.MinInstallment != nil && q.Installment < *c.MinInstallment {
		return false
	}
	if c.MaxInstallment != nil && q.Installment > *c.MaxInstallment {
		return false
	}
	return true
}

// Select ödeme için sıralı aday hesap listesini üretir. Kurallar öncelik sırasıyla değerlendirilir; koşulları tutan ilk
// ve en az bir aday üreten kural kazanır. Hiçbir kural aday üretmezse tüm uygun hesaplar öncelik sırasıyla döner.
func Select(rules []Rule, runtime []*accounts.Runtime, q Query) Decision {
	elig := make([]*accounts.Runtime, 0, len(runtime))
	for _, rt := range runtime {
		if ok, _ := rt.Eligible(accounts.Eligibility{
			Currency: q.Currency, Amount: q.Amount, Secure: q.Secure, CardType: q.Card.Type, Origin: q.Card.Origin,
			Installment: q.Installment, Capability: q.Capability, IgnoreSecure: q.IgnoreSecure,
		}); ok {
			elig = append(elig, rt)
		}
	}

	sorted := append([]Rule{}, rules...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Priority < sorted[j].Priority })
	for _, r := range sorted {
		if !r.Active || !r.Conditions.matches(q) {
			continue
		}
		cands := runSteps(r.Steps, elig, q)
		if len(cands) == 0 {
			continue
		}
		max := 1
		if r.Failover.Enabled {
			max = r.Failover.MaxAttempts
			if max < 1 {
				max = 3
			}
		}
		if max > len(cands) {
			max = len(cands)
		}
		return Decision{RuleID: r.ID, RuleName: r.Name, Candidates: cands, MaxAttempts: max, RetryDeclines: r.Failover.Enabled && r.Failover.RetriesDeclines()}
	}

	// Varsayılan: öncelik sırası.
	cands := stepPriority(elig, nil, q, "varsayılan: öncelik sırası")
	max := len(cands)
	if max > 3 {
		max = 3
	}
	return Decision{RuleName: "(varsayılan)", Candidates: cands, MaxAttempts: max, RetryDeclines: true}
}

func runSteps(steps []Step, elig []*accounts.Runtime, q Query) []Candidate {
	var out []Candidate
	seen := map[string]bool{}
	add := func(cs []Candidate) {
		for _, c := range cs {
			if !seen[c.Account.ID()] {
				seen[c.Account.ID()] = true
				out = append(out, c)
			}
		}
	}
	for _, s := range steps {
		switch s.Type {
		case "issuer_bank":
			var subset []*accounts.Runtime
			for _, rt := range elig {
				if q.Card.IssuerKey != "" && rt.Def.IssuerKey == q.Card.IssuerKey {
					subset = append(subset, rt)
				}
			}
			add(stepLowestCost(subset, nil, q, "kartın kendi bankası"))
		case "account":
			for _, rt := range elig {
				if rt.ID() == s.AccountID {
					add(mk([]*accounts.Runtime{rt}, q, "sabit hesap"))
				}
			}
		case "priority":
			add(stepPriority(elig, s.AccountIDs, q, "öncelik sırası"))
		case "lowest_cost":
			add(stepLowestCost(elig, s.AccountIDs, q, "en düşük komisyon"))
		case "weighted":
			add(stepWeighted(elig, s.AccountIDs, q))
		case "success_rate":
			add(stepSuccessRate(elig, s.AccountIDs, q))
		}
	}
	return out
}

func restrict(elig []*accounts.Runtime, ids []string) []*accounts.Runtime {
	if len(ids) == 0 {
		return elig
	}
	var out []*accounts.Runtime
	for _, rt := range elig {
		if slices.Contains(ids, rt.ID()) {
			out = append(out, rt)
		}
	}
	return out
}

func mk(list []*accounts.Runtime, q Query, reason string) []Candidate {
	out := make([]Candidate, 0, len(list))
	for _, rt := range list {
		c := Candidate{Account: rt, Reason: reason}
		if r, ok := rt.Rate(q.Card.Type, q.Card.Origin, q.Installment); ok {
			c.Rate, c.HasRate, c.Commission = r, true, accounts.Commission(q.Amount, r)
		}
		out = append(out, c)
	}
	return out
}

func stepPriority(elig []*accounts.Runtime, ids []string, q Query, reason string) []Candidate {
	list := append([]*accounts.Runtime{}, restrict(elig, ids)...)
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Account.Priority != list[j].Account.Priority {
			return list[i].Account.Priority < list[j].Account.Priority
		}
		return list[i].Account.Name < list[j].Account.Name
	})
	return mk(list, q, reason)
}

func stepLowestCost(elig []*accounts.Runtime, ids []string, q Query, reason string) []Candidate {
	cands := mk(restrict(elig, ids), q, reason)
	sort.SliceStable(cands, func(i, j int) bool {
		ci, cj := costOf(cands[i]), costOf(cands[j])
		if ci != cj {
			return ci < cj
		}
		return cands[i].Account.Account.Priority < cands[j].Account.Account.Priority
	})
	return cands
}

// costOf komisyonu tanımsız hesapları en sona iter.
func costOf(c Candidate) int64 {
	if !c.HasRate {
		return math.MaxInt64
	}
	return c.Commission
}

// stepWeighted ağırlıklı rastgele sıralama üretir (Efraimidis–Spirakis): anahtar = u^(1/w), büyükten küçüğe.
func stepWeighted(elig []*accounts.Runtime, ids []string, q Query) []Candidate {
	list := restrict(elig, ids)
	type kv struct {
		rt  *accounts.Runtime
		key float64
	}
	var ks []kv
	for _, rt := range list {
		w := rt.Account.Weight
		if w <= 0 {
			continue // ağırlığı 0 olan hesap yük dengelemeye katılmaz
		}
		ks = append(ks, kv{rt, math.Pow(rand.Float64(), 1/float64(w))})
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i].key > ks[j].key })
	out := make([]*accounts.Runtime, len(ks))
	for i, k := range ks {
		out[i] = k.rt
	}
	return mk(out, q, "ağırlıklı dağıtım")
}
