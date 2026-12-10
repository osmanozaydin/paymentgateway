package payments

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"paymentgateway/internal/api/routing"
	"paymentgateway/pkg/dbx"
)

type Repo struct{ db dbx.Querier }

func NewRepo(db dbx.Querier) *Repo { return &Repo{db: db} }

const payCols = `id, merchant_id, mode, merchant_order_id, idempotency_key, kind, status, amount, currency, installment, captured_amount, refunded_amount,
	secure, account_id, provider_code, provider_order_id, provider_refs, auth_code, rrn, provider_tx_id, error_kind, error_code, error_message,
	card_bin, card_last4, card_brand, card_type, card_family, card_issuer, card_origin, commission_rate::float8 as commission_rate, commission_amount, net_amount,
	points_used, customer, metadata, return_url, description, state, checkout_session_id, card_id, created_at, updated_at, completed_at`

func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return "{}"
	}
	return string(b)
}

func (r *Repo) Insert(ctx context.Context, p *Payment) error {
	_, err := r.db.Exec(ctx, `insert into payments (id, merchant_id, mode, merchant_order_id, idempotency_key, kind, status, amount, currency, installment, secure,
		card_bin, card_last4, card_brand, card_type, card_family, card_issuer, card_origin, customer, metadata, return_url, description, checkout_session_id, card_id)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19::jsonb,$20::jsonb,$21,$22,$23,$24)`,
		p.ID, p.MerchantID, p.Mode, p.MerchantOrderID, p.IdempotencyKey, p.Kind, string(p.Status), p.Amount, p.Currency, p.Installment, p.Secure,
		p.CardBIN, p.CardLast4, p.CardBrand, p.CardType, p.CardFamily, p.CardIssuer, p.CardOrigin, js(p.Customer), js(p.Metadata), p.ReturnURL, p.Description, p.CheckoutSessionID, p.CardID)
	return err
}

// Save değişebilen tüm alanları yazar.
func (r *Repo) Save(ctx context.Context, p *Payment) error {
	_, err := r.db.Exec(ctx, `update payments set status=$2, captured_amount=$3, refunded_amount=$4, account_id=$5, provider_code=$6, provider_order_id=$7,
		provider_refs=$8::jsonb, auth_code=$9, rrn=$10, provider_tx_id=$11, error_kind=$12, error_code=$13, error_message=$14, commission_rate=$15,
		commission_amount=$16, net_amount=$17, points_used=$18, state=$19::jsonb, installment=$20, card_bin=$21, card_last4=$22, card_brand=$23,
		card_type=$24, card_family=$25, card_issuer=$26, card_origin=$27, completed_at=$28, card_id=$29, updated_at=now() where id=$1`,
		p.ID, string(p.Status), p.CapturedAmount, p.RefundedAmount, p.AccountID, p.ProviderCode, p.ProviderOrderID,
		js(p.ProviderRefs), p.AuthCode, p.RRN, p.ProviderTxID, p.ErrorKind, p.ErrorCode, p.ErrorMessage, p.CommissionRate,
		p.CommissionAmount, p.NetAmount, p.PointsUsed, js(p.State), p.Installment, p.CardBIN, p.CardLast4, p.CardBrand,
		p.CardType, p.CardFamily, p.CardIssuer, p.CardOrigin, p.CompletedAt, p.CardID)
	return err
}

func (r *Repo) Get(ctx context.Context, merchantID, id string) (*Payment, error) {
	return dbx.One[Payment](ctx, r.db, `select `+payCols+` from payments where id=$1 and merchant_id=$2`, id, merchantID)
}

// GetAny üye işyeri kapsamı olmadan getirir (3D callback, mutabakat).
func (r *Repo) GetAny(ctx context.Context, id string) (*Payment, error) {
	return dbx.One[Payment](ctx, r.db, `select `+payCols+` from payments where id=$1`, id)
}

func (r *Repo) ByIdempotency(ctx context.Context, merchantID, mode, key string) (*Payment, error) {
	return dbx.One[Payment](ctx, r.db, `select `+payCols+` from payments where merchant_id=$1 and mode=$2 and idempotency_key=$3`, merchantID, mode, key)
}

func (r *Repo) ByOrder(ctx context.Context, merchantID, orderID string) ([]Payment, error) {
	return dbx.Many[Payment](ctx, r.db, `select `+payCols+` from payments where merchant_id=$1 and merchant_order_id=$2 order by created_at desc limit 50`, merchantID, orderID)
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Payment, int, error) {
	var w dbx.Where
	if f.MerchantID != "" {
		w.Add("merchant_id = ?", f.MerchantID)
	}
	if f.Mode != "" {
		w.Add("mode = ?", f.Mode)
	}
	if f.Status != "" {
		w.Add("status = ?", f.Status)
	}
	if f.Provider != "" {
		w.Add("provider_code = ?", f.Provider)
	}
	if f.Issuer != "" {
		w.Add("card_issuer = ?", f.Issuer)
	}
	if f.From != nil {
		w.Add("created_at >= ?", *f.From)
	}
	if f.To != nil {
		w.Add("created_at < ?", *f.To)
	}
	if f.MinAmount != nil {
		w.Add("amount >= ?", *f.MinAmount)
	}
	if f.MaxAmount != nil {
		w.Add("amount <= ?", *f.MaxAmount)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		w.Add("(id = ? or lower(merchant_order_id) like ? or card_last4 = ? or lower(auth_code) = ? or rrn = ? or lower(provider_order_id) = ?)", q, like, q, strings.ToLower(q), q, strings.ToLower(q))
	}
	var total int
	if err := r.db.QueryRow(ctx, `select count(*) from payments where `+w.SQL(), w.Args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	lim, off := w.Next(f.Limit), w.Next(f.Offset)
	list, err := dbx.Many[Payment](ctx, r.db, `select `+payCols+` from payments where `+w.SQL()+` order by created_at desc limit `+lim+` offset `+off, w.Args...)
	return list, total, err
}

func (r *Repo) AddAttempt(ctx context.Context, a Attempt) error {
	_, err := r.db.Exec(ctx, `insert into payment_attempts (payment_id, seq, op, account_id, provider_code, provider_order_id, status, error_kind, code, message, latency_ms, raw)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb)`,
		a.PaymentID, a.Seq, a.Op, a.AccountID, a.ProviderCode, a.ProviderOrderID, a.Status, a.ErrorKind, a.Code, truncate(a.Message, 500), a.LatencyMS, js(a.Raw))
	return err
}

func (r *Repo) Attempts(ctx context.Context, paymentID string) ([]Attempt, error) {
	return dbx.Many[Attempt](ctx, r.db, `select id, payment_id, seq, op, account_id, provider_code, provider_order_id, status, error_kind, code, message, latency_ms, coalesce(raw,'{}'::jsonb) as raw, created_at
		from payment_attempts where payment_id=$1 order by seq, id`, paymentID)
}

func (r *Repo) NextSeq(ctx context.Context, paymentID string) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `select coalesce(max(seq),0)+1 from payment_attempts where payment_id=$1`, paymentID).Scan(&n)
	return n, err
}

func (r *Repo) AddTxn(ctx context.Context, t Txn) error {
	_, err := r.db.Exec(ctx, `insert into payment_transactions (id, payment_id, merchant_id, type, amount, status, code, message, rrn, refs, created_by)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11)`, t.ID, t.PaymentID, t.MerchantID, t.Type, t.Amount, t.Status, t.Code, truncate(t.Message, 500), t.RRN, js(t.Refs), t.CreatedBy)
	return err
}

func (r *Repo) Txns(ctx context.Context, paymentID string) ([]Txn, error) {
	return dbx.Many[Txn](ctx, r.db, `select id, payment_id, merchant_id, type, amount, status, code, message, rrn, refs, created_by, created_at
		from payment_transactions where payment_id=$1 order by created_at`, paymentID)
}

// Stale belirli süreden uzun "pending" kalmış ödemeleri getirir (mutabakat işçisi).
func (r *Repo) Stale(ctx context.Context, olderThan time.Duration, limit int) ([]Payment, error) {
	return dbx.Many[Payment](ctx, r.db, `select `+payCols+` from payments where status = 'pending' and updated_at < $1 order by updated_at limit $2`,
		time.Now().Add(-olderThan), limit)
}

// ExpireRequiresAction 3D adımında terk edilmiş ödemeleri işaretler. skipProviders: tahsilatı sağlayıcıda tamamlanabilen
// (AsyncConfirmer) sağlayıcılar; bunlar zaman aşımına uğratılmaz, sorgulanarak kesinleştirilir.
func (r *Repo) ExpireRequiresAction(ctx context.Context, olderThan time.Duration, skipProviders []string) (int64, error) {
	if skipProviders == nil {
		skipProviders = []string{}
	}
	tag, err := r.db.Exec(ctx, `update payments set status='failed', state = state - 'cardSealed', error_kind='expired', error_message='3D doğrulama zaman aşımına uğradı', updated_at=now(), completed_at=now()
		where status='requires_action' and updated_at < $1 and not (coalesce(provider_code, '') = any($2))`, time.Now().Add(-olderThan), skipProviders)
	return tag.RowsAffected(), err
}

// StaleRequiresAction verilen sağlayıcılarda belirli süreden uzun 3D adımında kalmış ödemeler.
func (r *Repo) StaleRequiresAction(ctx context.Context, providers []string, olderThan time.Duration, limit int) ([]Payment, error) {
	return dbx.Many[Payment](ctx, r.db, `select `+payCols+` from payments where status = 'requires_action' and provider_code = any($1) and updated_at < $2
		order by updated_at limit $3`, providers, time.Now().Add(-olderThan), limit)
}

// ClaimForResolve 3D/bekleyen ödemeyi atomik olarak "pending"e alır (eşzamanlı callback/bildirim/işçi yarışına karşı).
// Yalnızca beklenen durumlardan birindeyse true döner.
func (r *Repo) ClaimForResolve(ctx context.Context, id string, from []string) (bool, error) {
	tag, err := r.db.Exec(ctx, `update payments set status='pending', state = state - 'cardSealed', updated_at=now() where id=$1 and status = any($2)`, id, from)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ByProviderOrder sağlayıcıya gönderilen sipariş no'dan ödemeyi bulur (sağlayıcı bildirimleri için).
func (r *Repo) ByProviderOrder(ctx context.Context, providerCode, orderID string) (*Payment, error) {
	return dbx.One[Payment](ctx, r.db, `select `+payCols+` from payments where id = (select payment_id from payment_attempts
		where provider_code=$1 and provider_order_id=$2 and op in ('sale','begin3ds') limit 1)`, providerCode, orderID)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// SuccessStats hesap bazında, verilen tarihten bu yana sonuçlanmış ödeme denemelerini sayar (yönlendirmenin
// success_rate adımı için). Yalnızca karar anı denemeleri sayılır (satış ve 3D tamamlama); yapılandırma hataları
// POS'un başarısı hakkında bilgi vermediği için dışarıda bırakılır.
func (r *Repo) SuccessStats(ctx context.Context, merchantID string, since time.Time) (map[string]routing.SuccessStat, error) {
	rows, err := r.db.Query(ctx, `
		select a.account_id,
		       count(*) filter (where a.status = 'approved'),
		       count(*)
		from payment_attempts a
		join payments p on p.id = a.payment_id
		where p.merchant_id = $1 and a.created_at >= $2
		  and a.op in ('sale', 'complete3ds')
		  and (a.status in ('approved', 'declined') or (a.status = 'error' and a.error_kind in ('technical', '3ds_failed')))
		group by a.account_id`, merchantID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]routing.SuccessStat{}
	for rows.Next() {
		var id string
		var st routing.SuccessStat
		if err := rows.Scan(&id, &st.Approved, &st.Total); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}
