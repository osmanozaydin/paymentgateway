// Package vpos, Türkiye bankaları ve ödeme kuruluşları için sanal POS bağlantı çerçevesidir.
//
// Tüm tutarlar "minor unit" (kuruş) cinsinden tamsayıdır; sağlayıcıya özgü biçime her sağlayıcı kendisi çevirir.
// Paket veritabanı bilmez; yalnızca istek/yanıt sözleşmesini ve sağlayıcı kayıt defterini içerir.
package vpos

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

type Currency string

const (
	TRY Currency = "TRY"
	USD Currency = "USD"
	EUR Currency = "EUR"
	GBP Currency = "GBP"
)

type Environment string

const (
	EnvTest Environment = "test"
	EnvLive Environment = "live"
)

// Capability, bir sağlayıcının desteklediği işlem türüdür.
type Capability string

const (
	CapSale          Capability = "sale"          // Nonsecure satış
	CapSale3D        Capability = "sale3d"        // 3D Secure satış
	CapPreauth       Capability = "preauth"       // Nonsecure ön provizyon
	CapPreauth3D     Capability = "preauth3d"     // 3D ön provizyon
	CapPostauth      Capability = "postauth"      // Ön provizyon kapama
	CapCancel        Capability = "cancel"        // İptal
	CapRefund        Capability = "refund"        // İade
	CapSearch        Capability = "search"        // Sorgulama
	CapPointsSale    Capability = "pointsSale"    // Puan satış
	CapPointsRefund  Capability = "pointsRefund"  // Puan iade
	CapPointsInquiry Capability = "pointsInquiry" // Puan sorgulama
	// CapInsuranceSale: kartın yalnızca ilk 8 / son 4 hanesi ve kart sahibinin TCKN/VKN/YKN'si ile tahsilat (sigorta sektörü).
	CapInsuranceSale Capability = "insuranceSale"
	// CapWallet: Google Pay / Apple Pay ile ödeme. Kart numarası yerine cüzdanın sağlayıcıya özel ödeme jetonu gönderilir;
	// akış 3D yolunu kullanır (sağlayıcı ek doğrulama isterse müşteri yönlendirilir, istemezse sonuç hemen kesinleşir).
	CapWallet Capability = "wallet"
)

var AllCapabilities = []Capability{
	CapSale, CapSale3D, CapPreauth, CapPreauth3D, CapPostauth, CapCancel, CapRefund, CapSearch, CapPointsSale, CapPointsRefund, CapPointsInquiry, CapInsuranceSale, CapWallet,
}

type ProviderGroup string

const (
	GroupBank          ProviderGroup = "bank"
	GroupParticipation ProviderGroup = "participation"
	GroupPSP           ProviderGroup = "psp"
	// GroupIntl yurt dışı ödeme altyapıları (Stripe, Adyen ...): çoklu para birimi, Türkiye dışı üye işyeri hesabı.
	GroupIntl ProviderGroup = "intl"
)

// CredentialField, panelde müşteriden istenecek tek bir üye işyeri bilgisi alanıdır.
// Her sağlayıcı kendi alan listesini tanımlar (apiKey / clientId / merchantId / merchantPassword ...).
type CredentialField struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Secret      bool          `json:"secret"`
	Required    bool          `json:"required"`
	Help        string        `json:"help,omitempty"`
	Placeholder string        `json:"placeholder,omitempty"`
	Type        string        `json:"type,omitempty"` // text | password | select
	Options     []FieldOption `json:"options,omitempty"`
	Default     string        `json:"default,omitempty"`
}

type FieldOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Definition, bir sağlayıcının kataloğa yansıyan tanımıdır.
type Definition struct {
	Code             string            `json:"code"`
	Name             string            `json:"name"`
	Group            ProviderGroup     `json:"group"`
	Family           string            `json:"family"`
	IssuerKey        string            `json:"issuerKey,omitempty"` // kart çıkaran banka anahtarı (BIN eşleştirme / "kendi bankasına yönlendir")
	Description      string            `json:"description"`
	CredentialFields []CredentialField `json:"credentialFields"`
	Capabilities     []Capability      `json:"capabilities"`
	Notes            []string          `json:"notes,omitempty"`
	DocsURL          string            `json:"docsUrl,omitempty"`
	ThreeDModels     []string          `json:"threeDModels,omitempty"`
	MaxInstallment   int               `json:"maxInstallment"`
	Currencies       []Currency        `json:"currencies"`
	Color            string            `json:"color,omitempty"`
}

func (d Definition) Has(c Capability) bool {
	for _, x := range d.Capabilities {
		if x == c {
			return true
		}
	}
	return false
}

// Card kart bilgisidir. Loglara asla ham düşmez.
type Card struct {
	Number   string
	ExpMonth string // "01".."12"
	ExpYear  string // "2027"
	CVV      string
	Holder   string
}

func (c Card) String() string       { return "Card(" + MaskPAN(c.Number) + ")" }
func (c Card) GoString() string     { return c.String() }
func (c Card) LogValue() slog.Value { return slog.StringValue(c.String()) }

// YY iki haneli yıl.
func (c Card) YY() string {
	if len(c.ExpYear) >= 2 {
		return c.ExpYear[len(c.ExpYear)-2:]
	}
	return fmt.Sprintf("%02s", c.ExpYear)
}
func (c Card) MM() string { return fmt.Sprintf("%02s", c.ExpMonth) }

type Customer struct {
	IP        string
	Email     string
	Name      string
	Phone     string
	UserAgent string
}

// CardInfo BIN çözümlemesinden gelen kart özellikleridir.
type CardInfo struct {
	BIN       string `json:"bin,omitempty"`
	Brand     string `json:"brand,omitempty"`     // visa, mastercard, troy, amex
	Type      string `json:"type,omitempty"`      // credit | debit | prepaid
	Family    string `json:"family,omitempty"`    // bonus, world, maximum ...
	IssuerKey string `json:"issuerKey,omitempty"` // garanti, isbank ...
	Origin    string `json:"origin,omitempty"`    // domestic | foreign
}

// PointsUse puanla ödenecek kısmı belirtir (minor unit).
type PointsUse struct {
	Amount int64
	Name   string
}

// PaymentRequest satış / ön provizyon isteğidir.
type PaymentRequest struct {
	OrderID     string // gateway'in ürettiği, bankaya giden benzersiz sipariş no (A-Z0-9, ≤20)
	Amount      int64
	Currency    Currency
	Installment int    // 1 = tek çekim
	Kind        string // "sale" | "preauth"
	Card        Card
	Customer    Customer
	Description string
	Points      *PointsUse
	CardInfo    CardInfo
	// PartialCard doluysa Card boştur: tahsilat kartın ilk 8 / son 4 hanesi ve kimlik numarasıyla yapılır (CapInsuranceSale).
	PartialCard *PartialCard
	// Wallet doluysa Card boştur: tahsilat Google Pay / Apple Pay jetonuyla yapılır (CapWallet).
	Wallet *WalletToken
}

// WalletType cüzdan türüdür.
type WalletType string

const (
	WalletGooglePay WalletType = "google_pay"
	WalletApplePay  WalletType = "apple_pay"
)

// WalletToken cüzdanın ürettiği, yalnızca ilgili sağlayıcı hesabında geçerli ödeme jetonudur
// (Stripe: pm_… / tok_…; Adyen: googlePayToken / applePayToken).
type WalletToken struct {
	Type  WalletType
	Token string
}

// WalletQuery barındırılan ödeme sayfasının cüzdan düğmelerini kurmak için istediği bilgidir.
type WalletQuery struct {
	Domain   string // ödeme sayfasının alan adı (Apple Pay alan adı kaydı için)
	Amount   int64
	Currency Currency
	Country  string // müşteri ülkesi (ISO 3166-1 alpha-2), varsayılan TR
	Lang     string
}

// WalletConfig tarayıcıdaki cüzdan bileşenine verilecek, gizli olmayan yapılandırmadır.
type WalletConfig struct {
	Provider string         `json:"provider"` // stripe | adyen
	Types    []WalletType   `json:"types"`    // bu hesapta açık olan cüzdanlar
	Public   map[string]any `json:"public"`   // yayınlanabilir anahtar, ülke, sağlayıcının ödeme yöntemi yanıtı …
}

// PartialCard sigorta sektörü tahsilatında kullanılan kısmi kart ve kimlik bilgisidir.
type PartialCard struct {
	First8, Last4 string
	IdentityNo    string // TCKN (11), YKN (11) ya da VKN (10)
}

func (r *PaymentRequest) IsPreauth() bool { return r.Kind == "preauth" }

// ThreeDSRequest 3D akışının başlangıç isteğidir.
type ThreeDSRequest struct {
	PaymentRequest
	CallbackURL string // bankanın kullanıcıyı POST ile döndüreceği gateway URL'si
	Lang        string
}

type ThreeDSKind string

const (
	ThreeDSForm     ThreeDSKind = "form"
	ThreeDSHTML     ThreeDSKind = "html"
	ThreeDSRedirect ThreeDSKind = "redirect"
)

// ThreeDSInit müşterinin tarayıcısına verilecek 3D başlangıç içeriğidir.
type ThreeDSInit struct {
	Kind   ThreeDSKind       `json:"kind"`
	Action string            `json:"action,omitempty"`
	Method string            `json:"method,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
	HTML   string            `json:"html,omitempty"`
	URL    string            `json:"url,omitempty"`
}

// ThreeDSBegin: init + callback'te tekrar gereken durum (kart verisi İÇERMEZ).
// NeedsCard true ise sağlayıcı provizyonu 3D dönüşünden sonra kart bilgisiyle gönderir (ör. PayFlex/MPI);
// orkestratör kartı yalnızca bu ödemeye özel AAD ile AES-GCM'le mühürleyip tek kullanımlık saklar,
// callback sahiplenildiği anda kalıcı kayıttan siler ve Complete3DS'e req.Card olarak verir.
type ThreeDSBegin struct {
	Init      ThreeDSInit
	State     map[string]string
	NeedsCard bool
}

type ErrorKind string

const (
	ErrNone           ErrorKind = ""
	ErrDeclined       ErrorKind = "declined"        // banka reddi — failover yapılmaz
	ErrTechnical      ErrorKind = "technical"       // zaman aşımı/sistem hatası — failover uygun
	ErrConfig         ErrorKind = "config"          // hatalı üye işyeri bilgisi/yetki
	Err3DSFailed      ErrorKind = "3ds_failed"      // 3D doğrulama başarısız
	ErrUnsupported    ErrorKind = "unsupported"     // işlem sağlayıcıda yok
	ErrInvalidRequest ErrorKind = "invalid_request" // istek geçersiz
)

type TxStatus string

const (
	StatusApproved TxStatus = "approved"
	StatusDeclined TxStatus = "declined"
	StatusPending  TxStatus = "pending"
	StatusError    TxStatus = "error"
)

type PointBalance struct {
	Name        string `json:"name"`
	Value       string `json:"value"`
	AmountMinor int64  `json:"amountMinor,omitempty"`
}

// TxResult her finansal işlemin standart sonucudur.
type TxResult struct {
	Status    TxStatus
	Code      string
	Message   string
	ErrorKind ErrorKind
	Retryable bool // failover'a uygun (teknik hata ve istek bankaya hiç ulaşmadı)
	// Ambiguous: istek bankaya ulaşmış olabilir ama sonuç bilinmiyor. Failover yapılmaz; işlem sorgulanır.
	Ambiguous bool
	// Pending: sağlayıcı işlemi henüz kesinleştirmedi (ör. PayTR sonucu bildirimle gelir). Ödeme reddedilmez;
	// "pending" bırakılır, mutabakat işçisi ya da sağlayıcı bildirimi sonuca bağlar.
	Pending      bool
	AuthCode     string
	RRN          string
	ProviderTxID string
	OrderID      string
	// Refs, sonraki işlemler (postauth/cancel/refund/search) için sağlayıcıya özgü referanslardır.
	Refs        map[string]string
	Installment int
	PointsUsed  int64
	Points      []PointBalance
	MaskedCard  string
	Brand       string
	// Raw, hassas alanları temizlenmiş sağlayıcı yanıtıdır (denetim için).
	Raw map[string]any
}

func (r *TxResult) Approved() bool { return r != nil && r.Status == StatusApproved }

// FollowUp, ilk işleme bağlı işlemlerin (kapama/iptal/iade/sorgu) ortak alanlarıdır.
type FollowUp struct {
	OrderID        string
	Currency       Currency
	OriginalAmount int64
	Refs           map[string]string
	CustomerIP     string
	Installment    int
	// TransactionDate: işlemin banka tarafındaki tarihi (bazı bankalar iade için ister).
	TransactionDate time.Time
}

type PostAuthRequest struct {
	FollowUp
	Amount int64
}
type CancelRequest struct{ FollowUp }
type RefundRequest struct {
	FollowUp
	Amount int64
	Points bool // puanla yapılmış satışın iadesi
}
type SearchRequest struct{ FollowUp }

type SearchState string

const (
	SearchApproved          SearchState = "approved"
	SearchDeclined          SearchState = "declined"
	SearchCancelled         SearchState = "cancelled"
	SearchRefunded          SearchState = "refunded"
	SearchPartiallyRefunded SearchState = "partially_refunded"
	SearchPreauth           SearchState = "preauth"
	SearchPending           SearchState = "pending"
	SearchUnknown           SearchState = "unknown"
)

type SearchResult struct {
	Found     bool
	State     SearchState
	Amount    int64
	Refunded  int64
	Code      string
	Message   string
	AuthCode  string
	RRN       string
	ErrorKind ErrorKind
	Raw       map[string]any
}

type PointsInquiryRequest struct {
	OrderID  string
	Card     Card
	Customer Customer
	Amount   int64
	Currency Currency
}

type PointsInquiryResult struct {
	OK          bool
	Balances    []PointBalance
	TotalAmount int64
	Code        string
	Message     string
	ErrorKind   ErrorKind
	Raw         map[string]any
}

// Credentials, sağlayıcı kimlik bilgileridir (çözülmüş).
type Credentials map[string]string

// Env, tek bir çağrının çalışma ortamıdır.
type Env struct {
	ProviderCode string
	Creds        Credentials
	Environment  Environment
	HTTP         HTTPDoer
	Now          func() time.Time
}

// NowUnixNano şu anki zaman (nanosaniye) — nonce/rastgele anahtar üretimi için.
func (e *Env) NowUnixNano() int64 { return e.now().UnixNano() }

func (e *Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// Req zorunlu alanı okur.
func (c Credentials) Req(key string) (string, error) {
	v := strings.TrimSpace(c[key])
	if v == "" {
		return "", &ConfigError{Msg: "Eksik üye işyeri bilgisi: " + key}
	}
	return v, nil
}

// Opt opsiyonel alanı okur.
func (c Credentials) Opt(key, def string) string {
	if v := strings.TrimSpace(c[key]); v != "" {
		return v
	}
	return def
}

// ConfigError, hatalı/eksik üye işyeri yapılandırmasıdır (failover yapılmaz).
type ConfigError struct{ Msg string }

func (e *ConfigError) Error() string { return e.Msg }

// ---- Sağlayıcı arayüzleri (interface segregation) ----

// Provider tüm sağlayıcıların taban arayüzüdür.
type Provider interface {
	Definition() Definition
}

// Seller: nonsecure satış / ön provizyon (+ puanlı satış).
type Seller interface {
	Sale(ctx context.Context, env *Env, req *PaymentRequest) *TxResult
}

// ThreeDSer: 3D Secure akışı.
type ThreeDSer interface {
	Begin3DS(ctx context.Context, env *Env, req *ThreeDSRequest) (*ThreeDSBegin, *TxResult)
	Complete3DS(ctx context.Context, env *Env, req *ThreeDSRequest, callback map[string]string, state map[string]string) *TxResult
}

type PostAuthorizer interface {
	PostAuth(ctx context.Context, env *Env, req *PostAuthRequest) *TxResult
}
type Canceller interface {
	Cancel(ctx context.Context, env *Env, req *CancelRequest) *TxResult
}
type Refunder interface {
	Refund(ctx context.Context, env *Env, req *RefundRequest) *TxResult
}
type Searcher interface {
	Search(ctx context.Context, env *Env, req *SearchRequest) *SearchResult
}
type PointsInquirer interface {
	PointsInquiry(ctx context.Context, env *Env, req *PointsInquiryRequest) *PointsInquiryResult
}

// WalletConfigurer Google Pay / Apple Pay destekleyen sağlayıcılardır. WalletConfig barındırılan ödeme sayfasındaki
// cüzdan bileşeninin ihtiyaç duyduğu gizli olmayan ayarları döner; hesapta cüzdan için gerekli alanlar yoksa ErrWalletOff.
// Ödemenin kendisi Begin3DS / Complete3DS ile, PaymentRequest.Wallet dolu olarak yapılır.
type WalletConfigurer interface {
	WalletConfig(ctx context.Context, env *Env, q WalletQuery) (*WalletConfig, error)
}

// ErrWalletOff hesapta cüzdan ödemesi için gerekli ayarların (yayınlanabilir anahtar vb.) girilmediğini bildirir.
var ErrWalletOff = &ConfigError{Msg: "Bu hesapta Google Pay / Apple Pay için gerekli ayarlar girilmemiş"}

// AsyncConfirmer: 3D adımında tahsilatı sağlayıcının kendisi tamamlayan modeller (3D Pay / ortak ödeme; PayTR, Tosla ...).
// Müşteri callback'e hiç dönmese de para çekilmiş olabilir; bu yüzden terk edilmiş gibi görünen 3D ödemeler
// zaman aşımına uğratılmadan önce sağlayıcıda sorgulanır.
type AsyncConfirmer interface {
	ConfirmsAsync() bool
}

// NotifyResult sağlayıcının sunucudan sunucuya bildiriminin (imzası doğrulanmış) içeriğidir.
type NotifyResult struct {
	OrderID  string // gateway'in sağlayıcıya gönderdiği sipariş no
	Approved bool
	Amount   int64 // kuruş (0 = bildirilmedi)
	Code     string
	Message  string
	Raw      map[string]any
}

// Notifier: sağlayıcı bildirim (webhook) uç noktası desteği (/v1/notify/{provider}).
type Notifier interface {
	// NotifyOrderID bildirimden sipariş no'yu okur (hesabı bulmak için; henüz doğrulanmamıştır).
	NotifyOrderID(form map[string]string) string
	// VerifyNotify imzayı hesabın kimlik bilgileriyle doğrular; geçersizse ok=false.
	VerifyNotify(env *Env, form map[string]string) (res *NotifyResult, ok bool)
	// NotifyReply sağlayıcının beklediği başarılı yanıt gövdesi (ör. "OK").
	NotifyReply() string
}
