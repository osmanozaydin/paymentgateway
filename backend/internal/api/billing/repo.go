package billing

import (
	"context"
	"time"

	"paymentgateway/pkg/dbx"
)

// Repo veritabanı erişimidir; iş kuralı içermez.
type Repo struct{ db dbx.Querier }

func NewRepo(db dbx.Querier) *Repo { return &Repo{db: db} }

const planCols = `code, name, description, price_monthly, daily_limit, features, highlighted, active, is_default, sort_order, created_at, updated_at`

func (r *Repo) Plans(ctx context.Context) ([]Plan, error) {
	return dbx.Many[Plan](ctx, r.db, `select `+planCols+` from plans order by sort_order, price_monthly, code`)
}

func (r *Repo) InsertPlan(ctx context.Context, q dbx.Querier, p Plan) (*Plan, error) {
	return dbx.One[Plan](ctx, q, `insert into plans (code, name, description, price_monthly, daily_limit, features, highlighted, active, is_default, sort_order)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) returning `+planCols,
		p.Code, p.Name, p.Description, p.PriceMonthly, p.DailyLimit, p.Features, p.Highlighted, p.Active, p.IsDefault, p.SortOrder)
}

func (r *Repo) UpdatePlan(ctx context.Context, q dbx.Querier, p Plan) (*Plan, error) {
	return dbx.One[Plan](ctx, q, `update plans set name=$2, description=$3, price_monthly=$4, daily_limit=$5, features=$6, highlighted=$7, active=$8,
		is_default=$9, sort_order=$10, updated_at=now() where code=$1 returning `+planCols,
		p.Code, p.Name, p.Description, p.PriceMonthly, p.DailyLimit, p.Features, p.Highlighted, p.Active, p.IsDefault, p.SortOrder)
}

// ClearDefault varsayılan işaretini (verilen kod hariç) kaldırır.
func (r *Repo) ClearDefault(ctx context.Context, q dbx.Querier, except string) error {
	_, err := q.Exec(ctx, `update plans set is_default=false, updated_at=now() where is_default and code <> $1`, except)
	return err
}

func (r *Repo) DeletePlan(ctx context.Context, code string) (int64, error) {
	tag, err := r.db.Exec(ctx, `delete from plans where code=$1`, code)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// SubscriberCounts paket kodu → abone sayısı.
func (r *Repo) SubscriberCounts(ctx context.Context) (map[string]int64, error) {
	rows, err := r.db.Query(ctx, `select plan_code, count(*) from subscriptions group by plan_code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var code string
		var n int64
		if err := rows.Scan(&code, &n); err != nil {
			return nil, err
		}
		out[code] = n
	}
	return out, rows.Err()
}

func (r *Repo) MerchantCount(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.QueryRow(ctx, `select count(*) from merchants`).Scan(&n)
	return n, err
}

const subCols = `merchant_id, plan_code, price_monthly, source, started_at, agreement_version, agreement_hash, accepted_at, accepted_by, accepted_ip, updated_at,
	status, current_period_start, current_period_end, card_id, past_due_since, retry_count, next_retry_at`

func (r *Repo) Subscription(ctx context.Context, merchantID string) (*Subscription, error) {
	return dbx.One[Subscription](ctx, r.db, `select `+subCols+` from subscriptions where merchant_id=$1`, merchantID)
}

func (r *Repo) UpsertSubscription(ctx context.Context, q dbx.Querier, s Subscription) (*Subscription, error) {
	return dbx.One[Subscription](ctx, q, `insert into subscriptions (merchant_id, plan_code, price_monthly, source, started_at, agreement_version, agreement_hash, accepted_at, accepted_by, accepted_ip)
		values ($1,$2,$3,$4,now(),$5,$6,$7,$8,$9)
		on conflict (merchant_id) do update set plan_code=excluded.plan_code, price_monthly=excluded.price_monthly, source=excluded.source, started_at=now(),
			agreement_version=excluded.agreement_version, agreement_hash=excluded.agreement_hash, accepted_at=excluded.accepted_at,
			accepted_by=excluded.accepted_by, accepted_ip=excluded.accepted_ip, updated_at=now()
		returning `+subCols,
		s.MerchantID, s.PlanCode, s.PriceMonthly, s.Source, s.AgreementVersion, s.AgreementHash, s.AcceptedAt, s.AcceptedBy, s.AcceptedIP)
}

func (r *Repo) AddChange(ctx context.Context, q dbx.Querier, c Change) error {
	_, err := q.Exec(ctx, `insert into subscription_changes (merchant_id, plan_code, plan_name, price_monthly, daily_limit, source, agreement_version, agreement_hash,
		agreement_text, actor, actor_ip, user_agent, note) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		c.MerchantID, c.PlanCode, c.PlanName, c.PriceMonthly, c.DailyLimit, c.Source, c.AgreementVersion, c.AgreementHash, c.AgreementText, c.Actor, c.ActorIP, c.UserAgent, c.Note)
	return err
}

// Changes sözleşme metni hariç son değişiklikler.
func (r *Repo) Changes(ctx context.Context, merchantID string, limit int) ([]Change, error) {
	return dbx.Many[Change](ctx, r.db, `select id, merchant_id, plan_code, plan_name, price_monthly, daily_limit, source, agreement_version, agreement_hash,
		'' as agreement_text, actor, actor_ip, user_agent, note, created_at from subscription_changes where merchant_id=$1 order by id desc limit $2`, merchantID, limit)
}

func (r *Repo) Change(ctx context.Context, merchantID string, id int64) (*Change, error) {
	return dbx.One[Change](ctx, r.db, `select id, merchant_id, plan_code, plan_name, price_monthly, daily_limit, source, agreement_version, agreement_hash,
		agreement_text, actor, actor_ip, user_agent, note, created_at from subscription_changes where merchant_id=$1 and id=$2`, merchantID, id)
}

// LiveCountSince verilen andan bu yana oluşturulan canlı mod ödeme sayısı.
func (r *Repo) LiveCountSince(ctx context.Context, merchantID string, since time.Time) (int64, error) {
	var n int64
	err := r.db.QueryRow(ctx, `select count(*) from payments where merchant_id=$1 and mode='live' and created_at >= $2 and error_kind <> 'risk'`, merchantID, since).Scan(&n)
	return n, err
}
