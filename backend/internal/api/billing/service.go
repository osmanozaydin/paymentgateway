package billing

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

// PartyLookup üye işyerinin sözleşme bilgilerini verir (merchants modülü üzerinden, composition root'ta bağlanır).
type PartyLookup func(ctx context.Context, merchantID string) (*Party, error)

// Service paket, abonelik ve günlük sınır kurallarını uygular.
type Service struct {
	db      *dbx.DB
	repo    *Repo
	party   PartyLookup
	company Company
	loc     *time.Location
	now     func() time.Time

	mu       sync.RWMutex
	plans    []Plan
	plansExp time.Time
	subPlan  map[string]planEntry // merchant → paket kodu (kısa süreli önbellek; sıcak yol)

	gw       *Gateway // otomatik tahsilat (nil = kapalı)
	notifier Notifier // panel bildirimleri (nil = kapalı)
}

type planEntry struct {
	code    string
	expires time.Time
}

func NewService(db *dbx.DB, party PartyLookup, company Company) *Service {
	loc, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		loc = time.FixedZone("TRT", 3*3600)
	}
	if company.Title == "" {
		company.Title = "PaymentGateway"
	}
	if company.Jurisdiction == "" {
		company.Jurisdiction = "İstanbul (Merkez)"
	}
	return &Service{db: db, repo: NewRepo(db), party: party, company: company, loc: loc, now: time.Now, subPlan: map[string]planEntry{}}
}

// CompanyInfo hizmet sağlayıcının sözleşme/yasal sayfalarda kullanılan iletişim ve tescil bilgileridir (PGW_COMPANY_* ortam değişkenlerinden).
func (s *Service) CompanyInfo() Company { return s.company }

func (s *Service) invalidate() {
	s.mu.Lock()
	s.plans, s.plansExp = nil, time.Time{}
	s.subPlan = map[string]planEntry{}
	s.mu.Unlock()
}

// ---- Paketler ----

// Plans tüm paketler (30 sn önbellekli).
func (s *Service) Plans(ctx context.Context) ([]Plan, error) {
	s.mu.RLock()
	if s.plans != nil && s.now().Before(s.plansExp) {
		out := s.plans
		s.mu.RUnlock()
		return out, nil
	}
	s.mu.RUnlock()
	list, err := s.repo.Plans(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.plans, s.plansExp = list, s.now().Add(30*time.Second)
	s.mu.Unlock()
	return list, nil
}

// PublicPlans sitede ve panelde seçilebilen (aktif) paketler.
func (s *Service) PublicPlans(ctx context.Context) ([]Plan, error) {
	all, err := s.Plans(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Plan, 0, len(all))
	for _, p := range all {
		if p.Active {
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *Service) plan(ctx context.Context, code string) (*Plan, error) {
	all, err := s.Plans(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Code == code {
			return &all[i], nil
		}
	}
	return nil, httpx.NotFound("Paket bulunamadı")
}

// DefaultPlan aboneliği olmayan üye işyerlerine uygulanan paket.
func (s *Service) DefaultPlan(ctx context.Context) (*Plan, error) {
	all, err := s.Plans(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].IsDefault {
			return &all[i], nil
		}
	}
	if len(all) == 0 {
		return nil, httpx.NewError(http.StatusServiceUnavailable, "no_plan", "Tanımlı abonelik paketi yok")
	}
	return &all[0], nil
}

// PlanInput paket oluşturma/güncelleme girdisi. DailyLimit null → sınırsız.
type PlanInput struct {
	Code         string   `json:"code"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	PriceMonthly int64    `json:"priceMonthly"`
	DailyLimit   *int64   `json:"dailyLimit"`
	Features     []string `json:"features"`
	Highlighted  bool     `json:"highlighted"`
	Active       bool     `json:"active"`
	IsDefault    bool     `json:"isDefault"`
	SortOrder    int      `json:"sortOrder"`
}

var codeRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,31}$`)

func (in *PlanInput) validate(creating bool) error {
	v := httpx.NewValidation()
	in.Code = strings.ToLower(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if creating {
		v.Check(codeRe.MatchString(in.Code), "code", "2-32 karakter; küçük harf, rakam, - veya _")
	}
	v.Required("name", in.Name)
	v.Check(len([]rune(in.Name)) <= 60, "name", "en fazla 60 karakter")
	v.Check(len([]rune(in.Description)) <= 300, "description", "en fazla 300 karakter")
	v.Check(in.PriceMonthly >= 0 && in.PriceMonthly <= 100_000_000_00, "priceMonthly", "0 veya pozitif kuruş tutarı olmalı")
	if in.DailyLimit != nil {
		v.Check(*in.DailyLimit >= 1 && *in.DailyLimit <= 100_000_000, "dailyLimit", "1 ile 100.000.000 arasında olmalı (sınırsız için boş bırakın)")
	}
	feats := make([]string, 0, len(in.Features))
	for _, f := range in.Features {
		if f = strings.TrimSpace(f); f != "" {
			feats = append(feats, f)
			v.Check(len([]rune(f)) <= 120, "features", "her özellik en fazla 120 karakter")
		}
	}
	v.Check(len(feats) <= 12, "features", "en fazla 12 özellik")
	in.Features = feats
	v.Check(!in.IsDefault || in.Active, "isDefault", "varsayılan paket aktif olmalı")
	v.Check(in.SortOrder >= 0 && in.SortOrder <= 10000, "sortOrder", "0-10000 arasında olmalı")
	return v.Err()
}

func (in *PlanInput) plan() Plan {
	return Plan{Code: in.Code, Name: in.Name, Description: in.Description, PriceMonthly: in.PriceMonthly, DailyLimit: in.DailyLimit, Features: in.Features,
		Highlighted: in.Highlighted, Active: in.Active, IsDefault: in.IsDefault, SortOrder: in.SortOrder}
}

func (s *Service) CreatePlan(ctx context.Context, in PlanInput) (*Plan, error) {
	if err := in.validate(true); err != nil {
		return nil, err
	}
	var out *Plan
	err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		if in.IsDefault {
			if err := s.repo.ClearDefault(ctx, tx, in.Code); err != nil {
				return err
			}
		}
		p, err := s.repo.InsertPlan(ctx, tx, in.plan())
		out = p
		return err
	})
	if _, dup := dbx.IsUniqueViolation(err); dup {
		return nil, httpx.Conflict("plan_exists", "Bu kodla bir paket zaten var")
	}
	if err != nil {
		return nil, err
	}
	s.invalidate()
	return out, nil
}

func (s *Service) UpdatePlan(ctx context.Context, code string, in PlanInput) (*Plan, error) {
	in.Code = code
	if err := in.validate(false); err != nil {
		return nil, err
	}
	s.invalidate()
	cur, err := s.plan(ctx, code)
	if err != nil {
		return nil, err
	}
	if cur.IsDefault && !in.IsDefault {
		return nil, httpx.Unprocessable(map[string]string{"isDefault": "varsayılanı kaldırmak için başka bir paketi varsayılan yapın"})
	}
	var out *Plan
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		if in.IsDefault {
			if err := s.repo.ClearDefault(ctx, tx, code); err != nil {
				return err
			}
		}
		p, err := s.repo.UpdatePlan(ctx, tx, in.plan())
		out = p
		return err
	})
	if err != nil {
		return nil, err
	}
	s.invalidate()
	return out, nil
}

func (s *Service) DeletePlan(ctx context.Context, code string) error {
	s.invalidate()
	p, err := s.plan(ctx, code)
	if err != nil {
		return err
	}
	if p.IsDefault {
		return httpx.Conflict("plan_default", "Varsayılan paket silinemez; önce başka bir paketi varsayılan yapın")
	}
	counts, err := s.repo.SubscriberCounts(ctx)
	if err != nil {
		return err
	}
	if counts[code] > 0 {
		return httpx.Conflict("plan_in_use", fmt.Sprintf("Bu pakette %d abone var; silmek yerine pasif yapın", counts[code]))
	}
	if _, err := s.repo.DeletePlan(ctx, code); err != nil {
		return err
	}
	s.invalidate()
	return nil
}

// AdminPlan yönetici listesi için abone sayısıyla paket.
type AdminPlan struct {
	Plan
	Subscribers int64 `json:"subscribers"`
}

// AdminPlans paketler + abone sayıları (aboneliği olmayan üye işyerleri varsayılan pakette sayılır).
func (s *Service) AdminPlans(ctx context.Context) ([]AdminPlan, error) {
	s.invalidate()
	all, err := s.Plans(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.repo.SubscriberCounts(ctx)
	if err != nil {
		return nil, err
	}
	total, err := s.repo.MerchantCount(ctx)
	if err != nil {
		return nil, err
	}
	var explicit int64
	for _, n := range counts {
		explicit += n
	}
	out := make([]AdminPlan, len(all))
	for i, p := range all {
		out[i] = AdminPlan{Plan: p, Subscribers: counts[p.Code]}
		if p.IsDefault {
			out[i].Subscribers += total - explicit
		}
	}
	return out, nil
}

// ---- Abonelik ----

// Current üye işyerinin aboneliği (yoksa nil) ve geçerli paketi.
func (s *Service) Current(ctx context.Context, merchantID string) (*Subscription, *Plan, error) {
	sub, err := s.repo.Subscription(ctx, merchantID)
	if err != nil && !dbx.IsNoRows(err) {
		return nil, nil, err
	}
	if sub == nil {
		p, err := s.DefaultPlan(ctx)
		return nil, p, err
	}
	p, err := s.plan(ctx, sub.PlanCode)
	return sub, p, err
}

// planFor sıcak yol: üye işyerinin paketini 30 sn önbellekle çözer.
func (s *Service) planFor(ctx context.Context, merchantID string) (*Plan, error) {
	s.mu.RLock()
	e, ok := s.subPlan[merchantID]
	s.mu.RUnlock()
	if ok && s.now().Before(e.expires) {
		if p, err := s.plan(ctx, e.code); err == nil {
			return p, nil
		}
	}
	_, p, err := s.Current(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.subPlan[merchantID] = planEntry{code: p.Code, expires: s.now().Add(30 * time.Second)}
	s.mu.Unlock()
	return p, nil
}

func (s *Service) dayStart() (time.Time, time.Time) {
	n := s.now().In(s.loc)
	start := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, s.loc)
	return start, start.AddDate(0, 0, 1)
}

// Usage bugünkü canlı işlem kullanımı.
func (s *Service) Usage(ctx context.Context, merchantID string, plan *Plan) (Usage, error) {
	start, end := s.dayStart()
	n, err := s.repo.LiveCountSince(ctx, merchantID, start)
	if err != nil {
		return Usage{}, err
	}
	return Usage{Date: start.Format("2006-01-02"), Used: n, Limit: plan.DailyLimit, ResetsAt: end}, nil
}

// CheckDailyQuota payments.QuotaChecker: canlı ödeme başlatmadan önce günlük paket sınırını denetler.
func (s *Service) CheckDailyQuota(ctx context.Context, merchantID string) error {
	if s.gw != nil && merchantID == s.gw.MerchantID {
		return nil // platformun kendi tahsilat hesabı abonelik ücretlerini sınırsız tahsil eder
	}
	p, err := s.planFor(ctx, merchantID)
	if err != nil {
		return err
	}
	if p.Unlimited() {
		return nil
	}
	u, err := s.Usage(ctx, merchantID, p)
	if err != nil {
		return err
	}
	if u.Used < *p.DailyLimit {
		if s.notifier != nil && float64(u.Used) >= float64(*p.DailyLimit)*0.8 {
			day := s.now().In(s.loc).Format("2006-01-02")
			subject := "Günlük işlem sınırınızın %80'ine ulaştınız"
			body := fmt.Sprintf("Merhaba,\n\n%s paketinde bugün %d / %d canlı işlem yapıldı. Sınıra ulaşıldığında o gün için yeni canlı ödemeler reddedilir.\nDaha yüksek bir pakete panelden geçebilirsiniz.\n\nPaymentGateway",
				p.Name, u.Used, *p.DailyLimit)
			go s.notifier.Notify(context.Background(), merchantID, "quota_warning", day, subject, body)
		}
		return nil
	}
	e := httpx.NewError(http.StatusTooManyRequests, "daily_limit_exceeded",
		fmt.Sprintf("Günlük canlı işlem sınırına ulaşıldı (%s paketi: günde %d işlem). Sınır Türkiye saatiyle gece 00:00'da sıfırlanır; paketinizi panelden yükseltebilirsiniz.", p.Name, *p.DailyLimit))
	e.Details = map[string]any{"plan": p.Code, "limit": *p.DailyLimit, "used": u.Used, "resetsAt": u.ResetsAt}
	return e
}

// SubscribeInput üye işyerinin paket seçimi.
type SubscribeInput struct {
	PlanCode         string `json:"planCode"`
	AcceptAgreement  bool   `json:"acceptAgreement"`
	AgreementVersion string `json:"agreementVersion"`
}

// Subscribe üye işyerinin kendi paket değişikliği: sözleşme onayı zorunludur, onaylanan metin delil olarak saklanır.
func (s *Service) Subscribe(ctx context.Context, merchantID string, in SubscribeInput, act Actor) (*SubscribeResult, error) {
	s.invalidate()
	p, err := s.plan(ctx, in.PlanCode)
	if err != nil {
		return nil, err
	}
	if !p.Active {
		return nil, httpx.Unprocessable(map[string]string{"planCode": "bu paket yeni aboneliğe kapalı"})
	}
	cur, curPlan, err := s.Current(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	if curPlan.Code == p.Code && (cur != nil || p.PriceMonthly == 0) {
		return nil, httpx.Conflict("same_plan", "Zaten bu pakettesiniz")
	}
	if !in.AcceptAgreement {
		return nil, httpx.Unprocessable(map[string]string{"acceptAgreement": "abonelik sözleşmesini onaylamanız gerekir"})
	}
	if in.AgreementVersion != AgreementVersion {
		return nil, httpx.Conflict("agreement_changed", "Sözleşme metni güncellendi; lütfen güncel metni okuyup yeniden onaylayın")
	}
	party, err := s.party(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	if p.PriceMonthly > 0 && (strings.TrimSpace(party.LegalName) == "" || strings.TrimSpace(party.TaxOffice) == "" || strings.TrimSpace(party.TaxNumber) == "") {
		return nil, httpx.Unprocessable(map[string]string{"merchant": "ücretli paket için Firma Ayarları'nda ticari unvan, vergi dairesi ve vergi numarası girilmelidir"})
	}
	text := s.agreementText(party, p)
	hash := cryptox.SHA256Hex(text)
	now := s.now()
	if s.gw != nil && p.PriceMonthly > 0 {
		res, err := s.subscribePaid(ctx, merchantID, cur, p, pendingChange{PlanCode: p.Code, PlanName: p.Name, PriceMonthly: p.PriceMonthly, DailyLimit: p.DailyLimit,
			AgreementVersion: AgreementVersion, AgreementHash: hash, AgreementText: text, AcceptedAt: now, Actor: act.By, ActorIP: act.IP, UserAgent: truncate(act.UserAgent, 300)})
		if err != nil || res != nil {
			return res, err
		}
		// nil: ödeme gerektirmeyen değişiklik (düşürme / küçük fark) — dönem ve kart korunarak hemen uygulanır.
	}
	var out *Subscription
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		sub, err := s.repo.UpsertSubscription(ctx, tx, Subscription{MerchantID: merchantID, PlanCode: p.Code, PriceMonthly: p.PriceMonthly, Source: "merchant",
			AgreementVersion: AgreementVersion, AgreementHash: hash, AcceptedAt: &now, AcceptedBy: act.By, AcceptedIP: act.IP})
		if err != nil {
			return err
		}
		out = sub
		if p.PriceMonthly == 0 || s.gw == nil {
			// Ücretsiz pakette (veya otomatik tahsilat kapalıyken) yenilenecek dönem yoktur.
			if err := s.clearCollection(ctx, tx, merchantID); err != nil {
				return err
			}
		}
		return s.repo.AddChange(ctx, tx, Change{MerchantID: merchantID, PlanCode: p.Code, PlanName: p.Name, PriceMonthly: p.PriceMonthly, DailyLimit: p.DailyLimit,
			Source: "merchant", AgreementVersion: AgreementVersion, AgreementHash: hash, AgreementText: text, Actor: act.By, ActorIP: act.IP, UserAgent: truncate(act.UserAgent, 300)})
	})
	if err != nil {
		return nil, err
	}
	s.invalidate()
	out, _ = s.repo.Subscription(ctx, merchantID)
	return &SubscribeResult{Status: "active", Subscription: out}, nil
}

// clearCollection otomatik yenilemeyi kapatır ve bekleyen tahsilatları geçersiz kılar (kart kaydı korunur).
func (s *Service) clearCollection(ctx context.Context, q dbx.Querier, merchantID string) error {
	if _, err := q.Exec(ctx, `update subscriptions set status='active', current_period_start=null, current_period_end=null, past_due_since=null, retry_count=0,
		next_retry_at=null where merchant_id=$1`, merchantID); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `update billing_invoices set status='void', updated_at=now() where merchant_id=$1 and status in ('open','failed')`, merchantID)
	return err
}

// AssignInput yöneticinin paket ataması (özel/pasif paketler dahil).
type AssignInput struct {
	PlanCode string `json:"planCode"`
	Note     string `json:"note"`
}

// Assign yönetici tarafından paket atama. Sözleşme onayı bu işlemde alınmaz; not ile birlikte kayda geçer.
func (s *Service) Assign(ctx context.Context, merchantID string, in AssignInput, act Actor) (*Subscription, error) {
	s.invalidate()
	p, err := s.plan(ctx, in.PlanCode)
	if err != nil {
		return nil, err
	}
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 500 {
		return nil, httpx.Unprocessable(map[string]string{"note": "en fazla 500 karakter"})
	}
	if _, err := s.party(ctx, merchantID); err != nil {
		return nil, err
	}
	var out *Subscription
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		sub, err := s.repo.UpsertSubscription(ctx, tx, Subscription{MerchantID: merchantID, PlanCode: p.Code, PriceMonthly: p.PriceMonthly, Source: "admin", AcceptedBy: act.By, AcceptedIP: act.IP})
		if err != nil {
			return err
		}
		out = sub
		// Yönetici ataması elle faturalanır: otomatik yenileme kapanır.
		if err := s.clearCollection(ctx, tx, merchantID); err != nil {
			return err
		}
		return s.repo.AddChange(ctx, tx, Change{MerchantID: merchantID, PlanCode: p.Code, PlanName: p.Name, PriceMonthly: p.PriceMonthly, DailyLimit: p.DailyLimit,
			Source: "admin", Actor: act.By, ActorIP: act.IP, UserAgent: truncate(act.UserAgent, 300), Note: in.Note})
	})
	if err != nil {
		return nil, err
	}
	s.invalidate()
	return out, nil
}

func (s *Service) Changes(ctx context.Context, merchantID string) ([]Change, error) {
	return s.repo.Changes(ctx, merchantID, 50)
}

func (s *Service) Change(ctx context.Context, merchantID string, id int64) (*Change, error) {
	c, err := s.repo.Change(ctx, merchantID, id)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Kayıt bulunamadı")
	}
	return c, err
}

// Agreement üye işyerine ve pakete göre doldurulmuş sözleşme metni.
func (s *Service) Agreement(ctx context.Context, merchantID, planCode string) (map[string]any, error) {
	p, err := s.plan(ctx, planCode)
	if err != nil {
		return nil, err
	}
	party, err := s.party(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	text := s.agreementText(party, p)
	return map[string]any{"version": AgreementVersion, "title": AgreementTitle, "text": text, "hash": cryptox.SHA256Hex(text)}, nil
}

// PublicAgreement sitede yayımlanan genel sözleşme metni (abone ve paket bilgisi boş).
func (s *Service) PublicAgreement(ctx context.Context) (map[string]any, error) {
	plans, err := s.PublicPlans(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"version": AgreementVersion, "title": AgreementTitle, "text": s.agreementTemplate(nil, nil, plans)}, nil
}

func (s *Service) agreementText(party *Party, p *Plan) string {
	return s.agreementTemplate(party, p, nil)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
