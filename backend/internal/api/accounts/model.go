// Package accounts, üye işyerlerinin sanal POS / ödeme kuruluşu hesaplarını (kimlik bilgileri, komisyon matrisi)
// yönetir ve ödeme hattına çalışma-zamanı görünümünü (önbellekli, şifresi çözülmüş) sağlar.
package accounts

import (
	"time"

	"paymentgateway/internal/vpos"
)

type Account struct {
	ID                string         `db:"id" json:"id"`
	MerchantID        string         `db:"merchant_id" json:"merchantId"`
	ProviderCode      string         `db:"provider_code" json:"providerCode"`
	Name              string         `db:"name" json:"name"`
	Environment       string         `db:"environment" json:"environment"`
	CredentialsEnc    string         `db:"credentials_enc" json:"-"`
	Status            string         `db:"status" json:"status"`
	Priority          int            `db:"priority" json:"priority"`
	Weight            int            `db:"weight" json:"weight"`
	Currencies        []string       `db:"currencies" json:"currencies"`
	MinAmount         int64          `db:"min_amount" json:"minAmount"`
	MaxAmount         *int64         `db:"max_amount" json:"maxAmount"`
	SecureMode        string         `db:"secure_mode" json:"secureMode"`
	Settings          map[string]any `db:"settings" json:"settings"`
	LastVerifiedAt    *time.Time     `db:"last_verified_at" json:"lastVerifiedAt"`
	LastVerifyOK      *bool          `db:"last_verify_ok" json:"lastVerifyOk"`
	LastVerifyMessage string         `db:"last_verify_message" json:"lastVerifyMessage"`
	CreatedAt         time.Time      `db:"created_at" json:"createdAt"`
	UpdatedAt         time.Time      `db:"updated_at" json:"updatedAt"`
}

// Rate bir komisyon satırıdır (yüzde + sabit ücret).
type Rate struct {
	CardType    string  `db:"card_type" json:"cardType"`      // credit | debit | prepaid
	Origin      string  `db:"origin" json:"origin"`           // domestic | foreign
	Installment int     `db:"installment" json:"installment"` // 1..12
	Rate        float64 `db:"rate" json:"rate"`               // yüzde
	FixedFee    int64   `db:"fixed_fee" json:"fixedFee"`      // kuruş
	PayoutDays  int     `db:"payout_days" json:"payoutDays"`
}

// View panele dönen hesap görünümü: sırlar maskelenmiş.
type View struct {
	Account
	ProviderName string             `json:"providerName"`
	Group        vpos.ProviderGroup `json:"group"`
	Capabilities []vpos.Capability  `json:"capabilities"`
	Credentials  map[string]string  `json:"credentials"`
	RateCount    int                `json:"rateCount"`
}

// CreateInput hesap oluşturma girdisi.
type CreateInput struct {
	ProviderCode string            `json:"providerCode"`
	Name         string            `json:"name"`
	Environment  string            `json:"environment"`
	Credentials  map[string]string `json:"credentials"`
	Priority     *int              `json:"priority"`
	Weight       *int              `json:"weight"`
	Currencies   []string          `json:"currencies"`
	MinAmount    *int64            `json:"minAmount"`
	MaxAmount    *int64            `json:"maxAmount"`
	SecureMode   string            `json:"secureMode"`
	Status       string            `json:"status"`
}

// UpdateInput kısmi güncelleme. Credentials: yalnızca gönderilen alanlar değişir; boş/maskeli sır alanı mevcut değeri korur.
type UpdateInput struct {
	Name        *string           `json:"name"`
	Credentials map[string]string `json:"credentials"`
	Priority    *int              `json:"priority"`
	Weight      *int              `json:"weight"`
	Currencies  []string          `json:"currencies"`
	MinAmount   *int64            `json:"minAmount"`
	MaxAmount   *int64            `json:"maxAmount"`
	ClearMax    bool              `json:"clearMaxAmount"`
	SecureMode  *string           `json:"secureMode"`
	Status      *string           `json:"status"`
}

const SecretMask = "********"
