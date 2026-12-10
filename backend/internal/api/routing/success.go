package routing

import (
	"context"

	"paymentgateway/internal/api/accounts"
	"sort"
	"sync"
	"time"
)

// SuccessStat bir hesabın yakın dönemdeki sonuçlanmış ödeme denemeleridir.
type SuccessStat struct {
	Approved int64 `json:"approved"`
	Total    int64 `json:"total"`
}

// StatsProvider hesap bazında başarı istatistiği sağlar (payments modülü uygular).
type StatsProvider interface {
	SuccessStats(ctx context.Context, merchantID string, since time.Time) (map[string]SuccessStat, error)
}

// SuccessWindow başarı oranı hesabında kullanılan geriye dönük süre.
const SuccessWindow = 24 * time.Hour

// priorWeight küçük örneklemde oranı üye işyerinin genel ortalamasına çeken sanal deneme sayısıdır:
// 3 denemede 3 onay alan yeni bir hesap, 500 denemede %92 onaylı bir hesabın önüne doğrudan geçmez.
const priorWeight = 20

// smoothedRate Bayes düzeltmeli onay oranı.
func smoothedRate(s SuccessStat, mean float64) float64 {
	return (float64(s.Approved) + priorWeight*mean) / (float64(s.Total) + priorWeight)
}

// industryPrior yerli kartlarda tipik onay oranıdır; üye işyerinin ortalaması az veriyle buna yakın tutulur
// (tek bir hesabın kötü geçmişi, hiç denenmemiş hesapları da kötü göstermesin).
const industryPrior = 0.85

func meanRate(stats map[string]SuccessStat) float64 {
	var a, t int64
	for _, s := range stats {
		a += s.Approved
		t += s.Total
	}
	return (float64(a) + priorWeight*industryPrior) / (float64(t) + priorWeight)
}

func stepSuccessRate(elig []*accounts.Runtime, ids []string, q Query) []Candidate {
	cands := mk(restrict(elig, ids), q, "en yüksek başarı oranı")
	mean := meanRate(q.SuccessStats)
	score := make(map[string]float64, len(cands))
	for _, c := range cands {
		score[c.Account.ID()] = smoothedRate(q.SuccessStats[c.Account.ID()], mean)
	}
	sort.SliceStable(cands, func(i, j int) bool {
		si, sj := score[cands[i].Account.ID()], score[cands[j].Account.ID()]
		if si != sj {
			return si > sj
		}
		return costOf(cands[i]) < costOf(cands[j])
	})
	for i := range cands {
		cands[i].SuccessRate = score[cands[i].Account.ID()]
	}
	return cands
}

// statsCache üye işyeri başına istatistikleri kısa süre önbellekte tutar (sıcak yolda DB sorgusu olmasın).
type statsCache struct {
	mu   sync.Mutex
	data map[string]cachedStats
}

type cachedStats struct {
	stats   map[string]SuccessStat
	expires time.Time
}

func (c *statsCache) get(ctx context.Context, p StatsProvider, merchantID string) map[string]SuccessStat {
	if p == nil {
		return nil
	}
	c.mu.Lock()
	if e, ok := c.data[merchantID]; ok && time.Now().Before(e.expires) {
		c.mu.Unlock()
		return e.stats
	}
	c.mu.Unlock()
	stats, err := p.SuccessStats(ctx, merchantID, time.Now().Add(-SuccessWindow))
	if err != nil {
		return nil // istatistik yoksa adım, ortalama orana göre (komisyon sırasıyla) çalışır
	}
	c.mu.Lock()
	if c.data == nil {
		c.data = map[string]cachedStats{}
	}
	c.data[merchantID] = cachedStats{stats: stats, expires: time.Now().Add(time.Minute)}
	c.mu.Unlock()
	return stats
}
