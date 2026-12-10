// Package payments, ödeme orkestrasyonunun çekirdeğidir: ödeme başlatma (3D / 3D'siz), yönlendirme + failover,
// ön provizyon kapama, iptal, iade, sorgulama, puan işlemleri, 3D callback ve mutabakat işçisi.
package payments

import "time"

type Status string

const (
	StatusPending         Status = "pending"
	StatusRequiresAction  Status = "requires_action"
	StatusAuthorized      Status = "authorized" // ön provizyon alındı, henüz kapatılmadı
	StatusCaptured        Status = "captured"   // tahsil edildi
	StatusDeclined        Status = "declined"
	StatusFailed          Status = "failed"
	StatusCancelled       Status = "cancelled"
	StatusRefunded        Status = "refunded"
	StatusPartiallyRefund Status = "partially_refunded"
)

// Payment ödeme kaydıdır (veritabanı satırı).
type Payment struct {
	ID                string            `db:"id"`
	MerchantID        string            `db:"merchant_id"`
	Mode              string            `db:"mode"`
	MerchantOrderID   string            `db:"merchant_order_id"`
	IdempotencyKey    *string           `db:"idempotency_key"`
	Kind              string            `db:"kind"`
	Status            Status            `db:"status"`
	Amount            int64             `db:"amount"`
	Currency          string            `db:"currency"`
	Installment       int               `db:"installment"`
	CapturedAmount    int64             `db:"captured_amount"`
	RefundedAmount    int64             `db:"refunded_amount"`
	Secure            bool              `db:"secure"`
	AccountID         *string           `db:"account_id"`
	ProviderCode      *string           `db:"provider_code"`
	ProviderOrderID   *string           `db:"provider_order_id"`
	ProviderRefs      map[string]string `db:"provider_refs"`
	AuthCode          string            `db:"auth_code"`
	RRN               string            `db:"rrn"`
	ProviderTxID      string            `db:"provider_tx_id"`
	ErrorKind         string            `db:"error_kind"`
	ErrorCode         string            `db:"error_code"`
	ErrorMessage      string            `db:"error_message"`
	CardBIN           string            `db:"card_bin"`
	CardLast4         string            `db:"card_last4"`
	CardBrand         string            `db:"card_brand"`
	CardType          string            `db:"card_type"`
	CardFamily        string            `db:"card_family"`
	CardIssuer        string            `db:"card_issuer"`
	CardOrigin        string            `db:"card_origin"`
	CommissionRate    *float64          `db:"commission_rate"`
	CommissionAmount  int64             `db:"commission_amount"`
	NetAmount         int64             `db:"net_amount"`
	PointsUsed        int64             `db:"points_used"`
	Customer          map[string]any    `db:"customer"`
	Metadata          map[string]any    `db:"metadata"`
	ReturnURL         string            `db:"return_url"`
	Description       string            `db:"description"`
	State             map[string]any    `db:"state"`
	CheckoutSessionID *string           `db:"checkout_session_id"`
	CardID            *string           `db:"card_id"` // kasadaki kart (kayıtlı kartla ödeme ya da ödemeyle kaydedilen kart)
	CreatedAt         time.Time         `db:"created_at"`
	UpdatedAt         time.Time         `db:"updated_at"`
	CompletedAt       *time.Time        `db:"completed_at"`
}

// Attempt tek bir sağlayıcı denemesidir.
type Attempt struct {
	ID              int64          `db:"id" json:"id"`
	PaymentID       string         `db:"payment_id" json:"paymentId"`
	Seq             int            `db:"seq" json:"seq"`
	Op              string         `db:"op" json:"op"`
	AccountID       string         `db:"account_id" json:"accountId"`
	ProviderCode    string         `db:"provider_code" json:"providerCode"`
	ProviderOrderID string         `db:"provider_order_id" json:"providerOrderId"`
	Status          string         `db:"status" json:"status"`
	ErrorKind       string         `db:"error_kind" json:"errorKind"`
	Code            string         `db:"code" json:"code"`
	Message         string         `db:"message" json:"message"`
	LatencyMS       int            `db:"latency_ms" json:"latencyMs"`
	Raw             map[string]any `db:"raw" json:"raw,omitempty"`
	CreatedAt       time.Time      `db:"created_at" json:"createdAt"`
}

// Txn kapama / iptal / iade hareketidir.
type Txn struct {
	ID         string            `db:"id" json:"id"`
	PaymentID  string            `db:"payment_id" json:"paymentId"`
	MerchantID string            `db:"merchant_id" json:"merchantId"`
	Type       string            `db:"type" json:"type"`
	Amount     int64             `db:"amount" json:"amount"`
	Status     string            `db:"status" json:"status"`
	Code       string            `db:"code" json:"code"`
	Message    string            `db:"message" json:"message"`
	RRN        string            `db:"rrn" json:"rrn"`
	Refs       map[string]string `db:"refs" json:"-"`
	CreatedBy  string            `db:"created_by" json:"createdBy"`
	CreatedAt  time.Time         `db:"created_at" json:"createdAt"`
}

// ListFilter ödeme listesi filtreleri.
type ListFilter struct {
	MerchantID string // boşsa tüm üye işyerleri (yönetici)
	Mode       string
	Status     string
	Provider   string
	Query      string // id, sipariş no, son4, auth kodu, rrn
	From, To   *time.Time
	MinAmount  *int64
	MaxAmount  *int64
	Issuer     string
	Limit      int
	Offset     int
}
