// Package reports, panel için özet istatistikleri (ciro, başarı oranı, komisyon, dağılımlar) ve CSV dışa aktarımı üretir.
// Tarih gruplaması Türkiye saatine (Europe/Istanbul) göredir.
package reports

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

const (
	approvedStatuses = `('captured','authorized','partially_refunded','refunded','cancelled')`
	failedStatuses   = `('declined','failed')`
	tz               = `'Europe/Istanbul'`
)

type Summary struct {
	Count          int64   `db:"count" json:"count"`
	SuccessCount   int64   `db:"success_count" json:"successCount"`
	FailedCount    int64   `db:"failed_count" json:"failedCount"`
	PendingCount   int64   `db:"pending_count" json:"pendingCount"`
	CancelledCount int64   `db:"cancelled_count" json:"cancelledCount"`
	GrossVolume    int64   `db:"gross_volume" json:"grossVolume"`
	RefundedVolume int64   `db:"refunded_volume" json:"refundedVolume"`
	NetVolume      int64   `db:"-" json:"netVolume"`
	Commission     int64   `db:"commission" json:"commission"`
	SuccessRate    float64 `db:"-" json:"successRate"`
}

type DayPoint struct {
	Day     string `db:"day" json:"day"`
	Count   int64  `db:"count" json:"count"`
	Success int64  `db:"success" json:"success"`
	Volume  int64  `db:"volume" json:"volume"`
}

type Breakdown struct {
	Key        string  `db:"key" json:"key"`
	Count      int64   `db:"count" json:"count"`
	Success    int64   `db:"success" json:"success"`
	Volume     int64   `db:"volume" json:"volume"`
	Commission int64   `db:"commission" json:"commission"`
	Rate       float64 `db:"-" json:"successRate"`
}

type Report struct {
	Summary    Summary     `json:"summary"`
	Daily      []DayPoint  `json:"daily"`
	Providers  []Breakdown `json:"providers"`
	CardTypes  []Breakdown `json:"cardTypes"`
	Origins    []Breakdown `json:"origins"`
	Installs   []Breakdown `json:"installments"`
	Issuers    []Breakdown `json:"issuers"`
	Merchants  []Breakdown `json:"merchants,omitempty"` // yalnızca yönetici, tüm üye işyerleri
	From, To   time.Time   `json:"-"`
	PeriodFrom string      `json:"from"`
	PeriodTo   string      `json:"to"`
}

type Service struct{ db dbx.Querier }

// filter ortak WHERE koşulunu üretir.
func filter(merchantID, mode string, from, to time.Time) *dbx.Where {
	var w dbx.Where
	if merchantID != "" {
		w.Add("merchant_id = ?", merchantID)
	}
	if mode != "" {
		w.Add("mode = ?", mode)
	}
	w.Add("created_at >= ?", from)
	w.Add("created_at < ?", to)
	return &w
}

func (s *Service) Build(ctx context.Context, merchantID, mode string, from, to time.Time, withMerchants bool) (*Report, error) {
	rep := &Report{From: from, To: to, PeriodFrom: from.Format(time.RFC3339), PeriodTo: to.Format(time.RFC3339)}
	w := filter(merchantID, mode, from, to)
	cond := w.SQL()

	sum, err := dbx.One[Summary](ctx, s.db, `select count(*) as count,
		count(*) filter (where status in `+approvedStatuses+`) as success_count,
		count(*) filter (where status in `+failedStatuses+`) as failed_count,
		count(*) filter (where status in ('pending','requires_action')) as pending_count,
		count(*) filter (where status = 'cancelled') as cancelled_count,
		coalesce(sum(captured_amount) filter (where status <> 'cancelled'), 0)::bigint as gross_volume,
		coalesce(sum(refunded_amount), 0)::bigint as refunded_volume,
		coalesce(sum(commission_amount) filter (where status in ('captured','partially_refunded','refunded')), 0)::bigint as commission
		from payments where `+cond, w.Args...)
	if err != nil {
		return nil, err
	}
	sum.NetVolume = sum.GrossVolume - sum.RefundedVolume
	if done := sum.SuccessCount + sum.FailedCount; done > 0 {
		sum.SuccessRate = float64(sum.SuccessCount) / float64(done) * 100
	}
	rep.Summary = *sum

	if rep.Daily, err = dbx.Many[DayPoint](ctx, s.db, `select to_char(date_trunc('day', created_at at time zone `+tz+`), 'YYYY-MM-DD') as day, count(*) as count,
		count(*) filter (where status in `+approvedStatuses+`) as success,
		coalesce(sum(captured_amount) filter (where status <> 'cancelled'), 0)::bigint as volume
		from payments where `+cond+` group by 1 order by 1`, w.Args...); err != nil {
		return nil, err
	}
	group := func(keyExpr string) ([]Breakdown, error) {
		list, err := dbx.Many[Breakdown](ctx, s.db, `select `+keyExpr+` as key, count(*) as count,
			count(*) filter (where status in `+approvedStatuses+`) as success,
			coalesce(sum(captured_amount) filter (where status <> 'cancelled'), 0)::bigint as volume,
			coalesce(sum(commission_amount) filter (where status in ('captured','partially_refunded','refunded')), 0)::bigint as commission
			from payments where `+cond+` group by 1 order by volume desc, count desc limit 50`, w.Args...)
		for i := range list {
			list[i].Rate = rate(list[i])
		}
		return list, err
	}
	if rep.Providers, err = group(`coalesce(provider_code, '-')`); err != nil {
		return nil, err
	}
	if rep.CardTypes, err = group(`coalesce(nullif(card_type,''), '-')`); err != nil {
		return nil, err
	}
	if rep.Origins, err = group(`coalesce(nullif(card_origin,''), '-')`); err != nil {
		return nil, err
	}
	if rep.Installs, err = group(`installment::text`); err != nil {
		return nil, err
	}
	if rep.Issuers, err = group(`coalesce(nullif(card_issuer,''), '-')`); err != nil {
		return nil, err
	}
	if withMerchants {
		if rep.Merchants, err = group(`merchant_id`); err != nil {
			return nil, err
		}
	}
	return rep, nil
}

func rate(b Breakdown) float64 {
	if b.Count == 0 {
		return 0
	}
	return float64(b.Success) / float64(b.Count) * 100
}

// Module kernel.Module (migrasyon yok; payments tablosunu okur).
type Module struct {
	svc  *Service
	auth *authn.Authenticator
}

func NewModule(db dbx.Querier) *Module { return &Module{svc: &Service{db: db}} }

// Build özet raporu üretir (panel uçları ve testler için).
func (m *Module) Build(ctx context.Context, merchantID, mode string, from, to time.Time, withMerchants bool) (*Report, error) {
	return m.svc.Build(ctx, merchantID, mode, from, to, withMerchants)
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "reports" }

func period(req *http.Request) (time.Time, time.Time, string) {
	loc, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		loc = time.FixedZone("TRT", 3*3600)
	}
	q := req.URL.Query()
	now := time.Now().In(loc)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).Add(24 * time.Hour)
	from := to.Add(-30 * 24 * time.Hour)
	if t, err := time.ParseInLocation("2006-01-02", q.Get("from"), loc); err == nil {
		from = t
	}
	if t, err := time.ParseInLocation("2006-01-02", q.Get("to"), loc); err == nil {
		to = t.Add(24 * time.Hour)
	}
	return from, to, q.Get("mode")
}

// Routes:
//
//	GET /v1/me/reports/summary                           kendi özeti
//	GET /v1/admin/merchants/{mid}/reports/summary        personel: üye işyeri özeti
//	GET /v1/admin/reports/summary                        personel: tüm platform (+ üye işyeri kırılımı)
//	GET /v1/me/reports/export.csv                        işlem dışa aktarımı
func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	authn.Scoped(r, auth, "/reports", func(g *httpx.Router) {
		g.GET("/summary", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			from, to, mode := period(req)
			rep, err := m.svc.Build(req.Context(), mid, mode, from, to, false)
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, rep)
			return nil
		}, authn.Require(authn.PermReportsRead))

		g.GET("/export.csv", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			from, to, mode := period(req)
			return m.svc.exportCSV(req.Context(), w, mid, mode, from, to)
		}, authn.Require(authn.PermReportsRead))
	})

	r.GET("/v1/admin/reports/summary", func(w http.ResponseWriter, req *http.Request) error {
		from, to, mode := period(req)
		mid := req.URL.Query().Get("merchantId")
		rep, err := m.svc.Build(req.Context(), mid, mode, from, to, mid == "")
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, rep)
		return nil
	}, auth, authn.Require(authn.PermAdminPayments))
}

func (s *Service) exportCSV(ctx context.Context, w http.ResponseWriter, merchantID, mode string, from, to time.Time) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="islemler-%s.csv"`, time.Now().Format("20060102-150405")))
	_, _ = w.Write([]byte("\xef\xbb\xbf")) // Excel için UTF-8 BOM
	cw := csv.NewWriter(w)
	defer cw.Flush()
	_ = cw.Write([]string{"Tarih", "İşlem No", "Sipariş No", "Mod", "Tür", "Durum", "Tutar", "Para Birimi", "Taksit", "Tahsil Edilen", "İade Edilen", "Komisyon", "Net", "Sağlayıcı", "Kart BIN", "Kart Son4", "Marka", "Kart Türü", "Banka", "Köken", "Auth Kodu", "RRN", "Hata"})
	var wh dbx.Where
	if merchantID != "" {
		wh.Add("merchant_id = ?", merchantID)
	}
	if mode != "" {
		wh.Add("mode = ?", mode)
	}
	wh.Add("created_at >= ?", from)
	wh.Add("created_at < ?", to)
	rows, err := s.db.Query(ctx, `select created_at, id, merchant_order_id, mode, kind, status, amount, currency, installment, captured_amount, refunded_amount,
		commission_amount, net_amount, coalesce(provider_code,''), card_bin, card_last4, card_brand, card_type, card_issuer, card_origin, auth_code, rrn, error_message
		from payments where `+wh.SQL()+` order by created_at desc limit 50000`, wh.Args...)
	if err != nil {
		return httpx.Internal(err)
	}
	defer rows.Close()
	loc, _ := time.LoadLocation("Europe/Istanbul")
	for rows.Next() {
		var (
			at                                                                                           time.Time
			id, order, md, kind, status, cur, prov, bin, l4, brand, ctype, issuer, origin, auth, rrn, em string
			amount, cap, ref, com, net                                                                   int64
			inst                                                                                         int
		)
		if err := rows.Scan(&at, &id, &order, &md, &kind, &status, &amount, &cur, &inst, &cap, &ref, &com, &net, &prov, &bin, &l4, &brand, &ctype, &issuer, &origin, &auth, &rrn, &em); err != nil {
			return httpx.Internal(err)
		}
		dec := func(v int64) string { return fmt.Sprintf("%d.%02d", v/100, v%100) }
		_ = cw.Write([]string{at.In(loc).Format("2006-01-02 15:04:05"), id, order, md, kind, status, dec(amount), cur, strconv.Itoa(inst), dec(cap), dec(ref), dec(com), dec(net), prov, bin, l4, brand, ctype, issuer, origin, auth, rrn, em})
	}
	return rows.Err()
}
