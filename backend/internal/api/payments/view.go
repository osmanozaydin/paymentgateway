package payments

import (
	"time"

	"paymentgateway/internal/vpos"
)

// View üye işyerine dönen ödeme gösterimidir (kart verisi yoktur).
type View struct {
	ID              string          `json:"id"`
	Object          string          `json:"object"`
	Mode            string          `json:"mode"`
	Status          Status          `json:"status"`
	Kind            string          `json:"kind"`
	Amount          int64           `json:"amount"`
	Currency        string          `json:"currency"`
	Installment     int             `json:"installment"`
	CapturedAmount  int64           `json:"capturedAmount"`
	RefundedAmount  int64           `json:"refundedAmount"`
	Secure          bool            `json:"secure"`
	MerchantOrderID string          `json:"merchantOrderId"`
	Description     string          `json:"description"`
	Provider        *ProviderView   `json:"provider,omitempty"`
	AuthCode        string          `json:"authCode,omitempty"`
	RRN             string          `json:"rrn,omitempty"`
	Card            *CardView       `json:"card,omitempty"`
	CardID          string          `json:"cardId,omitempty"` // kayıtlı kart (card_...)
	Wallet          string          `json:"wallet,omitempty"` // google_pay | apple_pay
	Commission      *CommissionView `json:"commission,omitempty"`
	PointsUsed      int64           `json:"pointsUsed,omitempty"`
	Error           *ErrorView      `json:"error,omitempty"`
	Customer        map[string]any  `json:"customer,omitempty"`
	Metadata        map[string]any  `json:"metadata,omitempty"`
	ReturnURL       string          `json:"returnUrl,omitempty"`
	NextAction      *NextAction     `json:"nextAction,omitempty"`
	Attempts        []Attempt       `json:"attempts,omitempty"`
	Transactions    []Txn           `json:"transactions,omitempty"`
	CreatedAt       time.Time       `json:"createdAt"`
	CompletedAt     *time.Time      `json:"completedAt,omitempty"`
	MerchantID      string          `json:"merchantId,omitempty"`
}

type ProviderView struct {
	Code      string `json:"code"`
	AccountID string `json:"accountId"`
}

type CardView struct {
	BIN    string `json:"bin"`
	Last4  string `json:"last4"`
	Brand  string `json:"brand,omitempty"`
	Type   string `json:"type,omitempty"`
	Family string `json:"family,omitempty"`
	Issuer string `json:"issuer,omitempty"`
	Origin string `json:"origin,omitempty"`
}

type CommissionView struct {
	Rate   float64 `json:"rate"`
	Amount int64   `json:"amount"`
	Net    int64   `json:"net"`
}

type ErrorView struct {
	Kind    string `json:"kind"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

// NextAction müşteriden/istemciden beklenen sonraki adımdır (3D yönlendirmesi).
type NextAction struct {
	Type   string            `json:"type"` // three_ds
	Kind   vpos.ThreeDSKind  `json:"kind"` // form | html | redirect
	Method string            `json:"method,omitempty"`
	Action string            `json:"action,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
	HTML   string            `json:"html,omitempty"` // tarayıcıda olduğu gibi gösterilecek/gönderilecek sayfa
	URL    string            `json:"url,omitempty"`
}

// ToView Payment'ı dışa açık görünüme çevirir.
func ToView(p *Payment) View {
	v := View{
		ID: p.ID, Object: "payment", Mode: p.Mode, Status: p.Status, Kind: p.Kind, Amount: p.Amount, Currency: p.Currency, Installment: p.Installment,
		CapturedAmount: p.CapturedAmount, RefundedAmount: p.RefundedAmount, Secure: p.Secure, MerchantOrderID: p.MerchantOrderID, Description: p.Description,
		AuthCode: p.AuthCode, RRN: p.RRN, PointsUsed: p.PointsUsed, Customer: p.Customer, Metadata: p.Metadata, ReturnURL: p.ReturnURL,
		CreatedAt: p.CreatedAt, CompletedAt: p.CompletedAt, MerchantID: p.MerchantID,
	}
	if p.ProviderCode != nil && p.AccountID != nil {
		v.Provider = &ProviderView{Code: *p.ProviderCode, AccountID: *p.AccountID}
	}
	if p.CardBIN != "" || p.CardLast4 != "" {
		v.Card = &CardView{BIN: p.CardBIN, Last4: p.CardLast4, Brand: p.CardBrand, Type: p.CardType, Family: p.CardFamily, Issuer: p.CardIssuer, Origin: p.CardOrigin}
	}
	if p.CardID != nil {
		v.CardID = *p.CardID
	}
	if w, ok := p.State["wallet"].(string); ok {
		v.Wallet = w
	}
	if p.CommissionRate != nil {
		v.Commission = &CommissionView{Rate: *p.CommissionRate, Amount: p.CommissionAmount, Net: p.NetAmount}
	}
	if p.ErrorMessage != "" || p.ErrorKind != "" {
		v.Error = &ErrorView{Kind: p.ErrorKind, Code: p.ErrorCode, Message: p.ErrorMessage}
	}
	return v
}
