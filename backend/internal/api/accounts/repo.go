package accounts

import (
	"context"
	"encoding/json"

	"paymentgateway/pkg/dbx"
)

type Repo struct{ db dbx.Querier }

func NewRepo(db dbx.Querier) *Repo { return &Repo{db: db} }

const accCols = `id, merchant_id, provider_code, name, environment, credentials_enc, status, priority, weight, currencies, min_amount, max_amount,
	secure_mode, settings, last_verified_at, last_verify_ok, last_verify_message, created_at, updated_at`

func (r *Repo) Insert(ctx context.Context, a Account) (*Account, error) {
	settings, _ := json.Marshal(a.Settings)
	if a.Settings == nil {
		settings = []byte("{}")
	}
	return dbx.One[Account](ctx, r.db, `insert into provider_accounts
		(id, merchant_id, provider_code, name, environment, credentials_enc, status, priority, weight, currencies, min_amount, max_amount, secure_mode, settings)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb) returning `+accCols,
		a.ID, a.MerchantID, a.ProviderCode, a.Name, a.Environment, a.CredentialsEnc, a.Status, a.Priority, a.Weight, a.Currencies,
		a.MinAmount, a.MaxAmount, a.SecureMode, string(settings))
}

func (r *Repo) Get(ctx context.Context, merchantID, id string) (*Account, error) {
	return dbx.One[Account](ctx, r.db, `select `+accCols+` from provider_accounts where id = $1 and merchant_id = $2`, id, merchantID)
}

func (r *Repo) List(ctx context.Context, merchantID string) ([]Account, error) {
	return dbx.Many[Account](ctx, r.db, `select `+accCols+` from provider_accounts where merchant_id = $1 order by priority, created_at`, merchantID)
}

func (r *Repo) Update(ctx context.Context, a Account) (*Account, error) {
	return dbx.One[Account](ctx, r.db, `update provider_accounts set name=$3, credentials_enc=$4, status=$5, priority=$6, weight=$7,
		currencies=$8, min_amount=$9, max_amount=$10, secure_mode=$11, updated_at=now() where id=$1 and merchant_id=$2 returning `+accCols,
		a.ID, a.MerchantID, a.Name, a.CredentialsEnc, a.Status, a.Priority, a.Weight, a.Currencies, a.MinAmount, a.MaxAmount, a.SecureMode)
}

func (r *Repo) Delete(ctx context.Context, merchantID, id string) (bool, error) {
	tag, err := r.db.Exec(ctx, `delete from provider_accounts where id=$1 and merchant_id=$2`, id, merchantID)
	return tag.RowsAffected() > 0, err
}

func (r *Repo) SetVerify(ctx context.Context, id string, ok bool, msg string) error {
	_, err := r.db.Exec(ctx, `update provider_accounts set last_verified_at=now(), last_verify_ok=$2, last_verify_message=$3 where id=$1`, id, ok, msg)
	return err
}

func (r *Repo) Rates(ctx context.Context, accountID string) ([]Rate, error) {
	return dbx.Many[Rate](ctx, r.db, `select card_type, origin, installment, rate::float8 as rate, fixed_fee, payout_days
		from commission_rates where account_id=$1 order by card_type, origin, installment`, accountID)
}

type rateRow struct {
	AccountID string `db:"account_id"`
	Rate
}

// RatesForMerchant bir üye işyerinin tüm hesaplarının komisyonlarını tek sorguda getirir (çalışma-zamanı yüklemesi).
func (r *Repo) RatesForMerchant(ctx context.Context, merchantID string) (map[string][]Rate, error) {
	rows, err := dbx.Many[rateRow](ctx, r.db, `select cr.account_id, cr.card_type, cr.origin, cr.installment, cr.rate::float8 as rate, cr.fixed_fee, cr.payout_days
		from commission_rates cr join provider_accounts pa on pa.id = cr.account_id where pa.merchant_id = $1`, merchantID)
	if err != nil {
		return nil, err
	}
	out := map[string][]Rate{}
	for _, row := range rows {
		out[row.AccountID] = append(out[row.AccountID], row.Rate)
	}
	return out, nil
}

// ReplaceRates komisyon matrisini bütünüyle değiştirir (silip yeniden yazar); çağıran transaction sağlar.
func (r *Repo) ReplaceRates(ctx context.Context, accountID string, rates []Rate) error {
	if _, err := r.db.Exec(ctx, `delete from commission_rates where account_id=$1`, accountID); err != nil {
		return err
	}
	for _, x := range rates {
		if _, err := r.db.Exec(ctx, `insert into commission_rates (account_id, card_type, origin, installment, rate, fixed_fee, payout_days)
			values ($1,$2,$3,$4,$5,$6,$7)`, accountID, x.CardType, x.Origin, x.Installment, x.Rate, x.FixedFee, x.PayoutDays); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repo) RateCounts(ctx context.Context, merchantID string) (map[string]int, error) {
	rows, err := r.db.Query(ctx, `select cr.account_id, count(*) from commission_rates cr join provider_accounts pa on pa.id = cr.account_id
		where pa.merchant_id = $1 group by cr.account_id`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
