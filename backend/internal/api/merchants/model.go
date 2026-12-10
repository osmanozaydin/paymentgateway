// Package merchants, üye işyeri (müşteri) hesapları ve API anahtarlarını yönetir.
package merchants

import "time"

type Status string

const (
	StatusPending   Status = "pending"
	StatusActive    Status = "active"
	StatusSuspended Status = "suspended"
)

type Merchant struct {
	ID          string         `db:"id" json:"id"`
	TenantID    string         `db:"tenant_id" json:"tenantId"`
	Name        string         `db:"name" json:"name"`
	LegalName   string         `db:"legal_name" json:"legalName"`
	TaxOffice   string         `db:"tax_office" json:"taxOffice"`
	TaxNumber   string         `db:"tax_number" json:"taxNumber"`
	Email       string         `db:"email" json:"email"`
	Phone       string         `db:"phone" json:"phone"`
	Website     string         `db:"website" json:"website"`
	Status      Status         `db:"status" json:"status"`
	LiveEnabled bool           `db:"live_enabled" json:"liveEnabled"`
	Settings    map[string]any `db:"settings" json:"settings"`
	CreatedAt   time.Time      `db:"created_at" json:"createdAt"`
	UpdatedAt   time.Time      `db:"updated_at" json:"updatedAt"`
}

// InstallmentFeePassthrough: açıksa, hazır ödeme sayfasında taksitli ödemelerde tek çekim ile seçilen taksit sayısının
// banka komisyon oranı farkı müşteriye yansıtılır (Settings JSONB'de saklanır; bkz. Service.UpdateSettings).
func (m *Merchant) InstallmentFeePassthrough() bool {
	v, _ := m.Settings["installmentFeePassthrough"].(bool)
	return v
}

type APIKey struct {
	ID          string     `db:"id" json:"id"`
	MerchantID  string     `db:"merchant_id" json:"merchantId"`
	Name        string     `db:"name" json:"name"`
	Mode        string     `db:"mode" json:"mode"`
	KeyPrefix   string     `db:"key_prefix" json:"keyPrefix"`
	KeyHash     string     `db:"key_hash" json:"-"`
	IPAllowlist []string   `db:"ip_allowlist" json:"ipAllowlist"`
	CreatedBy   string     `db:"created_by" json:"createdBy"`
	LastUsedAt  *time.Time `db:"last_used_at" json:"lastUsedAt"`
	RevokedAt   *time.Time `db:"revoked_at" json:"revokedAt"`
	CreatedAt   time.Time  `db:"created_at" json:"createdAt"`
}

// ListFilter yönetici listesi filtreleri.
type ListFilter struct {
	Query  string
	Status string
	Limit  int
	Offset int
}
