// Package monitoring, platform personeline banka/ödeme kuruluşu sağlığını, cevap sürelerini ve genel sistem durumunu gösterir.
// Ayrı bir nabız kontrolü (health check) yapmaz: mevcut trafikten (payment_attempts) canlı olarak hesaplanır — banka test
// ortamına ekstra yük bindirmez, gerçek üretim davranışını yansıtır. Trafik yoksa banka "idle" (bilgi yok) görünür.
package monitoring

import (
	"context"
	"net/http"
	"time"

	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

type Service struct{ db *dbx.DB }

func NewService(db *dbx.DB) *Service { return &Service{db: db} }

// ProviderHealth bir sağlayıcının son trafiğine göre özetidir.
type ProviderHealth struct {
	Code           string     `json:"code"`
	Name           string     `json:"name"`
	Group          string     `json:"group"`
	Attempts1h     int64      `json:"attempts1h"`
	Approved1h     int64      `json:"approved1h"`
	Errors1h       int64      `json:"errors1h"`
	Declined1h     int64      `json:"declined1h"`
	Attempts24h    int64      `json:"attempts24h"`
	Approved24h    int64      `json:"approved24h"`
	Errors24h      int64      `json:"errors24h"`
	AvgLatencyMs   *float64   `json:"avgLatencyMs1h"`
	P95LatencyMs   *float64   `json:"p95LatencyMs1h"`
	LastSuccessAt  *time.Time `json:"lastSuccessAt"`
	LastErrorAt    *time.Time `json:"lastErrorAt"`
	LastAttemptAt  *time.Time `json:"lastAttemptAt"`
	Status         string     `json:"status"` // ok | degraded | down | idle
	ActiveAccounts int64      `json:"activeAccounts"`
}

// Providers tüm kayıtlı sağlayıcıların sağlık özetini döndürür; hiç kaydedilmiş hesabı olmayanlar da (0 trafikle) listelenir.
func (s *Service) Providers(ctx context.Context) ([]ProviderHealth, error) {
	rows, err := s.db.Query(ctx, `
		select provider_code,
			count(*) filter (where created_at >= now() - interval '1 hour') as attempts_1h,
			count(*) filter (where status='approved' and created_at >= now() - interval '1 hour') as approved_1h,
			count(*) filter (where status='error' and created_at >= now() - interval '1 hour') as errors_1h,
			count(*) filter (where status='declined' and created_at >= now() - interval '1 hour') as declined_1h,
			count(*) filter (where created_at >= now() - interval '24 hours') as attempts_24h,
			count(*) filter (where status='approved' and created_at >= now() - interval '24 hours') as approved_24h,
			count(*) filter (where status='error' and created_at >= now() - interval '24 hours') as errors_24h,
			avg(latency_ms) filter (where created_at >= now() - interval '1 hour') as avg_latency,
			percentile_cont(0.95) within group (order by latency_ms) filter (where created_at >= now() - interval '1 hour') as p95_latency,
			max(created_at) filter (where status='approved') as last_success_at,
			max(created_at) filter (where status='error') as last_error_at,
			max(created_at) as last_attempt_at
		from payment_attempts
		where created_at >= now() - interval '30 days'
		group by provider_code`)
	if err != nil {
		return nil, err
	}
	byCode := map[string]*ProviderHealth{}
	for rows.Next() {
		var h ProviderHealth
		if err := rows.Scan(&h.Code, &h.Attempts1h, &h.Approved1h, &h.Errors1h, &h.Declined1h, &h.Attempts24h, &h.Approved24h, &h.Errors24h,
			&h.AvgLatencyMs, &h.P95LatencyMs, &h.LastSuccessAt, &h.LastErrorAt, &h.LastAttemptAt); err != nil {
			rows.Close()
			return nil, err
		}
		byCode[h.Code] = &h
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	counts := map[string]int64{}
	crows, err := s.db.Query(ctx, `select provider_code, count(*) from accounts where status='active' group by provider_code`)
	if err == nil {
		for crows.Next() {
			var code string
			var n int64
			if crows.Scan(&code, &n) == nil {
				counts[code] = n
			}
		}
		crows.Close()
	}

	defs := vpos.Definitions()
	out := make([]ProviderHealth, 0, len(defs))
	for _, d := range defs {
		h := byCode[d.Code]
		if h == nil {
			h = &ProviderHealth{Code: d.Code}
		}
		h.Name, h.Group = d.Name, string(d.Group)
		h.ActiveAccounts = counts[d.Code]
		h.Status = healthStatus(*h)
		out = append(out, *h)
	}
	return out, nil
}

func healthStatus(h ProviderHealth) string {
	if h.Attempts1h == 0 {
		return "idle"
	}
	rate := float64(h.Errors1h) / float64(h.Attempts1h)
	switch {
	case rate >= 0.5:
		return "down"
	case rate >= 0.15:
		return "degraded"
	default:
		return "ok"
	}
}

// Point tek bir zaman dilimindeki (bucket) özet.
type Point struct {
	Bucket       time.Time `json:"bucket"`
	Attempts     int64     `json:"attempts"`
	Approved     int64     `json:"approved"`
	Errors       int64     `json:"errors"`
	AvgLatencyMs *float64  `json:"avgLatencyMs"`
}

// Timeseries bir sağlayıcının son `hours` saatini uygun aralıklarla (5 dk / 30 dk / 4 sa) döndürür.
func (s *Service) Timeseries(ctx context.Context, providerCode string, hours int) ([]Point, error) {
	if hours <= 0 || hours > 168 {
		hours = 24
	}
	bucketSeconds := 300
	switch {
	case hours > 48:
		bucketSeconds = 4 * 3600
	case hours > 4:
		bucketSeconds = 1800
	}
	rows, err := s.db.Query(ctx, `
		select to_timestamp(floor(extract(epoch from created_at) / $3) * $3) as bucket,
			count(*), count(*) filter (where status='approved'), count(*) filter (where status='error'), avg(latency_ms)
		from payment_attempts
		where provider_code = $1 and created_at >= now() - make_interval(hours => $2)
		group by bucket order by bucket`, providerCode, hours, bucketSeconds)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.Bucket, &p.Attempts, &p.Approved, &p.Errors, &p.AvgLatencyMs); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// LogEntry hata ayıklama için tek bir sağlayıcı denemesidir (kart verisi içermez).
type LogEntry struct {
	ID           int64     `json:"id"`
	CreatedAt    time.Time `json:"createdAt"`
	MerchantID   string    `json:"merchantId"`
	MerchantName string    `json:"merchantName"`
	PaymentID    string    `json:"paymentId"`
	AccountID    string    `json:"accountId"`
	AccountName  string    `json:"accountName"`
	ProviderCode string    `json:"providerCode"`
	Op           string    `json:"op"`
	Status       string    `json:"status"`
	ErrorKind    string    `json:"errorKind"`
	Code         string    `json:"code"`
	Message      string    `json:"message"`
	LatencyMS    int       `json:"latencyMs"`
}

// LogFilter denemeler günlüğü filtreleri.
type LogFilter struct {
	ProviderCode string
	Status       string // boş = tümü; approved | declined | error | pending | requires_action
	MerchantID   string
	Hours        int
	Limit        int
}

// Logs son sağlayıcı denemelerini (izleme ekibi için) döndürür.
func (s *Service) Logs(ctx context.Context, f LogFilter) ([]LogEntry, error) {
	var w dbx.Where
	if f.Hours <= 0 || f.Hours > 24*7 {
		f.Hours = 24
	}
	w.Add("pa.created_at >= now() - make_interval(hours => ?)", f.Hours)
	if f.ProviderCode != "" {
		w.Add("pa.provider_code = ?", f.ProviderCode)
	}
	if f.Status != "" {
		w.Add("pa.status = ?", f.Status)
	}
	if f.MerchantID != "" {
		w.Add("p.merchant_id = ?", f.MerchantID)
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 200
	}
	lim := w.Next(f.Limit)
	rows, err := s.db.Query(ctx, `select pa.id, pa.created_at, p.merchant_id, coalesce(nullif(m.legal_name,''), m.name, ''), pa.payment_id, pa.account_id,
			coalesce(a.name, ''), pa.provider_code, pa.op, pa.status, pa.error_kind, pa.code, pa.message, pa.latency_ms
		from payment_attempts pa
		join payments p on p.id = pa.payment_id
		left join merchants m on m.id = p.merchant_id
		left join accounts a on a.id = pa.account_id
		where `+w.SQL()+` order by pa.id desc limit `+lim, w.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogEntry{}
	for rows.Next() {
		var e LogEntry
		if err := rows.Scan(&e.ID, &e.CreatedAt, &e.MerchantID, &e.MerchantName, &e.PaymentID, &e.AccountID, &e.AccountName, &e.ProviderCode,
			&e.Op, &e.Status, &e.ErrorKind, &e.Code, &e.Message, &e.LatencyMS); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Overview genel sistem durumu (kuyruk derinlikleri, son 24 saatteki ödeme durumları, gecikmeler).
type Overview struct {
	PaymentsByStatus24h map[string]int64 `json:"paymentsByStatus24h"`
	LivePayments24h     int64            `json:"livePayments24h"`
	TestPayments24h     int64            `json:"testPayments24h"`
	StuckPending        int64            `json:"stuckPending"`        // 15 dk'dan uzun süredir pending/requires_action (mutabakat işçisi kısa sürede almalı)
	WebhookPending      int64            `json:"webhookPending"`
	WebhookFailed24h    int64            `json:"webhookFailed24h"`
	RecurringDue        int64            `json:"recurringDue"`        // vadesi gelmiş, henüz işlenmemiş
	RecurringPastDue    int64            `json:"recurringPastDue"`
	SubscriptionsPastDue int64           `json:"subscriptionsPastDue"`
	MerchantsPending    int64            `json:"merchantsPendingApproval"`
	MerchantsActive     int64            `json:"merchantsActive"`
}

func (s *Service) Overview(ctx context.Context) (*Overview, error) {
	o := &Overview{PaymentsByStatus24h: map[string]int64{}}
	rows, err := s.db.Query(ctx, `select status, mode, count(*) from payments where created_at >= now() - interval '24 hours' group by status, mode`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var status, mode string
		var n int64
		if err := rows.Scan(&status, &mode, &n); err != nil {
			rows.Close()
			return nil, err
		}
		o.PaymentsByStatus24h[status] += n
		if mode == "live" {
			o.LivePayments24h += n
		} else {
			o.TestPayments24h += n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	q := func(sql string, args ...any) (int64, error) {
		var n int64
		err := s.db.QueryRow(ctx, sql, args...).Scan(&n)
		return n, err
	}
	var err2 error
	if o.StuckPending, err2 = q(`select count(*) from payments where status in ('pending','requires_action') and updated_at < now() - interval '15 minutes'`); err2 != nil {
		return nil, err2
	}
	if o.WebhookPending, err2 = q(`select count(*) from webhook_deliveries where status='pending'`); err2 != nil {
		return nil, err2
	}
	if o.WebhookFailed24h, err2 = q(`select count(*) from webhook_deliveries where status='failed' and created_at >= now() - interval '24 hours'`); err2 != nil {
		return nil, err2
	}
	if o.RecurringDue, err2 = q(`select count(*) from recurring_payments where status='active' and next_run_at <= now()`); err2 != nil {
		return nil, err2
	}
	if o.RecurringPastDue, err2 = q(`select count(*) from recurring_payments where status='past_due'`); err2 != nil {
		return nil, err2
	}
	if o.SubscriptionsPastDue, err2 = q(`select count(*) from subscriptions where status='past_due'`); err2 != nil {
		return nil, err2
	}
	if o.MerchantsPending, err2 = q(`select count(*) from merchants where status='pending'`); err2 != nil {
		return nil, err2
	}
	if o.MerchantsActive, err2 = q(`select count(*) from merchants where status='active'`); err2 != nil {
		return nil, err2
	}
	return o, nil
}

// ---------------------------------------------------------------- Module

type Module struct {
	Svc  *Service
	auth *authn.Authenticator
}

func NewModule(db *dbx.DB) *Module { return &Module{Svc: NewService(db)} }

func (m *Module) Name() string                             { return "monitoring" }
func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }

// Routes: yönetici izleme alanı. Ayrı bir migrasyonu yoktur; mevcut payments/webhooks/recurring/billing tablolarını okur.
//
//	GET /v1/admin/monitoring/providers                        banka/PSP sağlığı özeti
//	GET /v1/admin/monitoring/providers/{code}/timeseries       zaman serisi (?hours=)
//	GET /v1/admin/monitoring/overview                          genel sistem durumu
//	GET /v1/admin/monitoring/logs                              detaylı işlem günlüğü (?provider,status,merchantId,hours,limit)
func (m *Module) Routes(r *httpx.Router) {
	adm := r.Group("/v1/admin/monitoring", m.auth.Middleware(), authn.Require(authn.PermAdminPayments))

	adm.GET("/providers", func(w http.ResponseWriter, req *http.Request) error {
		list, err := m.Svc.Providers(req.Context())
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
		return nil
	})

	adm.GET("/providers/{code}/timeseries", func(w http.ResponseWriter, req *http.Request) error {
		hours := atoi(req.URL.Query().Get("hours"))
		list, err := m.Svc.Timeseries(req.Context(), req.PathValue("code"), hours)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
		return nil
	})

	adm.GET("/overview", func(w http.ResponseWriter, req *http.Request) error {
		o, err := m.Svc.Overview(req.Context())
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, o)
		return nil
	})

	adm.GET("/logs", func(w http.ResponseWriter, req *http.Request) error {
		q := req.URL.Query()
		list, err := m.Svc.Logs(req.Context(), LogFilter{
			ProviderCode: q.Get("provider"), Status: q.Get("status"), MerchantID: q.Get("merchantId"),
			Hours: atoi(q.Get("hours")), Limit: atoi(q.Get("limit")),
		})
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
		return nil
	})
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
