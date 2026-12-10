package routing

import (
	"testing"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/vpos"
)

func rt(id, issuer string, priority, weight int, rates ...accounts.Rate) *accounts.Runtime {
	return accounts.NewRuntime(
		accounts.Account{ID: id, Name: id, Status: "active", Priority: priority, Weight: weight, Currencies: []string{"TRY"}, SecureMode: "optional"},
		vpos.Definition{Code: id, IssuerKey: issuer, MaxInstallment: 12, Capabilities: vpos.AllCapabilities}, nil, rates)
}

func rate(card, origin string, inst int, pct float64) accounts.Rate {
	return accounts.Rate{CardType: card, Origin: origin, Installment: inst, Rate: pct}
}

func ids(d Decision) []string {
	var out []string
	for _, c := range d.Candidates {
		out = append(out, c.Account.ID())
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestIssuerBankThenFallbackAccount(t *testing.T) {
	garanti := rt("acc_garanti", "garanti", 10, 1)
	isbank := rt("acc_isbank", "isbank", 20, 1)
	iyz := rt("acc_iyzico", "", 30, 1)
	rules := []Rule{{ID: "r1", Name: "Kendi bankası", Priority: 1, Active: true,
		Steps: []Step{{Type: "issuer_bank"}, {Type: "account", AccountID: "acc_iyzico"}}, Failover: Failover{Enabled: true, MaxAttempts: 3}}}
	all := []*accounts.Runtime{garanti, isbank, iyz}

	d := Select(rules, all, Query{Card: vpos.CardInfo{IssuerKey: "garanti", Type: "credit", Origin: "domestic"}, Currency: "TRY", Amount: 10000, Installment: 1})
	if !eq(ids(d), []string{"acc_garanti", "acc_iyzico"}) {
		t.Fatalf("kendi banka + yedek bekleniyordu: %v", ids(d))
	}
	// Garanti POS'u olmayan bir bankanın kartı: sadece yedek hesap
	d = Select(rules, all, Query{Card: vpos.CardInfo{IssuerKey: "denizbank", Type: "credit", Origin: "domestic"}, Currency: "TRY", Amount: 10000, Installment: 1})
	if !eq(ids(d), []string{"acc_iyzico"}) {
		t.Fatalf("yalnızca yedek hesap bekleniyordu: %v", ids(d))
	}
}

func TestLowestCostOrdersByCommission(t *testing.T) {
	a := rt("a", "", 1, 1, rate("credit", "domestic", 3, 2.10))
	b := rt("b", "", 2, 1, rate("credit", "domestic", 3, 1.75))
	c := rt("c", "", 3, 1, rate("credit", "domestic", 3, 1.75))
	rules := []Rule{{ID: "r", Priority: 1, Active: true, Steps: []Step{{Type: "lowest_cost"}}, Failover: Failover{Enabled: true, MaxAttempts: 2}}}
	d := Select(rules, []*accounts.Runtime{a, b, c}, Query{Card: vpos.CardInfo{Type: "credit", Origin: "domestic"}, Currency: "TRY", Amount: 100000, Installment: 3})
	if !eq(ids(d), []string{"b", "c", "a"}) { // eşit maliyette önceliğe göre
		t.Fatalf("en ucuz sıralaması hatalı: %v", ids(d))
	}
	if d.MaxAttempts != 2 {
		t.Fatalf("failover max=2 bekleniyordu: %d", d.MaxAttempts)
	}
	if d.Candidates[0].Commission != 1750 {
		t.Fatalf("komisyon 1750 kuruş bekleniyordu: %d", d.Candidates[0].Commission)
	}
}

func TestInstallmentAndCardTypeEligibilityFollowsRateTable(t *testing.T) {
	// Yalnızca kredi/yurt içi tanımlı hesap: debit kartı veya tanımsız taksit kabul edilmez.
	onlyCredit := rt("credit_only", "", 1, 1, rate("credit", "domestic", 1, 1.5), rate("credit", "domestic", 3, 2.0))
	both := rt("both", "", 2, 1, rate("credit", "domestic", 1, 1.6), rate("debit", "domestic", 1, 0.9))
	rules := []Rule{}
	d := Select(rules, []*accounts.Runtime{onlyCredit, both}, Query{Card: vpos.CardInfo{Type: "debit", Origin: "domestic"}, Currency: "TRY", Amount: 5000, Installment: 1})
	if !eq(ids(d), []string{"both"}) {
		t.Fatalf("debit için yalnızca 'both' bekleniyordu: %v", ids(d))
	}
	d = Select(rules, []*accounts.Runtime{onlyCredit, both}, Query{Card: vpos.CardInfo{Type: "credit", Origin: "domestic"}, Currency: "TRY", Amount: 5000, Installment: 3})
	if !eq(ids(d), []string{"credit_only"}) {
		t.Fatalf("3 taksit için yalnızca credit_only bekleniyordu: %v", ids(d))
	}
	d = Select(rules, []*accounts.Runtime{onlyCredit, both}, Query{Card: vpos.CardInfo{Type: "credit", Origin: "foreign"}, Currency: "TRY", Amount: 5000, Installment: 1})
	if len(d.Candidates) != 0 {
		t.Fatalf("yabancı kart için aday olmamalı: %v", ids(d))
	}
}

func TestRuleConditionsAndPriorityOrder(t *testing.T) {
	a := rt("a", "", 1, 1)
	b := rt("b", "", 2, 1)
	foreign := Rule{ID: "f", Name: "Yabancı kart", Priority: 1, Active: true, Conditions: Conditions{Origins: []string{"foreign"}}, Steps: []Step{{Type: "account", AccountID: "b"}}}
	def := Rule{ID: "d", Name: "Genel", Priority: 100, Active: true, Steps: []Step{{Type: "account", AccountID: "a"}}}
	all := []*accounts.Runtime{a, b}
	d := Select([]Rule{def, foreign}, all, Query{Card: vpos.CardInfo{Origin: "foreign", Type: "credit"}, Currency: "TRY", Amount: 100, Installment: 1})
	if d.RuleID != "f" || !eq(ids(d), []string{"b"}) {
		t.Fatalf("yabancı kart kuralı bekleniyordu: %+v %v", d.RuleID, ids(d))
	}
	d = Select([]Rule{def, foreign}, all, Query{Card: vpos.CardInfo{Origin: "domestic", Type: "credit"}, Currency: "TRY", Amount: 100, Installment: 1})
	if d.RuleID != "d" {
		t.Fatalf("genel kural bekleniyordu: %+v", d.RuleID)
	}
	// pasif kural atlanır
	foreign.Active = false
	d = Select([]Rule{foreign, def}, all, Query{Card: vpos.CardInfo{Origin: "foreign", Type: "credit"}, Currency: "TRY", Amount: 100, Installment: 1})
	if d.RuleID != "d" {
		t.Fatalf("pasif kural atlanmalı: %+v", d.RuleID)
	}
}

func TestNoMatchingCandidatesFallsThroughToDefault(t *testing.T) {
	a := rt("a", "", 5, 1)
	rules := []Rule{{ID: "x", Priority: 1, Active: true, Steps: []Step{{Type: "issuer_bank"}}}} // issuer POS'u yok → aday yok
	d := Select(rules, []*accounts.Runtime{a}, Query{Card: vpos.CardInfo{IssuerKey: "garanti"}, Currency: "TRY", Amount: 100, Installment: 1})
	if d.RuleID != "" || !eq(ids(d), []string{"a"}) {
		t.Fatalf("varsayılana düşmesi bekleniyordu: %+v %v", d.RuleID, ids(d))
	}
}

func TestWeightedDistributionApproximatesWeights(t *testing.T) {
	a := rt("a", "", 1, 3)
	b := rt("b", "", 1, 1)
	zero := rt("z", "", 1, 0)
	rules := []Rule{{ID: "w", Priority: 1, Active: true, Steps: []Step{{Type: "weighted"}}}}
	first := map[string]int{}
	const n = 8000
	for i := 0; i < n; i++ {
		d := Select(rules, []*accounts.Runtime{a, b, zero}, Query{Currency: "TRY", Amount: 100, Installment: 1})
		first[d.Candidates[0].Account.ID()]++
		if len(d.Candidates) != 2 {
			t.Fatalf("ağırlığı 0 olan hesap aday olmamalı: %v", ids(d))
		}
	}
	ratio := float64(first["a"]) / float64(n)
	if ratio < 0.70 || ratio > 0.80 { // beklenen 0.75
		t.Fatalf("dağılım beklenen 0.75 civarında olmalı, gelen %.3f", ratio)
	}
}

func TestSecureModeAndLimits(t *testing.T) {
	strict := rt("strict", "", 1, 1)
	strict.Account.SecureMode = "required"
	limited := rt("limited", "", 2, 1)
	max := int64(1000)
	limited.Account.MaxAmount = &max
	all := []*accounts.Runtime{strict, limited}
	d := Select(nil, all, Query{Currency: "TRY", Amount: 5000, Installment: 1, Secure: false})
	if len(d.Candidates) != 1 || d.Candidates[0].Account.ID() != "limited" && false {
		t.Logf("aday: %v", ids(d))
	}
	// 3D'siz istek: 'strict' elenir, 'limited' tutar üst limitini aştığı için elenir → aday yok
	if len(d.Candidates) != 0 {
		t.Fatalf("aday olmamalı: %v", ids(d))
	}
	d = Select(nil, all, Query{Currency: "TRY", Amount: 500, Installment: 1, Secure: true})
	if !eq(ids(d), []string{"strict", "limited"}) {
		t.Fatalf("3D ile iki hesap da uygun: %v", ids(d))
	}
}

func TestSuccessRateStep(t *testing.T) {
	a, b, c := rt("a", "", 1, 1), rt("b", "", 2, 1), rt("c", "", 3, 1)
	q := Query{Currency: "TRY", Amount: 1000, Installment: 1, Capability: vpos.CapSale, SuccessStats: map[string]SuccessStat{
		"a": {Approved: 80, Total: 100},  // %80, büyük örneklem
		"b": {Approved: 460, Total: 500}, // %92, büyük örneklem
		"c": {Approved: 3, Total: 3},     // %100 ama yalnızca 3 deneme
	}}
	d := Select([]Rule{{ID: "r", Active: true, Steps: []Step{{Type: "success_rate"}}, Failover: Failover{Enabled: true, MaxAttempts: 3}}}, []*accounts.Runtime{a, b, c}, q)
	got := []string{}
	for _, x := range d.Candidates {
		got = append(got, x.Account.ID())
	}
	if len(got) != 3 || got[0] != "b" {
		t.Fatalf("en yüksek düzeltilmiş oran önce gelmeli: %v", got)
	}
	if d.Candidates[0].SuccessRate <= d.Candidates[2].SuccessRate {
		t.Fatalf("oranlar sıralı olmalı: %+v", d.Candidates)
	}
	// İstatistik yoksa adım yine tüm adayları döndürür.
	q.SuccessStats = nil
	if d := Select([]Rule{{ID: "r", Active: true, Steps: []Step{{Type: "success_rate"}}}}, []*accounts.Runtime{a, b}, q); len(d.Candidates) != 2 {
		t.Fatalf("istatistiksiz aday sayısı: %d", len(d.Candidates))
	}
}
