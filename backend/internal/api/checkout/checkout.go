// Package checkout, müşterinin kart bilgisini girdiği barındırılan ödeme sayfasını (hosted checkout / ödeme linki) sağlar.
// Kart verisi üye işyeri sunucusuna hiç uğramaz; sayfa doğrudan bu servise POST eder.
package checkout

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/api/bins"
	"paymentgateway/internal/api/payments"
	"paymentgateway/internal/api/routing"
	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

//go:embed page.html
var pageHTML string

//go:embed pgw.js
var pgwJS string

//go:embed wallet.html
var walletHTML string

var walletTmpl = template.Must(template.New("wallet").Parse(walletHTML))

var pageTmpl = template.Must(template.New("page").Parse(pageHTML))

// embedResultHTML: JS SDK ile gömülü (iframe) formda 3D Secure dönüşünün sonucunu üst pencereye bildiren köprü
// sayfası. Sayfa hiçbir yere yönlendirmez; yalnızca postMessage gönderir, pgw.js bunu dinler.
const embedResultHTML = `<!doctype html><html lang="tr"><head><meta charset="utf-8"><title>Ödeme sonucu</title>
<style nonce="{{.Nonce}}">body{margin:0;display:grid;place-items:center;min-height:100vh;font-family:Inter,ui-sans-serif,system-ui,sans-serif;color:#5d594f;background:#f4f2ec}</style>
</head><body>Sonuç bildiriliyor…
<script nonce="{{.Nonce}}">
parent.postMessage({source:'pgw',type:'result',status:{{.Status}},paymentId:{{.PaymentID}},orderId:{{.OrderID}},error:{{.Error}}}, '*');
</script>
</body></html>`

var embedResultTmpl = template.Must(template.New("embed-result").Parse(embedResultHTML))

type Session struct {
	ID              string         `db:"id" json:"id"`
	MerchantID      string         `db:"merchant_id" json:"merchantId"`
	Mode            string         `db:"mode" json:"mode"`
	Token           string         `db:"token" json:"-"`
	Amount          int64          `db:"amount" json:"amount"`
	Currency        string         `db:"currency" json:"currency"`
	MerchantOrderID string         `db:"merchant_order_id" json:"merchantOrderId"`
	Description     string         `db:"description" json:"description"`
	Customer        map[string]any `db:"customer" json:"customer"`
	Metadata        map[string]any `db:"metadata" json:"metadata"`
	ReturnURL       string         `db:"return_url" json:"returnUrl"`
	MaxInstallment  int            `db:"max_installment" json:"maxInstallment"`
	Status          string         `db:"status" json:"status"`
	PaymentID       *string        `db:"payment_id" json:"paymentId"`
	SaveCard        bool           `db:"save_card" json:"saveCard"`
	CustomerRef     string         `db:"customer_ref" json:"customerRef"`
	Embed           bool           `db:"embed" json:"embed"` // iframe içine gömülü form: sonuç postMessage ile bildirilir, tam sayfa yönlendirme yapılmaz
	ExpiresAt       time.Time      `db:"expires_at" json:"expiresAt"`
	CreatedAt       time.Time      `db:"created_at" json:"createdAt"`
	URL             string         `db:"-" json:"url,omitempty"`
}

const sessCols = `id, merchant_id, mode, token, amount, currency, merchant_order_id, description, customer, metadata, return_url, max_installment, status, payment_id, save_card, customer_ref, embed, expires_at, created_at`

// MerchantNames üye işyeri görünen adını ve taksit farkı yansıtma tercihini verir (merchants.Service uygular).
type MerchantNames interface {
	DisplayName(ctx context.Context, merchantID string) string
	InstallmentFeePassthrough(ctx context.Context, merchantID string) bool
}

type SessionInput struct {
	Amount          int64          `json:"amount"`
	Currency        string         `json:"currency"`
	MerchantOrderID string         `json:"merchantOrderId"`
	Description     string         `json:"description"`
	Customer        map[string]any `json:"customer"`
	Metadata        map[string]any `json:"metadata"`
	ReturnURL       string         `json:"returnUrl"`
	MaxInstallment  int            `json:"maxInstallment"`
	ExpiresInMin    int            `json:"expiresInMinutes"`
	Mode            string         `json:"mode"`
	SaveCard        bool           `json:"saveCard"`    // ödeme onaylanınca kart customerRef için kaydedilir (sayfada müşteriye bildirilir)
	CustomerRef     string         `json:"customerRef"` // saveCard için zorunlu
	Embed           bool           `json:"embed"`       // JS SDK ile iframe içine gömülecekse true: sonuç tam sayfa yönlendirme yerine postMessage ile bildirilir
}

// Module kernel.Module.
type Module struct {
	applePayFile []byte // Apple Pay alan adı doğrulama dosyası (isteğe bağlı)
	db           dbx.Querier
	pay          *payments.Service
	payMod       *payments.Module
	bins         *bins.Index
	routing      *routing.Service
	names        MerchantNames
	log          *slog.Logger
	baseURL      string
	auth         *authn.Authenticator

	mu        sync.Mutex
	instCache map[string]instEntry
}

type instEntry struct {
	opts    []InstallmentOption
	expires time.Time
}

func NewModule(db dbx.Querier, pay *payments.Service, payMod *payments.Module, idx *bins.Index, rt *routing.Service, names MerchantNames, log *slog.Logger, baseURL string) *Module {
	m := &Module{db: db, pay: pay, payMod: payMod, bins: idx, routing: rt, names: names, log: log, baseURL: strings.TrimRight(baseURL, "/"), instCache: map[string]instEntry{}}
	payMod.Finish = m.finish // 3D dönüşünde müşteriyi checkout akışına geri getir
	return m
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "checkout" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

func (m *Module) create(ctx context.Context, merchantID, mode string, in SessionInput) (*Session, error) {
	v := httpx.NewValidation()
	if in.Currency == "" {
		in.Currency = "TRY"
	}
	in.Currency = strings.ToUpper(in.Currency)
	v.Check(in.Amount > 0 && in.Amount <= 1_000_000_000_00, "amount", "kuruş cinsinden pozitif tamsayı olmalı")
	v.Check(in.Currency == "TRY" || in.Currency == "USD" || in.Currency == "EUR" || in.Currency == "GBP", "currency", "TRY, USD, EUR veya GBP olmalı")
	v.Check(mode == "test" || mode == "live", "mode", "test veya live olmalı")
	if in.MaxInstallment == 0 {
		in.MaxInstallment = 12
	}
	v.Check(in.MaxInstallment >= 1 && in.MaxInstallment <= 12, "maxInstallment", "1-12 arasında olmalı")
	if in.ExpiresInMin == 0 {
		in.ExpiresInMin = 60
	}
	v.Check(in.ExpiresInMin >= 5 && in.ExpiresInMin <= 60*24*7, "expiresInMinutes", "5 dakika - 7 gün arasında olmalı")
	if in.ReturnURL != "" {
		u, err := url.Parse(in.ReturnURL)
		v.Check(err == nil && u.Host != "" && (u.Scheme == "https" || (mode == "test" && u.Scheme == "http")), "returnUrl", "geçerli bir https adresi olmalı")
	}
	v.Check(!in.Embed || in.ReturnURL != "", "returnUrl", "gömülü (embed) oturumlarda zorunludur: formun hangi siteye gömüldüğünü güvenlik amacıyla belirler")
	v.Check(len(in.MerchantOrderID) <= 64, "merchantOrderId", "en fazla 64 karakter")
	in.CustomerRef = strings.TrimSpace(in.CustomerRef)
	v.Check(!in.SaveCard || (in.CustomerRef != "" && len(in.CustomerRef) <= 64), "customerRef", "kart kaydı için zorunlu, en fazla 64 karakter")
	if err := v.Err(); err != nil {
		return nil, err
	}
	cj, _ := json.Marshal(nz(in.Customer))
	mj, _ := json.Marshal(nz(in.Metadata))
	s, err := dbx.One[Session](ctx, m.db, `insert into checkout_sessions (id, merchant_id, mode, token, amount, currency, merchant_order_id, description, customer, metadata, return_url, max_installment, expires_at, save_card, customer_ref, embed)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11,$12,$13,$14,$15,$16) returning `+sessCols,
		idgen.New("chk"), merchantID, mode, cryptox.RandomToken(24), in.Amount, in.Currency, in.MerchantOrderID, in.Description, string(cj), string(mj), in.ReturnURL, in.MaxInstallment,
		time.Now().Add(time.Duration(in.ExpiresInMin)*time.Minute), in.SaveCard, in.CustomerRef, in.Embed)
	if err != nil {
		return nil, err
	}
	s.URL = m.baseURL + "/c/" + s.Token
	return s, nil
}

// CreateSession başka modüllerin (ör. platform abonelik tahsilatı) ödeme sayfası oluşturması içindir.
func (m *Module) CreateSession(ctx context.Context, merchantID, mode string, in SessionInput) (*Session, error) {
	return m.create(ctx, merchantID, mode, in)
}

func nz(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func (m *Module) byToken(ctx context.Context, token string) (*Session, error) {
	s, err := dbx.One[Session](ctx, m.db, `select `+sessCols+` from checkout_sessions where token = $1`, token)
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil, httpx.NotFound("Ödeme sayfası bulunamadı")
		}
		return nil, err
	}
	if s.Status == "open" && time.Now().After(s.ExpiresAt) {
		_, _ = m.db.Exec(ctx, `update checkout_sessions set status='expired' where id=$1 and status='open'`, s.ID)
		s.Status = "expired"
	}
	return s, nil
}

// ---------- Taksit seçenekleri ----------

type InstallmentOption struct {
	Installment    int   `json:"installment"`
	PerInstallment int64 `json:"perInstallment"`
	Total          int64 `json:"total"`
}

func (m *Module) installments(ctx context.Context, s *Session, bin string) ([]InstallmentOption, bins.Info, error) {
	info := m.bins.Resolve(bin)
	if info.Type == "" {
		info.Type = "credit"
	}
	if info.Origin == "" {
		info.Origin = "domestic"
	}
	key := s.ID + "|" + info.BIN
	m.mu.Lock()
	if e, ok := m.instCache[key]; ok && time.Now().Before(e.expires) {
		m.mu.Unlock()
		return e.opts, info, nil
	}
	m.mu.Unlock()

	// Taksit farkı yansıtma: üye işyeri etkinleştirdiyse, tek çekim ile seçilen taksit sayısının banka oranı farkı müşteriye
	// eklenir (üye işyeri hâlâ sipariş tutarının tamamını net alır). Oran bilinmiyorsa (hesapta komisyon tanımlı değilse)
	// fark hesaplanamaz ve tutar değişmeden kalır — tahmini/yanlış bir fark eklenmez.
	passthrough := m.names.InstallmentFeePassthrough(ctx, s.MerchantID)
	var haveBase bool
	var baseRatePct float64
	var baseFixed int64

	var opts []InstallmentOption
	for n := 1; n <= s.MaxInstallment; n++ {
		d, err := m.routing.Route(ctx, s.MerchantID, s.Mode, routing.Query{Card: info.CardInfo, Currency: s.Currency, Amount: s.Amount, Installment: n, Secure: true, Capability: vpos.CapSale3D})
		if err != nil {
			return nil, info, err
		}
		if len(d.Candidates) == 0 {
			continue
		}
		total := s.Amount
		if passthrough && d.Candidates[0].HasRate {
			if n == 1 {
				haveBase, baseRatePct, baseFixed = true, d.Candidates[0].Rate.Rate, d.Candidates[0].Rate.FixedFee
			}
			if haveBase {
				total = s.Amount + installmentFee(s.Amount, baseRatePct, baseFixed, d.Candidates[0].Rate.Rate, d.Candidates[0].Rate.FixedFee)
			}
		}
		opts = append(opts, InstallmentOption{Installment: n, PerInstallment: (total + int64(n) - 1) / int64(n), Total: total})
	}
	m.mu.Lock()
	if len(m.instCache) > 5000 {
		m.instCache = map[string]instEntry{}
	}
	m.instCache[key] = instEntry{opts: opts, expires: time.Now().Add(60 * time.Second)}
	m.mu.Unlock()
	return opts, info, nil
}

// ---------- Ödeme ----------

type payRequest struct {
	Card        payments.CardInput    `json:"card"`
	Wallet      *payments.WalletInput `json:"wallet"`
	AccountID   string                `json:"accountId"` // cüzdan ödemesinde jetonun ait olduğu hesap (wallet çerçevesinden)
	Installment int                   `json:"installment"`
	Email       string                `json:"email"`
	Name        string                `json:"name"`
}

type payResponse struct {
	Status     string               `json:"status"`
	PaymentID  string               `json:"paymentId,omitempty"`
	NextAction *payments.NextAction `json:"nextAction,omitempty"`
	Error      string               `json:"error,omitempty"`
	RedirectTo string               `json:"redirectTo,omitempty"`
}

func (m *Module) doPay(ctx context.Context, s *Session, ip string, in payRequest) (*payResponse, error) {
	if s.Status != "open" {
		return nil, httpx.Conflict("session_closed", "Bu ödeme sayfası artık geçerli değil")
	}
	cust := payments.CustomerInput{Email: in.Email, Name: in.Name}
	if v, ok := s.Customer["email"].(string); ok && cust.Email == "" {
		cust.Email = v
	}
	if v, ok := s.Customer["name"].(string); ok && cust.Name == "" {
		cust.Name = v
	}
	if v, ok := s.Customer["phone"].(string); ok {
		cust.Phone = v
	}
	if in.Card.Holder != "" && cust.Name == "" {
		cust.Name = in.Card.Holder
	}
	installment := maxInt(in.Installment, 1)
	amount := s.Amount
	if in.Wallet != nil {
		// Cüzdan jetonu yalnızca ödeme sayfasının sunduğu hesaplardan birine ait olabilir; tek çekim.
		installment, in.Card = 1, payments.CardInput{}
		if !m.walletAccountAllowed(ctx, s, in.AccountID) {
			return nil, httpx.Unprocessable(map[string]string{"accountId": "bu ödeme için cüzdan hesabı geçersiz"})
		}
	}
	if installment > 1 {
		if opts, _, err := m.installments(ctx, s, in.Card.Number); err != nil {
			m.log.Warn("taksit farkı hesaplanamadı; tutar değiştirilmeden devam ediliyor", "session", s.ID, "err", err)
		} else {
			for _, o := range opts {
				if o.Installment == installment {
					amount = o.Total
					break
				}
			}
		}
	}
	res, err := m.pay.Create(ctx, payments.Actor{MerchantID: s.MerchantID, Mode: s.Mode, IP: ip, By: "checkout", CheckoutSessionID: s.ID}, payments.CreateInput{
		Amount: amount, Currency: s.Currency, Installment: installment, Card: in.Card, MerchantOrderID: s.MerchantOrderID, Description: s.Description,
		Customer: cust, ReturnURL: s.ReturnURL, Metadata: s.Metadata, SaveCard: s.SaveCard && in.Wallet == nil, CustomerRef: s.CustomerRef,
		Wallet: in.Wallet, AccountID: walletAccount(in),
	})
	if err != nil {
		return nil, err
	}
	p := res.Payment
	_, _ = m.db.Exec(ctx, `update checkout_sessions set payment_id=$2 where id=$1`, s.ID, p.ID)
	out := &payResponse{Status: string(p.Status), PaymentID: p.ID, NextAction: res.NextAction}
	switch p.Status {
	case payments.StatusCaptured, payments.StatusAuthorized:
		m.complete(ctx, s)
		out.RedirectTo = m.successURL(s, p)
	case payments.StatusDeclined, payments.StatusFailed:
		out.Error = friendly(p)
	}
	return out, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// installmentFee, tek çekim (base) ile seçilen taksit sayısının banka komisyon oranı farkını kuruş cinsinden hesaplar.
// Oran düşüyorsa (ör. kampanyalı taksit) fark negatif olmaz; müşteriye ekstra ücret yalnızca banka gerçekten daha
// pahalıysa yansıtılır.
func installmentFee(amount int64, baseRatePct float64, baseFixed int64, ratePct float64, fixed int64) int64 {
	diffPct := ratePct - baseRatePct
	if diffPct < 0 {
		diffPct = 0
	}
	diffFixed := fixed - baseFixed
	if diffFixed < 0 {
		diffFixed = 0
	}
	return int64(math.Round(float64(amount)*diffPct/100)) + diffFixed
}

func friendly(p *payments.Payment) string {
	if p.ErrorMessage != "" {
		return p.ErrorMessage
	}
	return "Ödeme tamamlanamadı. Lütfen kart bilgilerinizi kontrol edip tekrar deneyin."
}

func (m *Module) complete(ctx context.Context, s *Session) {
	_, _ = m.db.Exec(ctx, `update checkout_sessions set status='completed' where id=$1 and status='open'`, s.ID)
}

func (m *Module) successURL(s *Session, p *payments.Payment) string {
	if s.ReturnURL == "" {
		return m.baseURL + "/c/" + s.Token + "/done"
	}
	u, err := url.Parse(s.ReturnURL)
	if err != nil {
		return m.baseURL + "/c/" + s.Token + "/done"
	}
	q := u.Query()
	q.Set("paymentId", p.ID)
	q.Set("status", string(p.Status))
	if s.MerchantOrderID != "" {
		q.Set("orderId", s.MerchantOrderID)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// finish 3D dönüşünde çağrılır (payments.Module.Finish): checkout ödemesiyse oturumu sonuçlandırır.
func (m *Module) finish(w http.ResponseWriter, r *http.Request, p *payments.Payment) {
	if p.CheckoutSessionID == nil {
		payments.DefaultFinish(w, r, p)
		return
	}
	s, err := dbx.One[Session](r.Context(), m.db, `select `+sessCols+` from checkout_sessions where id=$1`, *p.CheckoutSessionID)
	if err != nil {
		payments.ResultPage(w, p)
		return
	}
	if s.Embed {
		// Gömülü form: iframe bank'tan dönse bile üst pencere değişmez. Kesin sonuç (başarı/pending) köprü
		// sayfasına, ret ise müşterinin başka kartla denemesi için aynı forma yönlendirilir.
		switch p.Status {
		case payments.StatusCaptured, payments.StatusAuthorized, payments.StatusPending:
			if p.Status != payments.StatusPending {
				m.complete(r.Context(), s)
			}
			v := url.Values{"status": {string(p.Status)}, "paymentId": {p.ID}}
			if s.MerchantOrderID != "" {
				v.Set("orderId", s.MerchantOrderID)
			}
			http.Redirect(w, r, m.baseURL+"/c/"+s.Token+"/embed-result?"+v.Encode(), http.StatusSeeOther)
		default:
			http.Redirect(w, r, m.baseURL+"/c/"+s.Token+"?error="+url.QueryEscape(friendly(p)), http.StatusSeeOther)
		}
		return
	}
	switch p.Status {
	case payments.StatusCaptured, payments.StatusAuthorized:
		m.complete(r.Context(), s)
		http.Redirect(w, r, m.successURL(s, p), http.StatusSeeOther)
	case payments.StatusPending:
		http.Redirect(w, r, m.baseURL+"/c/"+s.Token+"/done?p="+p.ID, http.StatusSeeOther)
	default: // reddedildi: müşteri başka kartla tekrar deneyebilir
		http.Redirect(w, r, m.baseURL+"/c/"+s.Token+"?error="+url.QueryEscape(friendly(p)), http.StatusSeeOther)
	}
}

// ---------- Rotalar ----------

func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	mount := func(g *httpx.Router) {
		g.POST("", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in SessionInput
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			mode := in.Mode
			if p.Kind == authn.KindAPIKey {
				mode = p.Mode
			} else if mode == "" {
				mode = "test"
			}
			s, err := m.create(req.Context(), mid, mode, in)
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusCreated, s)
			return nil
		}, authn.Require(authn.PermPaymentsWrite))
		g.GET("/{id}", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			s, err := dbx.One[Session](req.Context(), m.db, `select `+sessCols+` from checkout_sessions where id=$1 and merchant_id=$2`, req.PathValue("id"), mid)
			if err != nil {
				return httpx.NotFound("Oturum bulunamadı")
			}
			s.URL = m.baseURL + "/c/" + s.Token
			httpx.JSON(w, http.StatusOK, s)
			return nil
		}, authn.Require(authn.PermPaymentsRead))
	}
	mount(r.Group("/v1/checkout/sessions", auth))
	authn.Scoped(r, auth, "/checkout/sessions", mount)

	// Herkese açık sayfa ve uçlar (token = yetki). Kimlik doğrulaması yok; hız sınırı genel middleware'de.
	r.GET("/c/{token}", m.page, pageHeaders)
	r.GET("/c/{token}/installments", m.installmentsHandler, noStore)
	r.POST("/c/{token}/pay", m.payHandler, noStore)
	r.GET("/c/{token}/done", m.donePage, pageHeaders)
	r.GET("/c/{token}/embed-result", m.embedResultPage, pageHeaders)
	r.GET("/c/{token}/wallet", m.walletPage, pageHeaders)
	r.GET("/.well-known/apple-developer-merchantid-domain-association", m.applePayDomainFile)

	// Gömülü form JS SDK'sı: https://pay.<alan-adınız>/pgw.js
	r.GET("/pgw.js", func(w http.ResponseWriter, req *http.Request) error {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, err := w.Write([]byte(pgwJS))
		return err
	})
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// pageHeaders sayfa için ortak güvenlik başlıkları (nonce'lı CSP hariç: frame-ancestors, embed durumuna göre
// değiştiği için ilgili handler'da frameSecurity ile ayrıca ayarlanır).
func pageHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce := cryptox.RandomToken(12)
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), nonceKey{}, nonce)))
	})
}

// frameSecurity, sayfanın bir iframe içine alınıp alınamayacağını belirler. Varsayılan: hiçbir yerden (kart formu
// klasik kullanımda kendi sekmesinde açılır, gömülmesi clickjacking riskidir). embed oturumunda, JS SDK'nın onu
// tanımlı returnUrl kökeninden bir iframe'e gömmesine izin verilir; başka hiçbir site gömemez.
func frameSecurity(w http.ResponseWriter, nonce string, embed bool, returnURL string) {
	ancestors := "'none'"
	if embed {
		if origin := originOf(returnURL); origin != "" {
			ancestors = origin
		}
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'nonce-"+nonce+"'; connect-src 'self'; img-src 'self' data:; frame-src 'self'; base-uri 'none'; frame-ancestors "+ancestors)
	if ancestors == "'none'" {
		w.Header().Set("X-Frame-Options", "DENY") // eski tarayıcılar için ek güvence; CSP'yi destekleyenlerde frame-ancestors üstün gelir
	}
}

func originOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

type nonceKey struct{}

func nonceFrom(ctx context.Context) string {
	s, _ := ctx.Value(nonceKey{}).(string)
	return s
}

func (m *Module) page(w http.ResponseWriter, req *http.Request) error {
	s, err := m.byToken(req.Context(), req.PathValue("token"))
	nonce := nonceFrom(req.Context())
	if err != nil {
		frameSecurity(w, nonce, false, "")
		w.WriteHeader(http.StatusNotFound)
		return errPage(w, nonce, "Ödeme sayfası bulunamadı", "Bağlantı geçersiz olabilir. Lütfen işyeri ile iletişime geçin.")
	}
	frameSecurity(w, nonce, s.Embed, s.ReturnURL)
	if s.Status != "open" {
		msg := "Bu ödeme bağlantısının süresi dolmuş."
		title := "Bağlantı geçersiz"
		if s.Status == "completed" {
			title, msg = "Ödeme zaten tamamlandı", "Bu ödeme bağlantısı ile işlem daha önce tamamlanmış."
		}
		w.WriteHeader(http.StatusGone)
		return errPage(w, nonce, title, msg)
	}
	data := map[string]any{
		"Nonce": nonce, "Token": s.Token, "Merchant": m.names.DisplayName(req.Context(), s.MerchantID), "Amount": FormatMoney(s.Amount, s.Currency),
		"AmountMinor": s.Amount, "Currency": s.Currency, "Description": s.Description, "Order": s.MerchantOrderID, "Mode": s.Mode,
		"Error": req.URL.Query().Get("error"), "Expires": s.ExpiresAt.Format("15:04"), "MaxInst": s.MaxInstallment, "SaveCard": s.SaveCard, "Embed": s.Embed,
		"Wallets": !s.Embed && m.walletsPossible(req.Context(), s),
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return pageTmpl.Execute(w, data)
}

func errPage(w http.ResponseWriter, nonce, title, msg string) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return pageTmpl.Execute(w, map[string]any{"Nonce": nonce, "Fatal": true, "Title": title, "Message": msg})
}

// embedResultPage, iframe içinde tamamlanan 3D dönüşünün sonucunu üst pencereye postMessage ile bildirir.
// Yalnızca embed oturumları buraya yönlendirilir (bkz. finish).
func (m *Module) embedResultPage(w http.ResponseWriter, req *http.Request) error {
	nonce := nonceFrom(req.Context())
	s, err := m.byToken(req.Context(), req.PathValue("token"))
	if err != nil {
		frameSecurity(w, nonce, false, "")
		return httpx.NotFound("Ödeme sayfası bulunamadı")
	}
	frameSecurity(w, nonce, true, s.ReturnURL)
	q := req.URL.Query()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	return embedResultTmpl.Execute(w, map[string]any{
		"Nonce": nonce, "Status": q.Get("status"), "PaymentID": q.Get("paymentId"), "OrderID": q.Get("orderId"), "Error": q.Get("error"),
	})
}

func (m *Module) donePage(w http.ResponseWriter, req *http.Request) error {
	nonce := nonceFrom(req.Context())
	frameSecurity(w, nonce, false, "") // yalnızca embed olmayan akışta kullanılır; hiçbir yere gömülemez
	s, err := m.byToken(req.Context(), req.PathValue("token"))
	if err != nil {
		return httpx.NotFound("Ödeme sayfası bulunamadı")
	}
	title, msg := "Ödeme alınıyor", "Ödemenizin sonucu doğrulanıyor. Lütfen bu sayfayı kapatabilirsiniz."
	if s.Status == "completed" {
		title, msg = "Ödeme başarılı", "İşleminiz başarıyla tamamlandı. Teşekkür ederiz."
	}
	return errPage(w, nonce, title, msg)
}

func (m *Module) installmentsHandler(w http.ResponseWriter, req *http.Request) error {
	s, err := m.byToken(req.Context(), req.PathValue("token"))
	if err != nil {
		return err
	}
	bin := req.URL.Query().Get("bin")
	if len(vpos.DigitsOnly(bin)) < 6 {
		return httpx.BadRequest("invalid_bin", "En az 6 hane gerekli")
	}
	opts, info, err := m.installments(req.Context(), s, bin)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"options": opts, "card": map[string]any{"brand": info.Brand, "type": info.Type, "issuer": info.IssuerName}})
	return nil
}

func (m *Module) payHandler(w http.ResponseWriter, req *http.Request) error {
	s, err := m.byToken(req.Context(), req.PathValue("token"))
	if err != nil {
		return err
	}
	var in payRequest
	if err := httpx.Decode(req, &in); err != nil {
		return err
	}
	out, err := m.doPay(req.Context(), s, httpx.ClientIPFrom(req.Context()), in)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, out)
	return nil
}

// FormatMoney kuruşu Türk biçiminde yazar: 125000 TRY -> "1.250,00 ₺".
func FormatMoney(minor int64, currency string) string {
	sym := map[string]string{"TRY": "₺", "USD": "$", "EUR": "€", "GBP": "£"}[currency]
	whole, frac := minor/100, minor%100
	s := fmt.Sprintf("%d", whole)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return fmt.Sprintf("%s,%02d %s", b.String(), frac, sym)
}

func walletAccount(in payRequest) string {
	if in.Wallet == nil {
		return ""
	}
	return in.AccountID
}

func (m *Module) walletQuery(s *Session) vpos.WalletQuery {
	host := ""
	if u, err := url.Parse(m.baseURL); err == nil {
		host = u.Hostname()
	}
	return vpos.WalletQuery{Domain: host, Amount: s.Amount, Currency: vpos.Currency(s.Currency), Country: "TR", Lang: "tr-TR"}
}

// walletsPossible ödeme sayfasında cüzdan çerçevesinin açılıp açılmayacağına karar verir (ağ çağrısı yapmaz:
// yalnızca cüzdan destekli bir hesabın varlığına bakar; asıl ayarlar çerçeve yüklenirken alınır).
func (m *Module) walletsPossible(ctx context.Context, s *Session) bool {
	return m.pay.HasWalletAccount(ctx, s.MerchantID, s.Mode)
}

func (m *Module) walletAccountAllowed(ctx context.Context, s *Session, accountID string) bool {
	if accountID == "" || s.Embed {
		return false
	}
	for _, o := range m.pay.WalletOptions(ctx, s.MerchantID, s.Mode, m.walletQuery(s)) {
		if o.AccountID == accountID {
			return true
		}
	}
	return false
}

// walletCSP cüzdan çerçevesinin güvenlik kuralıdır. Stripe.js, Adyen Web ve Google Pay betikleri ile kendi
// çerçevelerine izin verir; ana ödeme formundan ayrı tutulduğu için kart formunun sıkı kuralı gevşetilmez.
// Çerçeve yalnızca aynı kökenden (ödeme sayfası) gömülebilir.
func walletCSP(nonce string) string {
	return "default-src 'none'; " +
		"script-src 'nonce-" + nonce + "' https://js.stripe.com https://*.adyen.com https://pay.google.com; " +
		"style-src 'self' 'unsafe-inline' https://*.adyen.com; " +
		"frame-src https://js.stripe.com https://hooks.stripe.com https://*.adyen.com https://pay.google.com; " +
		"connect-src 'self' https://api.stripe.com https://*.adyen.com https://pay.google.com https://google.com; " +
		"img-src 'self' data: https://*.stripe.com https://*.adyen.com https://www.gstatic.com https://pay.google.com; " +
		"font-src https://*.adyen.com; base-uri 'none'; frame-ancestors 'self'"
}

// walletPage ödeme sayfasının içine gömülen Google Pay / Apple Pay çerçevesidir. Sunulabilecek cüzdan yoksa
// boş bir sayfa döner ve ana sayfaya "none" bildirilir.
func (m *Module) walletPage(w http.ResponseWriter, req *http.Request) error {
	nonce := nonceFrom(req.Context())
	w.Header().Set("Content-Security-Policy", walletCSP(nonce))
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Permissions-Policy", "payment=(self)")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	s, err := m.byToken(req.Context(), req.PathValue("token"))
	var opts []payments.WalletOption
	if err == nil && s.Status == "open" && !s.Embed {
		opts = m.pay.WalletOptions(req.Context(), s.MerchantID, s.Mode, m.walletQuery(s))
	}
	cfg := map[string]any{"options": opts}
	token, label := "", ""
	if err == nil {
		token, label = s.Token, m.names.DisplayName(req.Context(), s.MerchantID)
		cfg["amount"], cfg["currency"] = s.Amount, s.Currency
	}
	cfg["token"], cfg["label"] = token, label
	b, _ := json.Marshal(cfg)
	return walletTmpl.Execute(w, map[string]any{"Nonce": nonce, "Config": template.JS(b)})
}

// LoadApplePayDomainFile Apple Pay alan adı doğrulama dosyasını yükler (bkz. PGW_APPLE_PAY_DOMAIN_FILE).
func (m *Module) LoadApplePayDomainFile(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(b) == 0 || len(b) > 64<<10 {
		return fmt.Errorf("dosya boş ya da çok büyük")
	}
	m.applePayFile = b
	return nil
}

func (m *Module) applePayDomainFile(w http.ResponseWriter, _ *http.Request) error {
	if len(m.applePayFile) == 0 {
		return httpx.NotFound("bulunamadı")
	}
	w.Header().Set("Content-Type", "text/plain")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, err := w.Write(m.applePayFile)
	return err
}
