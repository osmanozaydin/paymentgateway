package merchants

import (
	"context"
	"encoding/json"
	"strings"

	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/idgen"
)

// Repo veritabanı erişimidir; iş kuralı içermez.
type Repo struct{ db dbx.Querier }

func NewRepo(db dbx.Querier) *Repo { return &Repo{db: db} }

const merchantCols = `id, tenant_id, name, legal_name, tax_office, tax_number, email, phone, website, status, live_enabled, settings, created_at, updated_at`

func (r *Repo) Get(ctx context.Context, id string) (*Merchant, error) {
	return dbx.One[Merchant](ctx, r.db, `select `+merchantCols+` from merchants where id = $1`, id)
}

func (r *Repo) GetByTenant(ctx context.Context, tenantID string) (*Merchant, error) {
	return dbx.One[Merchant](ctx, r.db, `select `+merchantCols+` from merchants where tenant_id = $1`, tenantID)
}

// Provision tenant için üye işyeri kaydı yoksa oluşturur (eşzamanlı çağrılara karşı güvenli).
func (r *Repo) Provision(ctx context.Context, tenantID, name, email string) (*Merchant, error) {
	_, err := r.db.Exec(ctx, `insert into merchants (id, tenant_id, name, email) values ($1, $2, $3, $4) on conflict (tenant_id) do nothing`,
		idgen.New("mer"), tenantID, name, email)
	if err != nil {
		return nil, err
	}
	return r.GetByTenant(ctx, tenantID)
}

func (r *Repo) UpdateProfile(ctx context.Context, id string, p ProfileUpdate) (*Merchant, error) {
	return dbx.One[Merchant](ctx, r.db, `update merchants set name = coalesce($2, name), legal_name = coalesce($3, legal_name),
		tax_office = coalesce($4, tax_office), tax_number = coalesce($5, tax_number), email = coalesce($6, email),
		phone = coalesce($7, phone), website = coalesce($8, website), updated_at = now() where id = $1 returning `+merchantCols,
		id, p.Name, p.LegalName, p.TaxOffice, p.TaxNumber, p.Email, p.Phone, p.Website)
}

func (r *Repo) UpdateSettings(ctx context.Context, id string, settings map[string]any) error {
	b, _ := json.Marshal(settings)
	_, err := r.db.Exec(ctx, `update merchants set settings = $2::jsonb, updated_at = now() where id = $1`, id, string(b))
	return err
}

func (r *Repo) SetStatus(ctx context.Context, id string, status Status, liveEnabled bool) (*Merchant, error) {
	return dbx.One[Merchant](ctx, r.db, `update merchants set status = $2, live_enabled = $3, updated_at = now() where id = $1 returning `+merchantCols,
		id, string(status), liveEnabled)
}

func (r *Repo) List(ctx context.Context, f ListFilter) ([]Merchant, int, error) {
	var w dbx.Where
	if f.Status != "" {
		w.Add("status = ?", f.Status)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		w.Add("(lower(name) like ? or lower(legal_name) like ? or lower(email) like ? or tax_number like ?)", like, like, like, like)
	}
	var total int
	if err := r.db.QueryRow(ctx, `select count(*) from merchants where `+w.SQL(), w.Args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	lim, off := w.Next(f.Limit), w.Next(f.Offset)
	list, err := dbx.Many[Merchant](ctx, r.db, `select `+merchantCols+` from merchants where `+w.SQL()+` order by created_at desc limit `+lim+` offset `+off, w.Args...)
	return list, total, err
}

// ---- API anahtarları ----

const keyCols = `id, merchant_id, name, mode, key_prefix, key_hash, ip_allowlist, created_by, last_used_at, revoked_at, created_at`

func (r *Repo) CreateKey(ctx context.Context, k APIKey) (*APIKey, error) {
	return dbx.One[APIKey](ctx, r.db, `insert into api_keys (id, merchant_id, name, mode, key_prefix, key_hash, ip_allowlist, created_by)
		values ($1,$2,$3,$4,$5,$6,$7,$8) returning `+keyCols, k.ID, k.MerchantID, k.Name, k.Mode, k.KeyPrefix, k.KeyHash, k.IPAllowlist, k.CreatedBy)
}

func (r *Repo) ListKeys(ctx context.Context, merchantID string) ([]APIKey, error) {
	return dbx.Many[APIKey](ctx, r.db, `select `+keyCols+` from api_keys where merchant_id = $1 order by created_at desc`, merchantID)
}

func (r *Repo) KeyByHash(ctx context.Context, hash string) (*APIKey, error) {
	return dbx.One[APIKey](ctx, r.db, `select `+keyCols+` from api_keys where key_hash = $1`, hash)
}

func (r *Repo) RevokeKey(ctx context.Context, merchantID, id string) (*APIKey, error) {
	return dbx.One[APIKey](ctx, r.db, `update api_keys set revoked_at = now() where id = $1 and merchant_id = $2 and revoked_at is null returning `+keyCols, id, merchantID)
}

func (r *Repo) TouchKey(ctx context.Context, id string) {
	_, _ = r.db.Exec(ctx, `update api_keys set last_used_at = now() where id = $1`, id)
}
