// Package recurring, kayıtlı karttan belirli aralıklarla üye işyeri başlatımlı (3D'siz, MIT) tahsilat planlarını yönetir.
//
// Akış: plan oluşturulur → işçi vadesi gelen planları kilitleyip kayıtlı karttan tahsil eder →
// başarılıysa sonraki dönem hesaplanır; başarısızsa retry_hours sonra tekrar denenir; max_retries aşılırsa plan past_due olur.
// Her deneme ayrı bir idempotency anahtarı (rec:{plan}:{dönem}:{deneme}) kullanır: işçi yarıda kesilse bile çifte çekim olmaz.
package recurring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"paymentgateway/internal/api/payments"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

// Charger ödeme servisinin bu modülün kullandığı kısmıdır.
type Charger interface {
	ChargeStoredCard(ctx context.Context, in payments.ChargeInput) (*payments.Payment, error)
	GetCard(ctx context.Context, merchantID, id string) (*payments.Card, error)
}

// Publisher webhook olay yayımlayıcısı.
type Publisher interface {
	Publish(ctx context.Context, merchantID, mode, eventType string, data any)
}

// Plan tekrarlayan ödeme planıdır.
type Plan struct {
	ID            string         `db:"id" json:"id"`
	MerchantID    string         `db:"merchant_id" json:"merchantId"`
	Mode          string         `db:"mode" json:"mode"`
	CardID        string         `db:"card_id" json:"cardId"`
	CustomerRef   string         `db:"customer_ref" json:"customerRef"`
	Amount        int64          `db:"amount" json:"amount"`
	Currency      string         `db:"currency" json:"currency"`
	Description   string         `db:"description" json:"description"`
	IntervalUnit  string         `db:"interval_unit" json:"interval"`
	IntervalCount int            `db:"interval_count" json:"intervalCount"`
	AnchorAt      time.Time      `db:"anchor_at" json:"startAt"`
	NextRunAt     *time.Time     `db:"next_run_at" json:"nextRunAt"`
	Status        string         `db:"status" json:"status"`
	RunCount      int            `db:"run_count" json:"runCount"`
	MaxRuns       *int           `db:"max_runs" json:"maxRuns"`
	RetryCount    int            `db:"retry_count" json:"retryCount"`
	MaxRetries    int            `db:"max_retries" json:"maxRetries"`
	RetryHours    int            `db:"retry_hours" json:"retryHours"`
	LastPaymentID *string        `db:"last_payment_id" json:"lastPaymentId"`
	LastError     string         `db:"last_error" json:"lastError"`
	Metadata      map[string]any `db:"metadata" json:"metadata"`
	LockedUntil   *time.Time     `db:"locked_until" json:"-"`
	CreatedBy     string         `db:"created_by" json:"-"`
	CreatedAt     time.Time      `db:"created_at" json:"createdAt"`
	UpdatedAt     time.Time      `db:"updated_at" json:"updatedAt"`
	CancelledAt   *time.Time     `db:"cancelled_at" json:"cancelledAt"`

	Card *payments.Card `db:"-" json:"card,omitempty"`
	Runs []Run          `db:"-" json:"runs,omitempty"`
}

const planCols = `id, merchant_id, mode, card_id, customer_ref, amount, currency, description, interval_unit, interval_count, anchor_at, next_run_at,
	status, run_count, max_runs, retry_count, max_retries, retry_hours, last_payment_id, last_error, metadata, locked_until, created_by, created_at, updated_at, cancelled_at`

// Run tek bir tahsilat denemesidir.
type Run struct {
	ID          int64     `db:"id" json:"id"`
	RecurringID string    `db:"recurring_id" json:"-"`
	Cycle       int       `db:"cycle" json:"cycle"`
	Attempt     int       `db:"attempt" json:"attempt"`
	PaymentID   *string   `db:"payment_id" json:"paymentId"`
	Status      string    `db:"status" json:"status"`
	Amount      int64     `db:"amount" json:"amount"`
	Error       string    `db:"error" json:"error"`
	CreatedAt   time.Time `db:"created_at" json:"createdAt"`
}

// Webhook olayları.
const (
	EventSucceeded = "recurring.payment_succeeded"
	EventFailed    = "recurring.payment_failed"
	EventPastDue   = "recurring.past_due"
	EventCompleted = "recurring.completed"
)

type Service struct {
	db       *dbx.DB
	pay      Charger
	events   Publisher
	log      *slog.Logger
	now      func() time.Time
	notifier Notifier
	panelURL string
}

func NewService(db *dbx.DB, pay Charger, events Publisher, log *slog.Logger) *Service {
	return &Service{db: db, pay: pay, events: events, log: log, now: time.Now}
}

// Notifier panel kullanıcılarına bildirim gönderir (notify modülü uygular).
type Notifier interface {
	Notify(ctx context.Context, merchantID, typ, dedupeKey, subject, body string)
}

// SetNotifier bildirim gönderimini etkinleştirir (isteğe bağlı; panelURL bildirim metnindeki bağlantı içindir).
func (s *Service) SetNotifier(n Notifier, panelURL string) {
	s.notifier = n
	s.panelURL = strings.TrimRight(panelURL, "/")
}

// CreateInput plan oluşturma girdisi.
type CreateInput struct {
	CardID        string         `json:"cardId"`
	Amount        int64          `json:"amount"`
	Currency      string         `json:"currency"`
	Description   string         `json:"description"`
	Interval      string         `json:"interval"`      // day | week | month | year
	IntervalCount int            `json:"intervalCount"` // varsayılan 1 (ör. 3 + month = üç ayda bir)
	StartAt       *time.Time     `json:"startAt"`       // ilk tahsilat zamanı; boşsa hemen
	MaxRuns       *int           `json:"maxRuns"`       // toplam tahsilat sayısı; boşsa süresiz
	MaxRetries    *int           `json:"maxRetries"`    // başarısız dönemde en fazla tekrar deneme (varsayılan 3)
	RetryHours    *int           `json:"retryHours"`    // denemeler arası saat (varsayılan 24)
	Metadata      map[string]any `json:"metadata"`
	Mode          string         `json:"mode"` // yalnızca panel
}

var validUnits = map[string]bool{"day": true, "week": true, "month": true, "year": true}

func (s *Service) Create(ctx context.Context, merchantID, mode, by string, in CreateInput) (*Plan, error) {
	v := httpx.NewValidation()
	v.Check(mode == "test" || mode == "live", "mode", "test veya live olmalı")
	if in.Currency == "" {
		in.Currency = "TRY"
	}
	in.Currency = strings.ToUpper(in.Currency)
	if in.IntervalCount == 0 {
		in.IntervalCount = 1
	}
	maxRetries, retryHours := 3, 24
	if in.MaxRetries != nil {
		maxRetries = *in.MaxRetries
	}
	if in.RetryHours != nil {
		retryHours = *in.RetryHours
	}
	v.Check(in.CardID != "", "cardId", "zorunlu")
	v.Check(in.Amount > 0 && in.Amount <= 1_000_000_000_00, "amount", "kuruş cinsinden pozitif tamsayı olmalı")
	v.Check(in.Currency == "TRY" || in.Currency == "USD" || in.Currency == "EUR" || in.Currency == "GBP", "currency", "TRY, USD, EUR veya GBP olmalı")
	v.Check(validUnits[in.Interval], "interval", "day, week, month veya year olmalı")
	v.Check(in.IntervalCount >= 1 && in.IntervalCount <= 365, "intervalCount", "1-365 arasında olmalı")
	v.Check(in.MaxRuns == nil || (*in.MaxRuns >= 1 && *in.MaxRuns <= 10000), "maxRuns", "1-10000 arasında olmalı")
	v.Check(maxRetries >= 0 && maxRetries <= 10, "maxRetries", "0-10 arasında olmalı")
	v.Check(retryHours >= 1 && retryHours <= 24*7, "retryHours", "1-168 arasında olmalı")
	v.Check(len(in.Description) <= 255, "description", "en fazla 255 karakter")
	now := s.now()
	start := now
	if in.StartAt != nil {
		start = *in.StartAt
		v.Check(start.After(now.Add(-time.Minute)) && start.Before(now.AddDate(2, 0, 0)), "startAt", "şimdi ile 2 yıl sonrası arasında olmalı")
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	card, err := s.cardFor(ctx, merchantID, mode, in.CardID)
	if err != nil {
		return nil, err
	}
	mj, _ := json.Marshal(nz(in.Metadata))
	p, err := dbx.One[Plan](ctx, s.db, `insert into recurring_payments (id, merchant_id, mode, card_id, customer_ref, amount, currency, description, interval_unit, interval_count,
		anchor_at, next_run_at, max_runs, max_retries, retry_hours, metadata, created_by)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11,$12,$13,$14,$15::jsonb,$16) returning `+planCols,
		idgen.New("rec"), merchantID, mode, card.ID, card.CustomerRef, in.Amount, in.Currency, strings.TrimSpace(in.Description), in.Interval, in.IntervalCount,
		start, in.MaxRuns, maxRetries, retryHours, string(mj), by)
	if err != nil {
		return nil, err
	}
	p.Card = card
	return p, nil
}

func (s *Service) cardFor(ctx context.Context, merchantID, mode, id string) (*payments.Card, error) {
	card, err := s.pay.GetCard(ctx, merchantID, id)
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			return nil, httpx.Unprocessable(map[string]string{"cardId": "kayıtlı kart bulunamadı"})
		}
		return nil, err
	}
	if card.Mode != mode {
		return nil, httpx.Unprocessable(map[string]string{"cardId": "kart " + card.Mode + " ortamında kayıtlı"})
	}
	return card, nil
}

// Get planı (kart ve son denemelerle) döndürür.
func (s *Service) Get(ctx context.Context, merchantID, id string) (*Plan, error) {
	p, err := dbx.One[Plan](ctx, s.db, `select `+planCols+` from recurring_payments where id=$1 and merchant_id=$2`, id, merchantID)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Tekrarlayan ödeme bulunamadı")
	}
	if err != nil {
		return nil, err
	}
	p.Card, _ = s.pay.GetCard(ctx, merchantID, p.CardID)
	p.Runs, err = dbx.Many[Run](ctx, s.db, `select id, recurring_id, cycle, attempt, payment_id, status, amount, error, created_at from recurring_runs
		where recurring_id=$1 order by id desc limit 50`, p.ID)
	return p, err
}

// ListFilter liste filtreleri.
type ListFilter struct {
	Mode, Status, CustomerRef, CardID string
	Limit, Offset                     int
}

func (s *Service) List(ctx context.Context, merchantID string, f ListFilter) ([]Plan, int, error) {
	var w dbx.Where
	w.Add("merchant_id = ?", merchantID)
	if f.Mode != "" {
		w.Add("mode = ?", f.Mode)
	}
	if f.Status != "" {
		w.Add("status = ?", f.Status)
	}
	if f.CustomerRef != "" {
		w.Add("customer_ref = ?", f.CustomerRef)
	}
	if f.CardID != "" {
		w.Add("card_id = ?", f.CardID)
	}
	var total int
	if err := s.db.QueryRow(ctx, `select count(*) from recurring_payments where `+w.SQL(), w.Args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	lim := w.Next(f.Limit)
	off := w.Next(max(f.Offset, 0))
	list, err := dbx.Many[Plan](ctx, s.db, `select `+planCols+` from recurring_payments where `+w.SQL()+` order by created_at desc limit `+lim+` offset `+off, w.Args...)
	return list, total, err
}

// UpdateInput plan güncelleme (verilen alanlar değişir). Yeni tutar bir sonraki tahsilattan itibaren geçerlidir.
type UpdateInput struct {
	Amount      *int64         `json:"amount"`
	Description *string        `json:"description"`
	CardID      *string        `json:"cardId"`
	MaxRuns     *int           `json:"maxRuns"`
	Metadata    map[string]any `json:"metadata"`
}

func (s *Service) Update(ctx context.Context, merchantID, id string, in UpdateInput) (*Plan, error) {
	p, err := s.Get(ctx, merchantID, id)
	if err != nil {
		return nil, err
	}
	if p.Status == "cancelled" || p.Status == "completed" {
		return nil, httpx.Conflict("recurring_closed", "İptal edilmiş/tamamlanmış plan güncellenemez")
	}
	v := httpx.NewValidation()
	if in.Amount != nil {
		v.Check(*in.Amount > 0 && *in.Amount <= 1_000_000_000_00, "amount", "kuruş cinsinden pozitif tamsayı olmalı")
		p.Amount = *in.Amount
	}
	if in.Description != nil {
		v.Check(len(*in.Description) <= 255, "description", "en fazla 255 karakter")
		p.Description = strings.TrimSpace(*in.Description)
	}
	if in.MaxRuns != nil {
		v.Check(*in.MaxRuns >= p.RunCount && *in.MaxRuns >= 1 && *in.MaxRuns <= 10000, "maxRuns", "yapılmış tahsilat sayısından az olamaz")
		p.MaxRuns = in.MaxRuns
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	if in.CardID != nil && *in.CardID != p.CardID {
		card, err := s.cardFor(ctx, merchantID, p.Mode, *in.CardID)
		if err != nil {
			return nil, err
		}
		p.CardID, p.CustomerRef = card.ID, card.CustomerRef
	}
	if in.Metadata != nil {
		p.Metadata = in.Metadata
	}
	mj, _ := json.Marshal(nz(p.Metadata))
	if _, err := s.db.Exec(ctx, `update recurring_payments set amount=$2, description=$3, card_id=$4, customer_ref=$5, max_runs=$6, metadata=$7::jsonb, updated_at=now() where id=$1`,
		p.ID, p.Amount, p.Description, p.CardID, p.CustomerRef, p.MaxRuns, string(mj)); err != nil {
		return nil, err
	}
	return s.Get(ctx, merchantID, id)
}

// Pause planı duraklatır (tahsilat yapılmaz).
func (s *Service) Pause(ctx context.Context, merchantID, id string) (*Plan, error) {
	return s.transition(ctx, merchantID, id, `status='paused'`, "active", "past_due")
}

// Resume duraklatılmış ya da gecikmiş planı yeniden başlatır; gecikmişse dönem hemen tekrar denenir.
func (s *Service) Resume(ctx context.Context, merchantID, id string) (*Plan, error) {
	return s.transition(ctx, merchantID, id, `status='active', retry_count=0, next_run_at=greatest(next_run_at, now())`, "paused", "past_due")
}

// Cancel planı kalıcı olarak iptal eder.
func (s *Service) Cancel(ctx context.Context, merchantID, id string) (*Plan, error) {
	return s.transition(ctx, merchantID, id, `status='cancelled', next_run_at=null, cancelled_at=now()`, "active", "paused", "past_due")
}

func (s *Service) transition(ctx context.Context, merchantID, id, set string, from ...string) (*Plan, error) {
	tag, err := s.db.Exec(ctx, `update recurring_payments set `+set+`, updated_at=now() where id=$1 and merchant_id=$2 and status = any($3)`, id, merchantID, from)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Get(ctx, merchantID, id); err != nil {
			return nil, err
		}
		return nil, httpx.Conflict("invalid_state", "Plan bu durumda iken bu işlem yapılamaz")
	}
	return s.Get(ctx, merchantID, id)
}

// RunDue vadesi gelen planları tahsil eder (işçi). İşlenen plan sayısını döndürür.
func (s *Service) RunDue(ctx context.Context) (int, error) {
	due, err := dbx.Many[Plan](ctx, s.db, `update recurring_payments set locked_until = now() + interval '5 minutes'
		where id in (select id from recurring_payments where status='active' and next_run_at <= now() and (locked_until is null or locked_until < now())
			order by next_run_at limit 25 for update skip locked)
		returning `+planCols)
	if err != nil {
		return 0, err
	}
	for i := range due {
		if ctx.Err() != nil {
			break
		}
		s.charge(ctx, &due[i])
	}
	return len(due), nil
}

func (s *Service) charge(ctx context.Context, p *Plan) {
	cycle, attempt := p.RunCount+1, p.RetryCount+1
	pay, err := s.pay.ChargeStoredCard(ctx, payments.ChargeInput{
		MerchantID: p.MerchantID, Mode: p.Mode, CardID: p.CardID, Amount: p.Amount, Currency: p.Currency,
		Description:     firstNonEmpty(p.Description, "Tekrarlayan ödeme"),
		MerchantOrderID: fmt.Sprintf("%s-%d", p.ID, cycle),
		IdempotencyKey:  fmt.Sprintf("rec:%s:%d:%d", p.ID, cycle, attempt),
		Metadata:        map[string]any{"recurringId": p.ID, "cycle": cycle, "attempt": attempt},
		By:              "recurring:" + p.ID,
	})
	now := s.now()
	var payID *string
	status, msg := "failed", ""
	switch {
	case err != nil:
		// Kart silinmiş / süresi dolmuş gibi kalıcı sorunlar: tekrar denemek fayda etmez.
		msg = errMessage(err)
		if he := httpx.AsError(err); he != nil && he.Status == http.StatusUnprocessableEntity {
			status = "invalid"
		}
	default:
		payID = &pay.ID
		status, msg = string(pay.Status), pay.ErrorMessage
	}
	_, _ = s.db.Exec(ctx, `insert into recurring_runs (recurring_id, cycle, attempt, payment_id, status, amount, error) values ($1,$2,$3,$4,$5,$6,$7)`,
		p.ID, cycle, attempt, payID, status, p.Amount, msg)

	switch status {
	case string(payments.StatusCaptured), string(payments.StatusAuthorized):
		p.RunCount++
		p.RetryCount = 0
		p.LastError = ""
		next := advance(p.AnchorAt, p.IntervalUnit, p.IntervalCount*p.RunCount)
		p.Status = "active"
		if p.MaxRuns != nil && p.RunCount >= *p.MaxRuns {
			p.Status = "completed"
		}
		if p.Status == "completed" {
			p.NextRunAt = nil
		} else {
			p.NextRunAt = &next
		}
		s.save(ctx, p, payID)
		s.publish(ctx, p, EventSucceeded, payID, "")
		if p.Status == "completed" {
			s.publish(ctx, p, EventCompleted, payID, "")
		}
	case string(payments.StatusPending):
		// Sonuç belirsiz: ödeme mutabakatla kesinleşir. Aynı anahtarla tekrar sorulur (yeni çekim yapılmaz).
		next := now.Add(10 * time.Minute)
		p.NextRunAt = &next
		s.save(ctx, p, payID)
	default:
		p.RetryCount++
		p.LastError = firstNonEmpty(msg, "tahsilat başarısız")
		if status == "invalid" || p.RetryCount > p.MaxRetries {
			p.Status = "past_due"
			s.save(ctx, p, payID)
			s.publish(ctx, p, EventFailed, payID, p.LastError)
			s.publish(ctx, p, EventPastDue, payID, p.LastError)
			if s.notifier != nil {
				link := ""
				if s.panelURL != "" {
					link = "\n\n" + s.panelURL + "/recurring"
				}
				subject := "Tekrarlayan ödeme planı gecikmede"
				body := fmt.Sprintf("Merhaba,\n\n%q açıklamalı tekrarlayan ödeme planı (%s) tahsil edilemedi: %s\nPlan artık gecikmede (past_due); kartı güncelleyip panelden sürdürebilirsiniz.%s\n\nPaymentGateway",
					firstNonEmpty(p.Description, "Tekrarlayan ödeme"), p.ID, p.LastError, link)
				s.notifier.Notify(ctx, p.MerchantID, "recurring_past_due", fmt.Sprintf("%s|%d", p.ID, cycle), subject, body)
			}
			return
		}
		next := now.Add(time.Duration(p.RetryHours) * time.Hour)
		p.NextRunAt = &next
		s.save(ctx, p, payID)
		s.publish(ctx, p, EventFailed, payID, p.LastError)
	}
}

func (s *Service) save(ctx context.Context, p *Plan, payID *string) {
	if _, err := s.db.Exec(ctx, `update recurring_payments set status=$2, run_count=$3, retry_count=$4, next_run_at=$5, last_error=$6,
		last_payment_id=coalesce($7, last_payment_id), locked_until=null, updated_at=now() where id=$1`,
		p.ID, p.Status, p.RunCount, p.RetryCount, p.NextRunAt, p.LastError, payID); err != nil {
		s.log.Error("tekrarlayan ödeme güncellenemedi", "recurring", p.ID, "err", err)
	}
}

func (s *Service) publish(ctx context.Context, p *Plan, event string, payID *string, errMsg string) {
	if s.events == nil {
		return
	}
	data := map[string]any{"object": "recurring", "id": p.ID, "status": p.Status, "cardId": p.CardID, "customerRef": p.CustomerRef,
		"amount": p.Amount, "currency": p.Currency, "runCount": p.RunCount, "retryCount": p.RetryCount, "nextRunAt": p.NextRunAt, "metadata": p.Metadata}
	if payID != nil {
		data["paymentId"] = *payID
	}
	if errMsg != "" {
		data["error"] = errMsg
	}
	s.events.Publish(ctx, p.MerchantID, p.Mode, event, data)
}

// advance başlangıçtan n aralık sonrasını verir. Ay/yıl eklemede ayın son günü korunur (31 Ocak + 1 ay = 28/29 Şubat).
func advance(anchor time.Time, unit string, n int) time.Time {
	switch unit {
	case "day":
		return anchor.AddDate(0, 0, n)
	case "week":
		return anchor.AddDate(0, 0, 7*n)
	case "year":
		return addMonths(anchor, 12*n)
	default:
		return addMonths(anchor, n)
	}
}

func addMonths(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d, last)-1)
}

func errMessage(err error) string {
	if he := httpx.AsError(err); he != nil {
		if b, e := json.Marshal(he.Details); e == nil && he.Details != nil {
			return he.Message + " " + string(b)
		}
		return he.Message
	}
	return "iç hata"
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func nz(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
