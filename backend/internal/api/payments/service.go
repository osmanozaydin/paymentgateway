package payments

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/bins"
	"paymentgateway/internal/api/risk"
	"paymentgateway/internal/api/routing"
	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

const providerTimeout = 28 * time.Second

// RiskChecker üye işyerinin risk kurallarını değerlendirir (risk.Service uygular).
type RiskChecker interface {
	Check(ctx context.Context, merchantID string, in risk.Input) (risk.Decision, error)
}

// Router yönlendirme kararını verir (routing.Service uygular).
type Router interface {
	Route(ctx context.Context, merchantID, env string, q routing.Query) (routing.Decision, error)
}

// AccountStore hesap çalışma-zamanı görünümü sağlar (accounts.Service uygular).
type AccountStore interface {
	RuntimeByID(ctx context.Context, merchantID, accountID string) (*accounts.Runtime, error)
	Runtime(ctx context.Context, merchantID, env string) ([]*accounts.Runtime, error)
}

// BinResolver kart BIN çözümleyicisi (bins.Index uygular).
type BinResolver interface {
	Resolve(pan string) bins.Info
}

// Publisher ödeme olaylarını webhook'lara iletir (webhooks modülü uygular). nil olabilir.
type Publisher interface {
	Publish(ctx context.Context, merchantID, mode, eventType string, data any)
}

// QuotaChecker canlı ödeme öncesi abonelik paketinin günlük işlem sınırını denetler (billing modülü uygular). nil olabilir.
type QuotaChecker interface {
	CheckDailyQuota(ctx context.Context, merchantID string) error
}

// Service ödeme orkestrasyonunu yürütür.
type Service struct {
	db       *dbx.DB
	repo     *Repo
	router   Router
	accounts AccountStore
	bins     BinResolver
	events   Publisher
	quota    QuotaChecker
	risk     RiskChecker
	log      *slog.Logger
	http     vpos.HTTPDoer
	secret   *cryptox.SecretBox // 3D dönüşünde kart gerektiren sağlayıcılar için geçici mühürleme
	apiURL   string             // https://api.paymentgateway.com.tr
	now      func() time.Time
}

type Config struct {
	DB        *dbx.DB
	Router    Router
	Accounts  AccountStore
	Bins      BinResolver
	Events    Publisher
	Quota     QuotaChecker
	Risk      RiskChecker
	Log       *slog.Logger
	HTTP      vpos.HTTPDoer
	Secret    *cryptox.SecretBox
	PublicURL string
}

func NewService(c Config) *Service {
	return &Service{db: c.DB, repo: NewRepo(c.DB), router: c.Router, accounts: c.Accounts, bins: c.Bins, events: c.Events, quota: c.Quota, risk: c.Risk, log: c.Log, http: c.HTTP, secret: c.Secret,
		apiURL: strings.TrimRight(c.PublicURL, "/"), now: time.Now}
}

// Actor işlemi yapan bağlamdır.
type Actor struct {
	MerchantID        string
	Mode              string // test | live
	IP                string // isteği yapanın IP'si (müşteri IP'si verilmediyse yedek)
	By                string // e-posta / anahtar kimliği (denetim)
	IdempotencyKey    string
	CheckoutSessionID string
}

// CardInput istemciden gelen kart bilgisi (asla saklanmaz/loglanmaz).
type CardInput struct {
	Number   string `json:"number"`
	ExpMonth string `json:"expMonth"`
	ExpYear  string `json:"expYear"`
	CVV      string `json:"cvv"`
	Holder   string `json:"holder"`
}

func (c CardInput) String() string { return "CardInput(" + vpos.MaskPAN(c.Number) + ")" }

type CustomerInput struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
	IP    string `json:"ip"`
}

type PointsInput struct {
	Amount int64 `json:"amount"`
}

// CreateInput ödeme başlatma girdisi.
type CreateInput struct {
	Amount          int64          `json:"amount"`
	Currency        string         `json:"currency"`
	Installment     int            `json:"installment"`
	Kind            string         `json:"kind"`   // sale | preauth
	Secure          *bool          `json:"secure"` // varsayılan true
	Card            CardInput      `json:"card"`
	MerchantOrderID string         `json:"merchantOrderId"`
	Description     string         `json:"description"`
	Customer        CustomerInput  `json:"customer"`
	ReturnURL       string         `json:"returnUrl"`
	Points          *PointsInput   `json:"points"`
	Metadata        map[string]any `json:"metadata"`
	AccountID       string         `json:"accountId"` // verilirse yönlendirme atlanır
	Mode            string         `json:"mode"`      // yalnızca panel kullanıcıları için (API anahtarı modu belirler)
	// Kart kasası:
	CardID      string `json:"cardId"`      // kayıtlı kartla öde (card alanı yerine; cvv opsiyonel)
	SaveCard    bool   `json:"saveCard"`    // ödeme onaylanırsa kartı customerRef için kaydet
	CustomerRef string `json:"customerRef"` // üye işyerinin müşteri kimliği (saveCard için zorunlu)
	Recurring   bool   `json:"recurring"`   // üye işyeri başlatımlı tekrarlayan tahsilat: kayıtlı kart, 3D'siz
	// Insurance: sigorta sektörü tahsilatı — card yerine kartın ilk 8 / son 4 hanesi ve kart sahibinin kimlik numarası (3D'siz, TL).
	Insurance *InsuranceInput `json:"insurance"`
	// Wallet: Google Pay / Apple Pay — card yerine cüzdanın, accountId ile belirtilen sağlayıcı hesabına (Stripe, Adyen) ait jetonu.
	Wallet *WalletInput `json:"wallet"`

	storedCard bool // kart kasadan geldi (CVV zorunlu değil)
}

// ChargeInput kayıtlı karttan üye işyeri başlatımlı (MIT) tahsilat — tekrarlayan ödeme ve abonelik tahsilatı için.
type ChargeInput struct {
	MerchantID      string
	Mode            string
	CardID          string
	Amount          int64
	Currency        string
	Description     string
	MerchantOrderID string
	IdempotencyKey  string // aynı anahtar = aynı ödeme (yeniden denemede çifte çekim olmaz)
	Metadata        map[string]any
	By              string
}

// ChargeStoredCard kayıtlı karttan 3D'siz tahsilat yapar. Hata yalnızca istek geçersizse döner; ret sonucu ödeme durumundadır.
func (s *Service) ChargeStoredCard(ctx context.Context, in ChargeInput) (*Payment, error) {
	res, err := s.Create(ctx, Actor{MerchantID: in.MerchantID, Mode: in.Mode, By: firstNonEmpty(in.By, "recurring"), IdempotencyKey: in.IdempotencyKey}, CreateInput{
		Amount: in.Amount, Currency: in.Currency, Installment: 1, Kind: "sale", CardID: in.CardID, Recurring: true,
		MerchantOrderID: in.MerchantOrderID, Description: in.Description, Metadata: in.Metadata,
	})
	if err != nil {
		return nil, err
	}
	return res.Payment, nil
}

// Result ödeme + (varsa) sonraki adım.
type Result struct {
	Payment    *Payment
	NextAction *NextAction
}

func (s *Service) View(p *Payment, na *NextAction) View {
	v := ToView(p)
	v.NextAction = na
	return v
}

var validCurrencies = map[string]bool{"TRY": true, "USD": true, "EUR": true, "GBP": true}

// InsuranceInput sigorta sektörü (ilk 8 / son 4 + TCKN/VKN/YKN) tahsilat bilgisidir.
type InsuranceInput struct {
	CardFirst8     string `json:"cardFirst8"`
	CardLast4      string `json:"cardLast4"`
	IdentityNumber string `json:"identityNumber"` // TCKN / YKN (11) ya da VKN (10)
}

// WalletInput Google Pay / Apple Pay ödeme jetonudur. Jeton yalnızca üretildiği sağlayıcı hesabında geçerlidir;
// bu yüzden accountId zorunludur. Stripe: Stripe.js'in döndüğü pm_… (ya da Google Pay "stripe" ağ geçidi jetonu tok_…).
// Adyen: Adyen Web bileşeninin onSubmit'te verdiği paymentMethod.googlePayToken / applePayToken.
type WalletInput struct {
	Type  string `json:"type"` // google_pay | apple_pay
	Token string `json:"token"`
}

func (w WalletInput) String() string { return "WalletInput(" + w.Type + ")" }

// pan BIN çözümlemesi ve risk için kullanılacak kart numarası (sigortada yalnızca ilk 8 hane).
func (in *CreateInput) pan() string {
	if in.Insurance != nil {
		return in.Insurance.CardFirst8
	}
	return in.Card.Number
}

func (in *CreateInput) last4() string {
	if in.Wallet != nil {
		return ""
	}
	if in.Insurance != nil {
		return in.Insurance.CardLast4
	}
	return last4(in.Card.Number)
}

func digitsN(s string, n ...int) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	for _, l := range n {
		if len(s) == l {
			return true
		}
	}
	return false
}

func (s *Service) validateCreate(act Actor, in *CreateInput) error {
	v := httpx.NewValidation()
	if in.Currency == "" {
		in.Currency = "TRY"
	}
	in.Currency = strings.ToUpper(in.Currency)
	if in.Installment == 0 {
		in.Installment = 1
	}
	if in.Kind == "" {
		in.Kind = "sale"
	}
	v.Check(in.Kind == "sale" || in.Kind == "preauth", "kind", "sale veya preauth olmalı")
	v.Check(in.Amount > 0 && in.Amount <= 1_000_000_000_00, "amount", "kuruş cinsinden pozitif tamsayı olmalı (100,25 TL = 10025)")
	v.Check(validCurrencies[in.Currency], "currency", "TRY, USD, EUR veya GBP olmalı")
	v.Check(in.Installment >= 1 && in.Installment <= 12, "installment", "1-12 arasında olmalı")
	if in.Wallet != nil {
		w := in.Wallet
		w.Type, w.Token = strings.ToLower(strings.TrimSpace(w.Type)), strings.TrimSpace(w.Token)
		v.Check(w.Type == string(vpos.WalletGooglePay) || w.Type == string(vpos.WalletApplePay), "wallet.type", "google_pay veya apple_pay olmalı")
		v.Check(w.Token != "" && len(w.Token) <= 20000, "wallet.token", "cüzdan jetonu zorunlu")
		v.Check(in.AccountID != "", "accountId", "cüzdan jetonu belirli bir sağlayıcı hesabına aittir; accountId zorunlu")
		v.Check(in.Card.Number == "" && in.CardID == "" && in.Insurance == nil, "card", "wallet ile birlikte kart bilgisi gönderilmez")
		v.Check(in.Points == nil && !in.SaveCard && !in.Recurring, "wallet", "puan, kart kaydı ve tekrarlayan tahsilatla birlikte kullanılamaz")
		v.Check(len(in.MerchantOrderID) <= 64, "merchantOrderId", "en fazla 64 karakter")
		v.Check(len(in.Description) <= 255, "description", "en fazla 255 karakter")
		if in.ReturnURL != "" {
			u, err := url.Parse(in.ReturnURL)
			ok := err == nil && (u.Scheme == "https" || (act.Mode == "test" && u.Scheme == "http")) && u.Host != ""
			v.Check(ok, "returnUrl", "geçerli bir https adresi olmalı (test modunda http de olur)")
		}
		return v.Err()
	}
	if in.Insurance != nil {
		ins := in.Insurance
		ins.CardFirst8, ins.CardLast4, ins.IdentityNumber = vpos.DigitsOnly(ins.CardFirst8), vpos.DigitsOnly(ins.CardLast4), vpos.DigitsOnly(ins.IdentityNumber)
		v.Check(digitsN(ins.CardFirst8, 8), "insurance.cardFirst8", "kartın ilk 8 hanesi olmalı")
		v.Check(digitsN(ins.CardLast4, 4), "insurance.cardLast4", "kartın son 4 hanesi olmalı")
		v.Check(digitsN(ins.IdentityNumber, 10, 11), "insurance.identityNumber", "TCKN/YKN 11, VKN 10 haneli olmalı")
		v.Check(in.Card.Number == "" && in.CardID == "", "card", "insurance ile birlikte kart bilgisi gönderilmez")
		v.Check(in.Kind == "sale", "kind", "sigorta tahsilatı yalnızca satıştır")
		v.Check(in.Currency == "TRY", "currency", "sigorta tahsilatı yalnızca TRY")
		v.Check(in.Points == nil && !in.SaveCard && !in.Recurring, "insurance", "puan, kart kaydı ve tekrarlayan tahsilatla birlikte kullanılamaz")
		v.Check(len(in.MerchantOrderID) <= 64, "merchantOrderId", "en fazla 64 karakter")
		v.Check(len(in.Description) <= 255, "description", "en fazla 255 karakter")
		v.Check(in.Installment >= 1 && in.Installment <= 12, "installment", "1-12 arasında olmalı")
		return v.Err()
	}
	num := vpos.DigitsOnly(in.Card.Number)
	v.Check(vpos.Luhn(num), "card.number", "geçersiz kart numarası")
	mm, yy := in.Card.ExpMonth, in.Card.ExpYear
	okDate := false
	if m, y := atoi(mm), atoi(yy); m >= 1 && m <= 12 && y > 0 {
		if y < 100 {
			y += 2000
		}
		now := s.now()
		okDate = y > now.Year() || (y == now.Year() && m >= int(now.Month()))
		in.Card.ExpMonth = fmt.Sprintf("%02d", m)
		in.Card.ExpYear = fmt.Sprintf("%04d", y)
	}
	v.Check(okDate, "card.expMonth", "son kullanma tarihi geçersiz veya geçmiş")
	cvvOK := len(in.Card.CVV) == 3 || len(in.Card.CVV) == 4 || (in.storedCard && in.Card.CVV == "")
	for _, c := range in.Card.CVV {
		if c < '0' || c > '9' {
			cvvOK = false
		}
	}
	v.Check(cvvOK, "card.cvv", "3 veya 4 haneli olmalı")
	if in.SaveCard {
		v.Check(validCustomerRef(in.CustomerRef), "customerRef", "kart kaydı için zorunlu, en fazla 64 karakter")
		v.Check(in.Points == nil, "saveCard", "puanlı ödemede kart kaydedilemez")
	}
	in.Card.Number = num
	v.Check(len(in.MerchantOrderID) <= 64, "merchantOrderId", "en fazla 64 karakter")
	v.Check(len(in.Description) <= 255, "description", "en fazla 255 karakter")
	if in.ReturnURL != "" {
		u, err := url.Parse(in.ReturnURL)
		ok := err == nil && (u.Scheme == "https" || (act.Mode == "test" && u.Scheme == "http")) && u.Host != ""
		v.Check(ok, "returnUrl", "geçerli bir https adresi olmalı (test modunda http de olur)")
	}
	if in.Points != nil {
		v.Check(in.Points.Amount > 0 && in.Points.Amount <= in.Amount, "points.amount", "0'dan büyük ve toplam tutarı aşmayan kuruş tutarı olmalı")
	}
	return v.Err()
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func secureOf(in CreateInput) bool { return in.Secure == nil || *in.Secure }

// Create ödemeyi başlatır: BIN çözümle → yönlendir → sağlayıcıyı çağır (failover ile) → sonucu kaydet.
func (s *Service) Create(ctx context.Context, act Actor, in CreateInput) (*Result, error) {
	if act.Mode != "test" && act.Mode != "live" {
		return nil, httpx.Unprocessable(map[string]string{"mode": "test veya live olmalı"})
	}
	var stored *Card
	if in.CardID != "" {
		if in.SaveCard {
			return nil, httpx.Unprocessable(map[string]string{"saveCard": "kayıtlı kartla ödemede kullanılamaz"})
		}
		c, pan, err := s.cardForPayment(ctx, act.MerchantID, act.Mode, in.CardID)
		if err != nil {
			return nil, err
		}
		stored = c
		in.Card = CardInput{Number: pan, ExpMonth: c.ExpMonth, ExpYear: c.ExpYear, CVV: in.Card.CVV, Holder: firstNonEmpty(in.Card.Holder, c.Holder)}
		in.storedCard = true
	}
	if in.Wallet != nil {
		on := true // cüzdan ödemesi 3D yolundan geçer: banka ek doğrulama isterse müşteri yönlendirilir
		in.Secure = &on
	}
	if in.Insurance != nil {
		off := false // sigorta tahsilatı 3D'siz yapılır (kart numarasının tamamı yoktur)
		in.Secure = &off
	}
	if in.Recurring {
		if stored == nil {
			return nil, httpx.Unprocessable(map[string]string{"recurring": "tekrarlayan tahsilat kayıtlı kart (cardId) gerektirir"})
		}
		off := false // üye işyeri başlatımlı tahsilatta kart sahibi mevcut değildir: 3D yapılamaz
		in.Secure = &off
	}
	if err := s.validateCreate(act, &in); err != nil {
		return nil, err
	}
	// Idempotency: aynı anahtar → aynı ödeme.
	if act.IdempotencyKey != "" {
		if len(act.IdempotencyKey) > 128 {
			return nil, httpx.Unprocessable(map[string]string{"Idempotency-Key": "en fazla 128 karakter"})
		}
		if ex, err := s.repo.ByIdempotency(ctx, act.MerchantID, act.Mode, act.IdempotencyKey); err == nil {
			return &Result{Payment: ex}, nil
		} else if !dbx.IsNoRows(err) {
			return nil, err
		}
	}
	// Abonelik paketinin günlük sınırı yalnızca canlı modda uygulanır (tekrar gönderimler yukarıda yeni işlem sayılmadan döner).
	if act.Mode == "live" && s.quota != nil {
		if err := s.quota.CheckDailyQuota(ctx, act.MerchantID); err != nil {
			return nil, err
		}
	}

	info := s.bins.Resolve(in.pan())
	if info.Type == "" {
		info.Type = "credit" // BIN bilinmiyorsa en yaygın varsayım
	}
	if info.Origin == "" {
		info.Origin = "domestic"
	}
	secure := secureOf(in)
	custIP := firstNonEmpty(in.Customer.IP, act.IP)

	// Risk kuralları yönlendirmeden önce: engelle ya da 3D Secure'u zorunlu kıl.
	var riskDec risk.Decision
	if s.risk != nil {
		bin := in.pan()
		if len(bin) > 8 {
			bin = bin[:8]
		}
		d, err := s.risk.Check(ctx, act.MerchantID, risk.Input{Mode: act.Mode, BIN: bin, KeyBIN: info.BIN, Last4: in.last4(), Brand: info.Brand, CardType: info.Type,
			Origin: info.Origin, Currency: in.Currency, Amount: in.Amount, IP: custIP, Email: in.Customer.Email})
		if err != nil {
			s.log.Warn("risk kuralları okunamadı; ödeme kuralsız devam ediyor", "merchant", act.MerchantID, "err", err)
		}
		riskDec = d
		// Kart sahibinin bulunmadığı tekrarlayan tahsilatta 3D yapılamaz; 3D zorunluluğu bu ödemeyi engeller.
		if d.Action == risk.ActionRequire3DS && (in.Recurring || in.Insurance != nil) {
			riskDec.Action = risk.ActionBlock
		} else if d.Action == risk.ActionRequire3DS {
			secure = true
		}
	}

	cap := vpos.CapSale
	switch {
	case in.Wallet != nil:
		cap = vpos.CapWallet
	case in.Insurance != nil:
		cap = vpos.CapInsuranceSale
	case in.Points != nil:
		cap = vpos.CapPointsSale
	case in.Kind == "preauth" && secure:
		cap = vpos.CapPreauth3D
	case in.Kind == "preauth":
		cap = vpos.CapPreauth
	case secure:
		cap = vpos.CapSale3D
	}

	p := &Payment{
		ID: idgen.New("pay"), MerchantID: act.MerchantID, Mode: act.Mode, MerchantOrderID: in.MerchantOrderID, Kind: in.Kind, Status: StatusPending,
		Amount: in.Amount, Currency: in.Currency, Installment: in.Installment, Secure: secure,
		CardBIN: info.BIN, CardLast4: in.last4(), CardBrand: info.Brand, CardType: info.Type, CardFamily: info.Family, CardIssuer: info.IssuerKey, CardOrigin: info.Origin,
		Customer: map[string]any{"email": in.Customer.Email, "name": in.Customer.Name, "phone": in.Customer.Phone, "ip": custIP},
		Metadata: in.Metadata, ReturnURL: in.ReturnURL, Description: in.Description, State: map[string]any{}, ProviderRefs: map[string]string{},
	}
	if in.Wallet != nil {
		p.State["wallet"] = in.Wallet.Type
	}
	p.CreatedAt, p.UpdatedAt = s.now(), s.now()
	if act.IdempotencyKey != "" {
		k := act.IdempotencyKey
		p.IdempotencyKey = &k
	}
	if act.CheckoutSessionID != "" {
		c := act.CheckoutSessionID
		p.CheckoutSessionID = &c
	}
	if stored != nil {
		id := stored.ID
		p.CardID = &id
		if in.Recurring {
			p.Metadata = withMeta(p.Metadata, "recurring", true)
		}
	}
	if err := s.repo.Insert(ctx, p); err != nil {
		if _, dup := dbx.IsUniqueViolation(err); dup && act.IdempotencyKey != "" { // yarış: aynı anda gelen ikinci istek
			if ex, e2 := s.repo.ByIdempotency(ctx, act.MerchantID, act.Mode, act.IdempotencyKey); e2 == nil {
				return &Result{Payment: ex}, nil
			}
		}
		return nil, err
	}
	if stored != nil {
		s.touchCard(ctx, stored.ID)
	}
	if riskDec.Action == risk.ActionBlock {
		s.fail(ctx, p, "risk", "RISK_BLOCKED", "Risk kuralı nedeniyle engellendi: "+riskDec.RuleName)
		return &Result{Payment: p}, nil
	}
	if riskDec.Action != "" {
		p.State["risk"] = map[string]any{"action": riskDec.Action, "ruleId": riskDec.RuleID, "ruleName": riskDec.RuleName, "reason": riskDec.Reason}
	}
	if in.SaveCard {
		// Onay gelene kadar "pending"; onaylanınca etkinleşir, reddedilirse silinir.
		pid := p.ID
		c, err := s.storeCard(ctx, s.db, act.MerchantID, act.Mode, strings.TrimSpace(in.CustomerRef), "pending", in.Card, &pid)
		if err != nil {
			s.log.Error("kart kasaya yazılamadı", "payment", p.ID, "err", err)
		} else {
			p.CardID = &c.ID
			_, _ = s.db.Exec(ctx, `update payments set card_id=$2 where id=$1`, p.ID, c.ID)
		}
	}

	// Yönlendirme
	decision, err := s.route(ctx, act, in, info, cap, secure)
	if err != nil {
		return nil, err
	}
	if len(decision.Candidates) == 0 {
		s.fail(ctx, p, "no_route", "NO_ROUTE", "Bu ödeme için uygun bir sanal POS bulunamadı (hesap, taksit, kart türü veya komisyon tanımlarını kontrol edin)")
		return &Result{Payment: p}, nil
	}

	card := vpos.Card{Number: in.Card.Number, ExpMonth: in.Card.ExpMonth, ExpYear: in.Card.ExpYear, CVV: in.Card.CVV, Holder: in.Card.Holder}
	seq, _ := s.repo.NextSeq(ctx, p.ID)
	var last *attemptOutcome
	var declined *softDecline
	declineRetries := 0
	for i, cand := range decision.Candidates {
		if i >= decision.MaxAttempts {
			break
		}
		retryDecline := decision.RetryDeclines && declineRetries < maxDeclineRetries && i+1 < decision.MaxAttempts && i+1 < len(decision.Candidates)
		out := s.tryCandidate(ctx, p, cand, card, in, custIP, secure, seq+i, retryDecline)
		last = out
		if out.softDecline != nil {
			declined, declineRetries = out.softDecline, declineRetries+1
		}
		switch out.action {
		case actDone: // sonuç kesinleşti (onay/red) ya da 3D adımına geçildi
			return &Result{Payment: p, NextAction: out.next}, nil
		case actNext: // sıradaki adaya geç
			continue
		case actStop: // belirsiz sonuç: failover yok; mutabakat işçisi çözecek
			return &Result{Payment: p}, nil
		}
	}
	// Tüm adaylar tükendi. Geçici red sonrası denenen POS da sonuç vermediyse ödeme o redle sonuçlanır (para çekilmedi).
	if declined != nil {
		s.bindProvider(p, declined.rt, declined.orderID)
		s.finalizeDeclined(ctx, p, declined.res)
		return &Result{Payment: p}, nil
	}
	kind, code, msg := "failed", "ALL_PROVIDERS_FAILED", "Hiçbir sanal POS işlemi tamamlayamadı"
	if last != nil && last.res != nil {
		kind, code, msg = string(last.res.ErrorKind), last.res.Code, last.res.Message
	}
	s.fail(ctx, p, kind, code, msg)
	return &Result{Payment: p}, nil
}

func (s *Service) route(ctx context.Context, act Actor, in CreateInput, info bins.Info, cap vpos.Capability, secure bool) (routing.Decision, error) {
	q := routing.Query{Card: info.CardInfo, Currency: in.Currency, Amount: in.Amount, Installment: in.Installment, Secure: secure, Capability: cap}
	if in.AccountID != "" {
		rt, err := s.accounts.RuntimeByID(ctx, act.MerchantID, in.AccountID)
		if err != nil {
			return routing.Decision{}, httpx.Unprocessable(map[string]string{"accountId": "hesap bulunamadı"})
		}
		if rt.Account.Environment != act.Mode {
			return routing.Decision{}, httpx.Unprocessable(map[string]string{"accountId": "hesap ortamı (" + rt.Account.Environment + ") API modu ile uyuşmuyor"})
		}
		ok, why := rt.Eligible(accounts.Eligibility{Currency: in.Currency, Amount: in.Amount, Secure: secure, CardType: info.Type, Origin: info.Origin, Installment: in.Installment, Capability: cap})
		if !ok {
			return routing.Decision{}, httpx.Unprocessable(map[string]string{"accountId": "hesap bu ödeme için uygun değil: " + why})
		}
		c := routing.Candidate{Account: rt, Reason: "istekte belirtilen hesap"}
		if r, has := rt.Rate(info.Type, info.Origin, in.Installment); has {
			c.Rate, c.HasRate, c.Commission = r, true, accounts.Commission(in.Amount, r)
		}
		return routing.Decision{RuleName: "(hesap belirtildi)", Candidates: []routing.Candidate{c}, MaxAttempts: 1}, nil
	}
	return s.router.Route(ctx, act.MerchantID, act.Mode, q)
}

type action int

const (
	actNext action = iota
	actDone
	actStop
)

type attemptOutcome struct {
	action action
	res    *vpos.TxResult
	next   *NextAction
	// softDecline: geçici red nedeniyle sıradaki adaya geçildi; adaylar biterse ödeme bu redle sonuçlandırılır.
	softDecline *softDecline
}

type softDecline struct {
	rt      *accounts.Runtime
	orderID string
	res     *vpos.TxResult
}

// maxDeclineRetries bir ödemede geçici red sonrası en fazla kaç kez başka POS denenir (kart ağı kuralları gereği düşük tutulur).
const maxDeclineRetries = 1

func (s *Service) env(rt *accounts.Runtime) *vpos.Env {
	return &vpos.Env{ProviderCode: rt.Def.Code, Creds: rt.Creds, Environment: vpos.Environment(rt.Account.Environment), HTTP: s.http}
}

func (s *Service) record(ctx context.Context, p *Payment, seq int, op string, rt *accounts.Runtime, orderID string, status vpos.TxStatus, res *vpos.TxResult, started time.Time) {
	a := Attempt{PaymentID: p.ID, Seq: seq, Op: op, AccountID: rt.ID(), ProviderCode: rt.Def.Code, ProviderOrderID: orderID, Status: string(status),
		LatencyMS: int(time.Since(started).Milliseconds())}
	if res != nil {
		a.ErrorKind, a.Code, a.Message, a.Raw = string(res.ErrorKind), res.Code, res.Message, res.Raw
	}
	if err := s.repo.AddAttempt(ctx, a); err != nil {
		s.log.Error("deneme kaydı yazılamadı", "payment", p.ID, "err", err)
	}
}

// tryCandidate tek bir aday POS'u dener ve sonucu değerlendirir.
func (s *Service) tryCandidate(ctx context.Context, p *Payment, cand routing.Candidate, card vpos.Card, in CreateInput, custIP string, secure bool, seq int, retryDecline bool) *attemptOutcome {
	rt := cand.Account
	prov, ok := vpos.Lookup(rt.Def.Code)
	if !ok {
		return &attemptOutcome{action: actNext, res: vpos.Failure(vpos.ErrConfig, "sağlayıcı kayıtlı değil", "NO_PROVIDER", vpos.TxResult{})}
	}
	orderID := vpos.NewOrderID()
	req := vpos.PaymentRequest{
		OrderID: orderID, Amount: p.Amount, Currency: vpos.Currency(p.Currency), Installment: p.Installment, Kind: p.Kind, Card: card,
		Customer:    vpos.Customer{IP: custIP, Email: in.Customer.Email, Name: in.Customer.Name, Phone: in.Customer.Phone},
		Description: in.Description,
		CardInfo:    vpos.CardInfo{BIN: p.CardBIN, Brand: p.CardBrand, Type: p.CardType, Family: p.CardFamily, IssuerKey: p.CardIssuer, Origin: p.CardOrigin},
	}
	if in.Points != nil {
		req.Points = &vpos.PointsUse{Amount: in.Points.Amount}
	}
	if in.Insurance != nil {
		req.PartialCard = &vpos.PartialCard{First8: in.Insurance.CardFirst8, Last4: in.Insurance.CardLast4, IdentityNo: in.Insurance.IdentityNumber}
	}
	if in.Wallet != nil {
		req.Wallet = &vpos.WalletToken{Type: vpos.WalletType(in.Wallet.Type), Token: in.Wallet.Token}
	}
	env := s.env(rt)
	cctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	started := time.Now()

	// ---- 3D Secure ----
	if secure {
		tds, ok := prov.(vpos.ThreeDSer)
		if !ok {
			return &attemptOutcome{action: actNext, res: vpos.Failure(vpos.ErrUnsupported, "3D Secure desteklenmiyor", "UNSUPPORTED", vpos.TxResult{})}
		}
		token := cryptox.RandomToken(24)
		treq := &vpos.ThreeDSRequest{PaymentRequest: req, CallbackURL: fmt.Sprintf("%s/v1/3ds/callback/%s/%s", s.apiURL, p.ID, token), Lang: "tr"}
		begin, fail := tds.Begin3DS(cctx, env, treq)
		if fail != nil || begin == nil {
			if fail == nil {
				fail = vpos.Failure(vpos.ErrTechnical, "3D başlatılamadı", "NO_3DS", vpos.TxResult{})
			}
			s.record(ctx, p, seq, "begin3ds", rt, orderID, fail.Status, fail, started)
			// 3D başlatma para çekmez: her hatada sıradaki adaya geçmek güvenlidir.
			return &attemptOutcome{action: actNext, res: fail}
		}
		state := map[string]any{"cbTokenHash": cryptox.SHA256Hex(token), "provider": map[string]string{}}
		if in.Wallet != nil {
			state["wallet"] = in.Wallet.Type
		}
		if begin.NeedsCard {
			sealed, serr := s.sealCard(p.ID, card)
			if serr != nil {
				f := vpos.Failure(vpos.ErrConfig, "3D için kart geçici olarak mühürlenemedi", "CARD_SEAL", vpos.TxResult{})
				s.record(ctx, p, seq, "begin3ds", rt, orderID, f.Status, f, started)
				return &attemptOutcome{action: actNext, res: f}
			}
			state["cardSealed"] = sealed
		}
		s.record(ctx, p, seq, "begin3ds", rt, orderID, vpos.StatusPending, nil, started)
		for k, v := range begin.State {
			state["provider"].(map[string]string)[k] = v
		}
		na := toNextAction(begin.Init)
		if begin.Init.Kind == vpos.ThreeDSHTML {
			// Bankanın HTML sayfası (kart verisi içermez) tek kullanımlık adresten sunulur; müşteri tarayıcısı bu adrese yönlendirilir.
			state["tdsHtml"] = begin.Init.HTML
			na = &NextAction{Type: "three_ds", Kind: vpos.ThreeDSRedirect, URL: fmt.Sprintf("%s/v1/3ds/start/%s/%s", s.apiURL, p.ID, token)}
		}
		p.Status, p.State = StatusRequiresAction, state
		s.bindProvider(p, rt, orderID)
		p.Installment = req.Installment
		if err := s.repo.Save(ctx, p); err != nil {
			s.log.Error("ödeme kaydedilemedi", "payment", p.ID, "err", err)
		}
		s.publish(ctx, p, "payment.requires_action")
		return &attemptOutcome{action: actDone, next: na}
	}

	// ---- 3D'siz ----
	seller, ok := prov.(vpos.Seller)
	if !ok {
		return &attemptOutcome{action: actNext, res: vpos.Failure(vpos.ErrUnsupported, "3D'siz satış desteklenmiyor", "UNSUPPORTED", vpos.TxResult{})}
	}
	res := seller.Sale(cctx, env, &req)
	s.record(ctx, p, seq, "sale", rt, orderID, res.Status, res, started)
	return s.handleResult(ctx, p, rt, orderID, res, seq, retryDecline)
}

// handleResult sağlayıcı sonucunu ödeme durumuna işler ve failover kararını verir.
func (s *Service) handleResult(ctx context.Context, p *Payment, rt *accounts.Runtime, orderID string, res *vpos.TxResult, seq int, retryDecline bool) *attemptOutcome {
	switch {
	case res.Approved():
		s.bindProvider(p, rt, orderID)
		s.finalizeApproved(ctx, p, rt, res)
		return &attemptOutcome{action: actDone, res: res}
	case res.Status == vpos.StatusDeclined && retryDecline && vpos.ClassifyDecline(rt.Def.Code, res.Code, res.Message) == vpos.DeclineSoft:
		// POS/acquirer kaynaklı geçici red: para çekilmedi; aynı ödeme sıradaki POS'ta bir kez denenir.
		s.log.Info("geçici red, sıradaki POS deneniyor", "payment", p.ID, "provider", rt.Def.Code, "code", res.Code)
		return &attemptOutcome{action: actNext, res: res, softDecline: &softDecline{rt: rt, orderID: orderID, res: res}}
	case res.Status == vpos.StatusDeclined:
		s.bindProvider(p, rt, orderID)
		s.finalizeDeclined(ctx, p, res)
		return &attemptOutcome{action: actDone, res: res}
	case res.Pending:
		// Sağlayıcı sonucu henüz kesinleştirmedi: failover yok, mutabakat/bildirim çözecek.
		s.bindProvider(p, rt, orderID)
		s.markPending(ctx, p, res)
		return &attemptOutcome{action: actStop, res: res}
	case res.Ambiguous:
		// İstek bankaya ulaşmış olabilir: önce aynı hesapta sorgula, sonra karar ver.
		s.bindProvider(p, rt, orderID)
		switch s.resolveAmbiguous(ctx, p, rt, orderID, seq) {
		case ambApproved:
			s.finalizeApproved(ctx, p, rt, &vpos.TxResult{Status: vpos.StatusApproved, Message: "sorgu ile doğrulandı"})
			return &attemptOutcome{action: actDone, res: res}
		case ambNotFound:
			return &attemptOutcome{action: actNext, res: res} // işlem yapılmamış: failover güvenli
		default:
			p.ErrorKind, p.ErrorCode, p.ErrorMessage = "unknown_outcome", res.Code, "Sağlayıcıdan yanıt alınamadı; sonuç doğrulanıyor"
			p.Status = StatusPending // mutabakat işçisi çözecek
			_ = s.repo.Save(ctx, p)
			return &attemptOutcome{action: actStop, res: res}
		}
	default: // config, technical(retryable), unsupported, 3ds_failed...
		return &attemptOutcome{action: actNext, res: res}
	}
}

type ambiguity int

const (
	ambUnknown ambiguity = iota
	ambApproved
	ambNotFound
)

// resolveAmbiguous belirsiz sonuçlu işlemi sağlayıcıda sorgular.
func (s *Service) resolveAmbiguous(ctx context.Context, p *Payment, rt *accounts.Runtime, orderID string, seq int) ambiguity {
	prov, _ := vpos.Lookup(rt.Def.Code)
	searcher, ok := prov.(vpos.Searcher)
	if !ok {
		return ambUnknown
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	sr := searcher.Search(cctx, s.env(rt), &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: orderID, Currency: vpos.Currency(p.Currency), OriginalAmount: p.Amount, Refs: p.ProviderRefs, CustomerIP: ""}})
	switch {
	case sr.ErrorKind != "":
		return ambUnknown
	case sr.Found && (sr.State == vpos.SearchApproved || sr.State == vpos.SearchPreauth):
		p.AuthCode, p.RRN = firstNonEmpty(sr.AuthCode, p.AuthCode), firstNonEmpty(sr.RRN, p.RRN)
		return ambApproved
	case !sr.Found:
		return ambNotFound
	case sr.State == vpos.SearchDeclined:
		return ambNotFound
	}
	return ambUnknown
}

func (s *Service) bindProvider(p *Payment, rt *accounts.Runtime, orderID string) {
	acc, code, ord := rt.ID(), rt.Def.Code, orderID
	p.AccountID, p.ProviderCode, p.ProviderOrderID = &acc, &code, &ord
}

// finalizeApproved onay sonucunu işler: durum, komisyon, olay.
func (s *Service) finalizeApproved(ctx context.Context, p *Payment, rt *accounts.Runtime, res *vpos.TxResult) {
	now := s.now()
	if p.Kind == "preauth" {
		p.Status = StatusAuthorized
	} else {
		p.Status, p.CapturedAmount = StatusCaptured, p.Amount
	}
	p.AuthCode, p.RRN, p.ProviderTxID = firstNonEmpty(res.AuthCode, p.AuthCode), firstNonEmpty(res.RRN, p.RRN), firstNonEmpty(res.ProviderTxID, p.ProviderTxID)
	if res.Refs != nil {
		if p.ProviderRefs == nil {
			p.ProviderRefs = map[string]string{}
		}
		for k, v := range res.Refs {
			p.ProviderRefs[k] = v
		}
	}
	if res.PointsUsed > 0 {
		p.PointsUsed = res.PointsUsed
	}
	if res.Installment > 0 {
		p.Installment = res.Installment
	}
	p.ErrorKind, p.ErrorCode, p.ErrorMessage = "", "", ""
	p.State = settledState(p.State)
	s.applyCommission(p, rt, p.Amount)
	p.CompletedAt = &now
	s.activatePendingCard(ctx, p)
	if err := s.repo.Save(ctx, p); err != nil {
		s.log.Error("onaylanan ödeme kaydedilemedi", "payment", p.ID, "err", err)
	}
	if p.Kind == "preauth" {
		s.publish(ctx, p, "payment.authorized")
	} else {
		s.publish(ctx, p, "payment.captured")
	}
}

func (s *Service) applyCommission(p *Payment, rt *accounts.Runtime, base int64) {
	if r, ok := rt.Rate(p.CardType, p.CardOrigin, p.Installment); ok {
		rate := r.Rate
		p.CommissionRate = &rate
		p.CommissionAmount = accounts.Commission(base, r)
		p.NetAmount = base - p.CommissionAmount
	} else {
		p.CommissionRate, p.CommissionAmount, p.NetAmount = nil, 0, base
	}
}

func (s *Service) finalizeDeclined(ctx context.Context, p *Payment, res *vpos.TxResult) {
	now := s.now()
	p.Status, p.CompletedAt = StatusDeclined, &now
	p.ErrorKind, p.ErrorCode, p.ErrorMessage = string(res.ErrorKind), res.Code, res.Message
	p.State = settledState(p.State)
	s.discardPendingCard(ctx, p)
	if err := s.repo.Save(ctx, p); err != nil {
		s.log.Error("reddedilen ödeme kaydedilemedi", "payment", p.ID, "err", err)
	}
	s.publish(ctx, p, "payment.failed")
}

// markPending sonucu sağlayıcıda henüz kesinleşmemiş ödemeyi "pending" bırakır (ret sayılmaz).
func (s *Service) markPending(ctx context.Context, p *Payment, res *vpos.TxResult) {
	p.Status = StatusPending
	p.ErrorKind, p.ErrorCode, p.ErrorMessage = "unknown_outcome", res.Code, firstNonEmpty(res.Message, "Sonuç sağlayıcıda doğrulanıyor")
	if p.ProviderRefs == nil {
		p.ProviderRefs = map[string]string{}
	}
	for k, v := range res.Refs {
		if v != "" {
			p.ProviderRefs[k] = v
		}
	}
	if err := s.repo.Save(ctx, p); err != nil {
		s.log.Error("bekleyen ödeme kaydedilemedi", "payment", p.ID, "err", err)
	}
}

func (s *Service) fail(ctx context.Context, p *Payment, kind, code, msg string) {
	now := s.now()
	p.Status, p.CompletedAt = StatusFailed, &now
	p.ErrorKind, p.ErrorCode, p.ErrorMessage = kind, code, msg
	p.State = settledState(p.State)
	s.discardPendingCard(ctx, p)
	if err := s.repo.Save(ctx, p); err != nil {
		s.log.Error("başarısız ödeme kaydedilemedi", "payment", p.ID, "err", err)
	}
	s.publish(ctx, p, "payment.failed")
}

func (s *Service) publish(ctx context.Context, p *Payment, event string) {
	if s.events == nil {
		return
	}
	s.events.Publish(context.WithoutCancel(ctx), p.MerchantID, p.Mode, event, ToView(p))
}

func toNextAction(init vpos.ThreeDSInit) *NextAction {
	na := &NextAction{Type: "three_ds", Kind: init.Kind, Method: init.Method, Action: init.Action, Fields: init.Fields, URL: init.URL, HTML: init.HTML}
	if init.Kind == vpos.ThreeDSForm {
		na.HTML = vpos.AutoPostHTML(init.Action, init.Fields)
	}
	return na
}

func withMeta(m map[string]any, k string, v any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	m[k] = v
	return m
}

func last4(pan string) string {
	if len(pan) < 4 {
		return ""
	}
	return pan[len(pan)-4:]
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// ---------- 3D callback ----------

// CallbackResult 3D dönüşünün sonucu: ödeme ve müşterinin yönlendirileceği adres.
type CallbackResult struct {
	Payment *Payment
}

// Complete3DS bankanın 3D dönüşünü işler. Aynı callback tekrar gelirse (yenileme/çift gönderim) mevcut sonucu döndürür.
func (s *Service) Complete3DS(ctx context.Context, paymentID, token string, params map[string]string) (*Payment, error) {
	p, err := s.repo.GetAny(ctx, paymentID)
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil, httpx.NotFound("Ödeme bulunamadı")
		}
		return nil, err
	}
	wantHash, _ := p.State["cbTokenHash"].(string)
	if p.Status != StatusRequiresAction {
		// Zaten işlenmiş (ya da hiç 3D beklemiyor): token'ı yine de doğrula, sonra mevcut durumu döndür.
		if wantHash != "" && !cryptox.Equal(cryptox.SHA256Hex(token), wantHash) {
			return nil, httpx.Forbidden("Geçersiz callback")
		}
		return p, nil
	}
	if wantHash == "" || !cryptox.Equal(cryptox.SHA256Hex(token), wantHash) {
		return nil, httpx.Forbidden("Geçersiz callback")
	}
	// Atomik sahiplenme: yalnızca bir eşzamanlı callback devam eder.
	tag, err := s.db.Exec(ctx, `update payments set status='pending', state = state - 'cardSealed', updated_at=now() where id=$1 and status='requires_action'`, p.ID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return s.repo.GetAny(ctx, paymentID)
	}
	p.Status = StatusPending

	rt, err := s.accounts.RuntimeByID(ctx, p.MerchantID, deref(p.AccountID))
	if err != nil {
		s.fail(ctx, p, "config", "ACCOUNT_GONE", "Ödemenin sanal POS hesabı bulunamadı")
		return p, nil
	}
	prov, ok := vpos.Lookup(rt.Def.Code)
	tds, isTDS := prov.(vpos.ThreeDSer)
	if !ok || !isTDS {
		s.fail(ctx, p, "config", "NO_PROVIDER", "Sağlayıcı bulunamadı")
		return p, nil
	}
	provState := map[string]string{}
	if m, ok := p.State["provider"].(map[string]any); ok {
		for k, v := range m {
			if sv, ok := v.(string); ok {
				provState[k] = sv
			}
		}
	}
	custIP, _ := p.Customer["ip"].(string)
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{
		OrderID: deref(p.ProviderOrderID), Amount: p.Amount, Currency: vpos.Currency(p.Currency), Installment: p.Installment, Kind: p.Kind,
		Customer: vpos.Customer{IP: custIP},
	}}
	sealed, _ := p.State["cardSealed"].(string)
	delete(p.State, "cardSealed") // sonraki Save() çağrıları mühürlü kartı geri yazmasın
	if sealed != "" {
		card, cerr := s.openCard(p.ID, sealed)
		if cerr != nil {
			s.fail(ctx, p, "config", "CARD_OPEN", "Geçici kart verisi çözülemedi")
			return p, nil
		}
		req.Card = card
	}
	cctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	started := time.Now()
	res := tds.Complete3DS(cctx, s.env(rt), req, params, provState)
	seq, _ := s.repo.NextSeq(ctx, p.ID)
	s.record(ctx, p, seq, "complete3ds", rt, deref(p.ProviderOrderID), res.Status, res, started)

	switch {
	case res.Approved():
		s.finalizeApproved(ctx, p, rt, res)
	case res.Pending:
		s.markPending(ctx, p, res)
	case res.Ambiguous:
		// Provizyon çağrısı belirsiz kaldı: sorgula; çözülemezse mutabakat işçisine bırak.
		switch s.resolveAmbiguous(ctx, p, rt, deref(p.ProviderOrderID), seq) {
		case ambApproved:
			s.finalizeApproved(ctx, p, rt, &vpos.TxResult{Status: vpos.StatusApproved, Message: "sorgu ile doğrulandı"})
		case ambNotFound:
			s.finalizeDeclined(ctx, p, res)
		default:
			p.ErrorKind, p.ErrorCode, p.ErrorMessage = "unknown_outcome", res.Code, "Sağlayıcıdan yanıt alınamadı; sonuç doğrulanıyor"
			p.Status = StatusPending
			_ = s.repo.Save(ctx, p)
		}
	case res.Status == vpos.StatusDeclined || res.ErrorKind == vpos.Err3DSFailed:
		s.finalizeDeclined(ctx, p, res)
	default:
		s.fail(ctx, p, string(res.ErrorKind), res.Code, res.Message)
	}
	return p, nil
}

// TDSPage HTML türü 3D akışlarında bankanın sayfasını (token doğrulamasıyla) döndürür.
func (s *Service) TDSPage(ctx context.Context, paymentID, token string) (string, error) {
	p, err := s.repo.GetAny(ctx, paymentID)
	if err != nil {
		return "", httpx.NotFound("Ödeme bulunamadı")
	}
	want, _ := p.State["cbTokenHash"].(string)
	html, _ := p.State["tdsHtml"].(string)
	if want == "" || !cryptox.Equal(cryptox.SHA256Hex(token), want) || p.Status != StatusRequiresAction || html == "" {
		return "", httpx.NotFound("3D sayfası bulunamadı veya süresi doldu")
	}
	return html, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// WalletOption barındırılan ödeme sayfasında gösterilecek bir cüzdan seçeneğidir (bir sağlayıcı hesabı).
type WalletOption struct {
	AccountID string            `json:"accountId"`
	Provider  string            `json:"provider"`
	Types     []vpos.WalletType `json:"types"`
	Public    map[string]any    `json:"public"`
}

type walletCacheEntry struct {
	opt     *WalletOption
	expires time.Time
}

var (
	walletOptMu    sync.Mutex
	walletOptCache = map[string]walletCacheEntry{}
)

// WalletOptions üye işyerinin bu ödeme için Google Pay / Apple Pay sunabilen hesaplarını ve tarayıcı bileşeninin
// gizli olmayan ayarlarını döner. Her sağlayıcıdan (stripe, adyen) en fazla bir hesap seçilir; sonuçlar 2 dk önbelleklenir.
func (s *Service) WalletOptions(ctx context.Context, merchantID, mode string, q vpos.WalletQuery) []WalletOption {
	rts, err := s.accounts.Runtime(ctx, merchantID, mode)
	if err != nil {
		return nil
	}
	var out []WalletOption
	seen := map[string]bool{}
	for _, rt := range rts {
		if seen[rt.Def.Code] || !rt.Def.Has(vpos.CapWallet) {
			continue
		}
		if ok, _ := rt.Eligible(accounts.Eligibility{Currency: string(q.Currency), Amount: q.Amount, Secure: true, CardType: "credit", Origin: "domestic", Installment: 1, Capability: vpos.CapWallet}); !ok {
			continue
		}
		prov, ok := vpos.Lookup(rt.Def.Code)
		wc, ok2 := prov.(vpos.WalletConfigurer)
		if !ok || !ok2 {
			continue
		}
		key := fmt.Sprintf("%s|%d|%s|%s", rt.ID(), q.Amount, q.Currency, q.Country)
		walletOptMu.Lock()
		ce, hit := walletOptCache[key]
		walletOptMu.Unlock()
		if !hit || time.Now().After(ce.expires) {
			cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			cfg, err := wc.WalletConfig(cctx, s.env(rt), q)
			cancel()
			ce = walletCacheEntry{expires: time.Now().Add(2 * time.Minute)}
			if err == nil && cfg != nil && len(cfg.Types) > 0 {
				ce.opt = &WalletOption{AccountID: rt.ID(), Provider: cfg.Provider, Types: cfg.Types, Public: cfg.Public}
			} else if err != nil && err != vpos.ErrWalletOff {
				s.log.Warn("cüzdan ayarı alınamadı", "account", rt.ID(), "provider", rt.Def.Code, "err", err)
				ce.expires = time.Now().Add(30 * time.Second)
			}
			walletOptMu.Lock()
			walletOptCache[key] = ce
			walletOptMu.Unlock()
		}
		if ce.opt != nil {
			seen[rt.Def.Code] = true
			out = append(out, *ce.opt)
		}
	}
	return out
}

// HasWalletAccount üye işyerinin bu modda Google Pay / Apple Pay destekleyen etkin bir hesabı olup olmadığını söyler (ağ çağrısı yapmaz).
func (s *Service) HasWalletAccount(ctx context.Context, merchantID, mode string) bool {
	rts, err := s.accounts.Runtime(ctx, merchantID, mode)
	if err != nil {
		return false
	}
	for _, rt := range rts {
		if rt.Account.Status == "active" && rt.Def.Has(vpos.CapWallet) {
			return true
		}
	}
	return false
}

// settledState sonuçlanan ödemede geçici 3D durumunu (jeton özeti, sağlayıcı alanları, şifreli kart) atar;
// kalıcı bilgi olan cüzdan türünü korur.
func settledState(st map[string]any) map[string]any {
	out := map[string]any{}
	if w, ok := st["wallet"].(string); ok {
		out["wallet"] = w
	}
	return out
}
