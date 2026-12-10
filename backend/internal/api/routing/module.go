package routing

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/api/bins"
	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type ruleRow struct {
	ID         string          `db:"id"`
	Name       string          `db:"name"`
	Priority   int             `db:"priority"`
	Active     bool            `db:"active"`
	Conditions json.RawMessage `db:"conditions"`
	Steps      json.RawMessage `db:"steps"`
	Failover   json.RawMessage `db:"failover"`
}

func (r ruleRow) rule() (Rule, error) {
	out := Rule{ID: r.ID, Name: r.Name, Priority: r.Priority, Active: r.Active}
	if err := json.Unmarshal(r.Conditions, &out.Conditions); err != nil {
		return out, err
	}
	if err := json.Unmarshal(r.Steps, &out.Steps); err != nil {
		return out, err
	}
	return out, json.Unmarshal(r.Failover, &out.Failover)
}

// Service kural CRUD'u + motor girdisi (önbellekli kurallar) + simülasyon.
type Service struct {
	db       dbx.Querier
	accounts *accounts.Service
	bins     *bins.Index

	mu         sync.RWMutex
	cache      map[string]cachedRules
	stats      StatsProvider
	statsCache statsCache
}

type cachedRules struct {
	rules   []Rule
	expires time.Time
}

func NewService(db dbx.Querier, acc *accounts.Service, idx *bins.Index) *Service {
	return &Service{db: db, accounts: acc, bins: idx, cache: map[string]cachedRules{}}
}

// Rules bir üye işyerinin kurallarını (15 sn önbellekli) getirir; ödeme hattı bunu kullanır.
func (s *Service) Rules(ctx context.Context, merchantID string) ([]Rule, error) {
	s.mu.RLock()
	c, ok := s.cache[merchantID]
	s.mu.RUnlock()
	if ok && time.Now().Before(c.expires) {
		return c.rules, nil
	}
	rules, err := s.load(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.cache[merchantID] = cachedRules{rules: rules, expires: time.Now().Add(15 * time.Second)}
	s.mu.Unlock()
	return rules, nil
}

func (s *Service) invalidate(merchantID string) {
	s.mu.Lock()
	delete(s.cache, merchantID)
	s.mu.Unlock()
}

func (s *Service) load(ctx context.Context, merchantID string) ([]Rule, error) {
	rows, err := dbx.Many[ruleRow](ctx, s.db, `select id, name, priority, active, conditions, steps, failover from routing_rules where merchant_id = $1 order by priority, created_at`, merchantID)
	if err != nil {
		return nil, err
	}
	out := make([]Rule, 0, len(rows))
	for _, r := range rows {
		rule, err := r.rule()
		if err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	return out, nil
}

// RuleInput oluşturma/güncelleme girdisi.
type RuleInput struct {
	Name       string     `json:"name"`
	Priority   *int       `json:"priority"`
	Active     *bool      `json:"active"`
	Conditions Conditions `json:"conditions"`
	Steps      []Step     `json:"steps"`
	Failover   *Failover  `json:"failover"`
}

func (s *Service) validate(ctx context.Context, merchantID string, in *RuleInput) error {
	v := httpx.NewValidation()
	in.Name = strings.TrimSpace(in.Name)
	v.Required("name", in.Name)
	v.Check(len(in.Steps) > 0, "steps", "en az bir adım gerekli")
	accs, err := s.accounts.List(ctx, merchantID)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, a := range accs {
		known[a.ID] = true
	}
	for i, st := range in.Steps {
		f := "steps[" + strconv.Itoa(i) + "]"
		if !slices.Contains(StepTypes, st.Type) {
			v.Add(f+".type", "geçersiz adım türü")
			continue
		}
		if st.Type == "account" && !known[st.AccountID] {
			v.Add(f+".accountId", "hesap bulunamadı")
		}
		for _, id := range st.AccountIDs {
			if !known[id] {
				v.Add(f+".accountIds", "hesap bulunamadı: "+id)
			}
		}
	}
	checkEnum := func(field string, vals, allowed []string) {
		for _, x := range vals {
			if !slices.Contains(allowed, x) {
				v.Add("conditions."+field, "geçersiz değer: "+x)
			}
		}
	}
	checkEnum("cardTypes", in.Conditions.CardTypes, []string{"credit", "debit", "prepaid"})
	checkEnum("origins", in.Conditions.Origins, []string{"domestic", "foreign"})
	checkEnum("currencies", in.Conditions.Currencies, []string{"TRY", "USD", "EUR", "GBP"})
	if in.Failover != nil {
		v.Check(in.Failover.MaxAttempts >= 0 && in.Failover.MaxAttempts <= 10, "failover.maxAttempts", "0-10 arasında olmalı")
	}
	return v.Err()
}

func (s *Service) List(ctx context.Context, merchantID string) ([]Rule, error) {
	return s.load(ctx, merchantID)
}

func (s *Service) Create(ctx context.Context, merchantID string, in RuleInput) (*Rule, error) {
	if err := s.validate(ctx, merchantID, &in); err != nil {
		return nil, err
	}
	pr, act, fo := 100, true, Failover{Enabled: true, MaxAttempts: 3}
	if in.Priority != nil {
		pr = *in.Priority
	}
	if in.Active != nil {
		act = *in.Active
	}
	if in.Failover != nil {
		fo = *in.Failover
	}
	id := idgen.New("rul")
	cj, _ := json.Marshal(in.Conditions)
	sj, _ := json.Marshal(in.Steps)
	fj, _ := json.Marshal(fo)
	_, err := s.db.Exec(ctx, `insert into routing_rules (id, merchant_id, name, priority, active, conditions, steps, failover) values ($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8::jsonb)`,
		id, merchantID, in.Name, pr, act, string(cj), string(sj), string(fj))
	if err != nil {
		if _, dup := dbx.IsUniqueViolation(err); dup {
			return nil, httpx.Conflict("duplicate_name", "Bu isimde bir kural zaten var")
		}
		return nil, err
	}
	s.invalidate(merchantID)
	return &Rule{ID: id, Name: in.Name, Priority: pr, Active: act, Conditions: in.Conditions, Steps: in.Steps, Failover: fo}, nil
}

func (s *Service) Update(ctx context.Context, merchantID, id string, in RuleInput) (*Rule, error) {
	if err := s.validate(ctx, merchantID, &in); err != nil {
		return nil, err
	}
	row, err := dbx.One[ruleRow](ctx, s.db, `select id, name, priority, active, conditions, steps, failover from routing_rules where id=$1 and merchant_id=$2`, id, merchantID)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Kural bulunamadı")
	}
	if err != nil {
		return nil, err
	}
	cur, err := row.rule()
	if err != nil {
		return nil, err
	}
	cur.Name, cur.Conditions, cur.Steps = in.Name, in.Conditions, in.Steps
	if in.Priority != nil {
		cur.Priority = *in.Priority
	}
	if in.Active != nil {
		cur.Active = *in.Active
	}
	if in.Failover != nil {
		cur.Failover = *in.Failover
	}
	cj, _ := json.Marshal(cur.Conditions)
	sj, _ := json.Marshal(cur.Steps)
	fj, _ := json.Marshal(cur.Failover)
	_, err = s.db.Exec(ctx, `update routing_rules set name=$3, priority=$4, active=$5, conditions=$6::jsonb, steps=$7::jsonb, failover=$8::jsonb, updated_at=now() where id=$1 and merchant_id=$2`,
		id, merchantID, cur.Name, cur.Priority, cur.Active, string(cj), string(sj), string(fj))
	if err != nil {
		if _, dup := dbx.IsUniqueViolation(err); dup {
			return nil, httpx.Conflict("duplicate_name", "Bu isimde bir kural zaten var")
		}
		return nil, err
	}
	s.invalidate(merchantID)
	return &cur, nil
}

func (s *Service) Delete(ctx context.Context, merchantID, id string) error {
	tag, err := s.db.Exec(ctx, `delete from routing_rules where id=$1 and merchant_id=$2`, id, merchantID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.NotFound("Kural bulunamadı")
	}
	s.invalidate(merchantID)
	return nil
}

// Route ödeme hattının kullandığı giriş: kurallar + çalışma-zamanı hesapları ile karar üretir.
func (s *Service) Route(ctx context.Context, merchantID, env string, q Query) (Decision, error) {
	rules, err := s.Rules(ctx, merchantID)
	if err != nil {
		return Decision{}, err
	}
	rts, err := s.accounts.Runtime(ctx, merchantID, env)
	if err != nil {
		return Decision{}, err
	}
	if q.SuccessStats == nil && usesSuccessRate(rules) {
		q.SuccessStats = s.statsCache.get(ctx, s.stats, merchantID)
	}
	return Select(rules, rts, q), nil
}

// SetStats başarı oranı kaynağını bağlar (uygulama başlangıcında).
func (s *Service) SetStats(p StatsProvider) { s.stats = p }

func usesSuccessRate(rules []Rule) bool {
	for _, r := range rules {
		for _, st := range r.Steps {
			if r.Active && st.Type == "success_rate" {
				return true
			}
		}
	}
	return false
}

// SimulateInput panelden "bu kart/tutar nereye gider?" sorgusudur.
type SimulateInput struct {
	BIN         string `json:"bin"`
	Amount      int64  `json:"amount"`
	Currency    string `json:"currency"`
	Installment int    `json:"installment"`
	Secure      *bool  `json:"secure"`
	Environment string `json:"environment"`
	// Kart bilgisini elle verme (BIN veritabanında yoksa)
	CardType string `json:"cardType"`
	Origin   string `json:"origin"`
}

type SimCandidate struct {
	AccountID    string  `json:"accountId"`
	AccountName  string  `json:"accountName"`
	ProviderCode string  `json:"providerCode"`
	ProviderName string  `json:"providerName"`
	Reason       string  `json:"reason"`
	Rate         float64 `json:"rate"`
	FixedFee     int64   `json:"fixedFee"`
	Commission   int64   `json:"commission"`
	HasRate      bool    `json:"hasRate"`
	SuccessRate  float64 `json:"successRate,omitempty"`
}

type SimResult struct {
	Card        bins.Info      `json:"card"`
	RuleID      string         `json:"ruleId"`
	RuleName    string         `json:"ruleName"`
	MaxAttempts int            `json:"maxAttempts"`
	Candidates  []SimCandidate `json:"candidates"`
}

func (s *Service) Simulate(ctx context.Context, merchantID string, in SimulateInput) (*SimResult, error) {
	v := httpx.NewValidation()
	v.Check(in.Amount > 0, "amount", "kuruş cinsinden pozitif tutar gerekli")
	if in.Currency == "" {
		in.Currency = "TRY"
	}
	if in.Installment < 1 {
		in.Installment = 1
	}
	if in.Environment == "" {
		in.Environment = "live"
	}
	v.Check(in.Environment == "test" || in.Environment == "live", "environment", "test veya live olmalı")
	if err := v.Err(); err != nil {
		return nil, err
	}
	info := s.bins.Resolve(in.BIN)
	if in.CardType != "" {
		info.Type = in.CardType
	}
	if in.Origin != "" {
		info.Origin = in.Origin
	}
	if info.Type == "" {
		info.Type = "credit"
	}
	if info.Origin == "" {
		info.Origin = "domestic"
	}
	secure := true
	if in.Secure != nil {
		secure = *in.Secure
	}
	d, err := s.Route(ctx, merchantID, in.Environment, Query{Card: info.CardInfo, Currency: in.Currency, Amount: in.Amount, Installment: in.Installment, Secure: secure, Capability: vpos.CapSale3D})
	if err != nil {
		return nil, err
	}
	res := &SimResult{Card: info, RuleID: d.RuleID, RuleName: d.RuleName, MaxAttempts: d.MaxAttempts, Candidates: []SimCandidate{}}
	for _, c := range d.Candidates {
		res.Candidates = append(res.Candidates, SimCandidate{
			AccountID: c.Account.ID(), AccountName: c.Account.Account.Name, ProviderCode: c.Account.Def.Code, ProviderName: c.Account.Def.Name,
			Reason: c.Reason, Rate: c.Rate.Rate, FixedFee: c.Rate.FixedFee, Commission: c.Commission, HasRate: c.HasRate, SuccessRate: c.SuccessRate,
		})
	}
	return res, nil
}

// Module kernel.Module.
type Module struct {
	Svc   *Service
	audit *audit.Service
	auth  *authn.Authenticator
}

func NewModule(db dbx.Querier, acc *accounts.Service, idx *bins.Index, auditSvc *audit.Service) *Module {
	return &Module{Svc: NewService(db, acc, idx), audit: auditSvc}
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "routing" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	authn.Scoped(r, auth, "/routing", func(g *httpx.Router) {
		g.GET("/rules", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			list, err := m.Svc.List(req.Context(), mid)
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
			return nil
		}, authn.Require(authn.PermRoutingRead))

		g.POST("/rules", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in RuleInput
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			rule, err := m.Svc.Create(req.Context(), mid, in)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "routing_rule.create", "routing_rule", rule.ID, map[string]any{"name": rule.Name}))
			httpx.JSON(w, http.StatusCreated, rule)
			return nil
		}, authn.Require(authn.PermRoutingWrite))

		g.PUT("/rules/{id}", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in RuleInput
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			rule, err := m.Svc.Update(req.Context(), mid, req.PathValue("id"), in)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "routing_rule.update", "routing_rule", rule.ID, nil))
			httpx.JSON(w, http.StatusOK, rule)
			return nil
		}, authn.Require(authn.PermRoutingWrite))

		g.DELETE("/rules/{id}", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			id := req.PathValue("id")
			if err := m.Svc.Delete(req.Context(), mid, id); err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "routing_rule.delete", "routing_rule", id, nil))
			w.WriteHeader(http.StatusNoContent)
			return nil
		}, authn.Require(authn.PermRoutingWrite))

		g.POST("/simulate", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in SimulateInput
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			res, err := m.Svc.Simulate(req.Context(), mid, in)
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, res)
			return nil
		}, authn.Require(authn.PermRoutingRead))
	})
}
