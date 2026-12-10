// Package billing, abonelik paketlerini, üye işyeri aboneliklerini, sözleşme onaylarını ve günlük işlem sınırını yönetir.
package billing

import "time"

// Plan abonelik paketidir. DailyLimit nil ise günlük işlem sınırı yoktur.
type Plan struct {
	Code         string    `db:"code" json:"code"`
	Name         string    `db:"name" json:"name"`
	Description  string    `db:"description" json:"description"`
	PriceMonthly int64     `db:"price_monthly" json:"priceMonthly"` // kuruş, KDV hariç
	DailyLimit   *int64    `db:"daily_limit" json:"dailyLimit"`
	Features     []string  `db:"features" json:"features"`
	Highlighted  bool      `db:"highlighted" json:"highlighted"`
	Active       bool      `db:"active" json:"active"`
	IsDefault    bool      `db:"is_default" json:"isDefault"`
	SortOrder    int       `db:"sort_order" json:"sortOrder"`
	CreatedAt    time.Time `db:"created_at" json:"createdAt"`
	UpdatedAt    time.Time `db:"updated_at" json:"updatedAt"`
}

// Unlimited paketin günlük sınırı yok mu?
func (p *Plan) Unlimited() bool { return p.DailyLimit == nil }

// Subscription üye işyerinin geçerli aboneliğidir.
type Subscription struct {
	MerchantID       string     `db:"merchant_id" json:"merchantId"`
	PlanCode         string     `db:"plan_code" json:"planCode"`
	PriceMonthly     int64      `db:"price_monthly" json:"priceMonthly"`
	Source           string     `db:"source" json:"source"` // merchant | admin | system
	StartedAt        time.Time  `db:"started_at" json:"startedAt"`
	AgreementVersion string     `db:"agreement_version" json:"agreementVersion"`
	AgreementHash    string     `db:"agreement_hash" json:"agreementHash"`
	AcceptedAt       *time.Time `db:"accepted_at" json:"acceptedAt"`
	AcceptedBy       string     `db:"accepted_by" json:"acceptedBy"`
	AcceptedIP       string     `db:"accepted_ip" json:"acceptedIp"`
	UpdatedAt        time.Time  `db:"updated_at" json:"updatedAt"`

	// Otomatik tahsilat
	Status             string     `db:"status" json:"status"` // active | past_due
	CurrentPeriodStart *time.Time `db:"current_period_start" json:"currentPeriodStart"`
	CurrentPeriodEnd   *time.Time `db:"current_period_end" json:"currentPeriodEnd"` // null = otomatik yenileme yok
	CardID             *string    `db:"card_id" json:"-"`
	PastDueSince       *time.Time `db:"past_due_since" json:"pastDueSince"`
	RetryCount         int        `db:"retry_count" json:"retryCount"`
	NextRetryAt        *time.Time `db:"next_retry_at" json:"nextRetryAt"`
}

// Invoice abonelik tahsilat kaydıdır (ödeme belgesi; resmi fatura ayrıca düzenlenir).
type Invoice struct {
	ID                string         `db:"id" json:"id"`
	MerchantID        string         `db:"merchant_id" json:"merchantId"`
	Kind              string         `db:"kind" json:"kind"` // new | upgrade | renewal | card_update
	PlanCode          string         `db:"plan_code" json:"planCode"`
	PlanName          string         `db:"plan_name" json:"planName"`
	PeriodStart       *time.Time     `db:"period_start" json:"periodStart"`
	PeriodEnd         *time.Time     `db:"period_end" json:"periodEnd"`
	Subtotal          int64          `db:"subtotal" json:"subtotal"`
	VATRate           int            `db:"vat_rate" json:"vatRate"`
	VAT               int64          `db:"vat" json:"vat"`
	Total             int64          `db:"total" json:"total"`
	Status            string         `db:"status" json:"status"` // open | paid | failed | void
	PaymentID         *string        `db:"payment_id" json:"paymentId"`
	CheckoutSessionID *string        `db:"checkout_session_id" json:"-"`
	CheckoutURL       string         `db:"checkout_url" json:"checkoutUrl,omitempty"`
	Attempts          int            `db:"attempts" json:"attempts"`
	LastError         string         `db:"last_error" json:"lastError"`
	Pending           map[string]any `db:"pending" json:"-"`
	CreatedAt         time.Time      `db:"created_at" json:"createdAt"`
	UpdatedAt         time.Time      `db:"updated_at" json:"updatedAt"`
	PaidAt            *time.Time     `db:"paid_at" json:"paidAt"`
	MerchantName      string         `db:"-" json:"merchantName,omitempty"`
}

// CardInfo abonelik ücretlerinin çekildiği kayıtlı kartın özeti.
type CardInfo struct {
	Last4    string `json:"last4"`
	Brand    string `json:"brand"`
	ExpMonth string `json:"expMonth"`
	ExpYear  string `json:"expYear"`
}

// Change paket değişikliği / sözleşme onayı kaydıdır.
type Change struct {
	ID               int64     `db:"id" json:"id"`
	MerchantID       string    `db:"merchant_id" json:"merchantId"`
	PlanCode         string    `db:"plan_code" json:"planCode"`
	PlanName         string    `db:"plan_name" json:"planName"`
	PriceMonthly     int64     `db:"price_monthly" json:"priceMonthly"`
	DailyLimit       *int64    `db:"daily_limit" json:"dailyLimit"`
	Source           string    `db:"source" json:"source"`
	AgreementVersion string    `db:"agreement_version" json:"agreementVersion"`
	AgreementHash    string    `db:"agreement_hash" json:"agreementHash"`
	AgreementText    string    `db:"agreement_text" json:"agreementText,omitempty"`
	Actor            string    `db:"actor" json:"actor"`
	ActorIP          string    `db:"actor_ip" json:"actorIp"`
	UserAgent        string    `db:"user_agent" json:"userAgent"`
	Note             string    `db:"note" json:"note"`
	CreatedAt        time.Time `db:"created_at" json:"createdAt"`
}

// Usage bugünkü (Türkiye saati) canlı işlem kullanımı.
type Usage struct {
	Date     string    `json:"date"`
	Used     int64     `json:"used"`
	Limit    *int64    `json:"limit"` // nil = sınırsız
	ResetsAt time.Time `json:"resetsAt"`
}

// Party sözleşmedeki abone (üye işyeri) bilgileri.
type Party struct {
	Name      string
	LegalName string
	TaxOffice string
	TaxNumber string
	Email     string
	Phone     string
	Website   string
}

// Company sözleşmedeki hizmet sağlayıcı bilgileri (ortam değişkenlerinden).
type Company struct {
	Title        string
	Address      string
	TaxOffice    string
	TaxNumber    string
	Mersis       string
	Email        string
	Jurisdiction string
}

// Actor işlemi yapan kullanıcı (sözleşme onay delili için).
type Actor struct {
	By        string
	IP        string
	UserAgent string
}
