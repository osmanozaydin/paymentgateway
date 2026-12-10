package risk

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Service struct {
	db    dbx.Querier
	cache ruleCache
	now   func() time.Time
}

func NewService(db dbx.Querier) *Service { return &Service{db: db, now: time.Now} }

type ruleRow struct {
	ID         string          `db:"id"`
	Name       string          `db:"name"`
	Priority   int             `db:"priority"`
	Active     bool            `db:"active"`
	Action     string          `db:"action"`
	Conditions json.RawMessage `db:"conditions"`
	Velocity   json.RawMessage `db:"velocity"`
	Hits       int64           `db:"hits"`
	LastHitAt  *time.Time      `db:"last_hit_at"`
}

const cols = `id, name, priority, active, action, conditions, velocity, hits, last_hit_at`

func (r ruleRow) rule() (Rule, error) {
	out := Rule{ID: r.ID, Name: r.Name, Priority: r.Priority, Active: r.Active, Action: r.Action, Hits: r.Hits, LastHitAt: r.LastHitAt}
	if err := json.Unmarshal(r.Conditions, &out.Conditions); err != nil {
		return out, err
	}
	if len(r.Velocity) > 0 && string(r.Velocity) != "null" {
		var v Velocity
		if err := json.Unmarshal(r.Velocity, &v); err != nil {
			return out, err
		}
		out.Velocity = &v
	}
	return out, nil
}

func (s *Service) List(ctx context.Context, merchantID string) ([]Rule, error) {
	rows, err := dbx.Many[ruleRow](ctx, s.db, `select `+cols+` from risk_rules where merchant_id=$1 order by priority, created_at`, merchantID)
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

func (s *Service) rules(ctx context.Context, merchantID string) ([]Rule, error) {
	s.cache.mu.Lock()
	if e, ok := s.cache.data[merchantID]; ok && time.Now().Before(e.expires) {
		s.cache.mu.Unlock()
		return e.rules, nil
	}
	s.cache.mu.Unlock()
	list, err := s.List(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	s.cache.mu.Lock()
	if s.cache.data == nil {
		s.cache.data = map[string]cached{}
	}
	s.cache.data[merchantID] = cached{rules: list, expires: time.Now().Add(15 * time.Second)}
	s.cache.mu.Unlock()
	return list, nil
}

func (s *Service) invalidate(merchantID string) {
	s.cache.mu.Lock()
	delete(s.cache.data, merchantID)
	s.cache.mu.Unlock()
}

// CountRecent hız sınırı sayacı: üye işyerinin aynı moddaki yakın dönem ödeme denemelerini sayar.
func (s *Service) CountRecent(ctx context.Context, merchantID, mode, key string, in Input, since time.Time) (int, error) {
	var q string
	var arg any
	switch key {
	case "card":
		q, arg = `card_bin || card_last4 = $4`, in.KeyBIN+in.Last4
	case "ip":
		q, arg = `customer->>'ip' = $4`, in.IP
	case "email":
		q, arg = `lower(customer->>'email') = lower($4)`, in.Email
	default:
		return 0, nil
	}
	var n int
	err := s.db.QueryRow(ctx, `select count(*) from payments where merchant_id=$1 and mode=$2 and created_at >= $3 and `+q, merchantID, mode, since, arg).Scan(&n)
	return n, err
}

// Check ödeme hattının kullandığı giriş. Kural okunamazsa ödeme engellenmez (hata loglanır, karar boş döner).
func (s *Service) Check(ctx context.Context, merchantID string, in Input) (Decision, error) {
	rules, err := s.rules(ctx, merchantID)
	if err != nil || len(rules) == 0 {
		return Decision{}, err
	}
	d := Evaluate(ctx, rules, s, merchantID, in, s.now())
	if d.RuleID != "" {
		_, _ = s.db.Exec(ctx, `update risk_rules set hits = hits + 1, last_hit_at = now() where id = $1`, d.RuleID)
	}
	return d, nil
}

type RuleInput struct {
	Name       string     `json:"name"`
	Priority   *int       `json:"priority"`
	Active     *bool      `json:"active"`
	Action     string     `json:"action"`
	Conditions Conditions `json:"conditions"`
	Velocity   *Velocity  `json:"velocity"`
}

func clean(list []string) []string {
	out := []string{}
	for _, x := range list {
		if x = strings.TrimSpace(x); x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func (in *RuleInput) validate() error {
	v := httpx.NewValidation()
	in.Name = strings.TrimSpace(in.Name)
	v.Required("name", in.Name)
	v.Check(in.Action == ActionBlock || in.Action == ActionRequire3DS, "action", "block veya require_3ds olmalı")
	c := &in.Conditions
	c.BINs, c.IPs, c.Emails = clean(c.BINs), clean(c.IPs), clean(c.Emails)
	for _, b := range c.BINs {
		ok := len(b) >= 6 && len(b) <= 8
		for _, r := range b {
			ok = ok && r >= '0' && r <= '9'
		}
		v.Check(ok, "conditions.bins", "BIN 6–8 haneli rakam olmalı: "+b)
	}
	for _, ip := range c.IPs {
		_, e1 := netip.ParseAddr(ip)
		_, e2 := netip.ParsePrefix(ip)
		v.Check(e1 == nil || e2 == nil, "conditions.ips", "geçersiz IP/CIDR: "+ip)
	}
	for _, e := range c.Emails {
		v.Check(strings.Contains(e, "@"), "conditions.emails", "e-posta veya @alanadi biçiminde olmalı: "+e)
	}
	enum := func(field string, vals, allowed []string) {
		for _, x := range vals {
			v.Check(slices.Contains(allowed, x), "conditions."+field, "geçersiz değer: "+x)
		}
	}
	enum("origins", c.Origins, []string{"domestic", "foreign"})
	enum("cardTypes", c.CardTypes, []string{"credit", "debit", "prepaid"})
	enum("currencies", c.Currencies, []string{"TRY", "USD", "EUR", "GBP"})
	if vel := in.Velocity; vel != nil {
		v.Check(vel.Key == "card" || vel.Key == "ip" || vel.Key == "email", "velocity.key", "card, ip veya email olmalı")
		v.Check(vel.Max >= 1 && vel.Max <= 10000, "velocity.max", "1–10000 arasında olmalı")
		v.Check(vel.WindowMinutes >= 1 && vel.WindowMinutes <= 7*24*60, "velocity.windowMinutes", "1 dakika – 7 gün arasında olmalı")
	}
	empty := len(c.BINs)+len(c.IPs)+len(c.Emails)+len(c.Origins)+len(c.Brands)+len(c.CardTypes)+len(c.Currencies) == 0 && c.MinAmount == nil && c.MaxAmount == nil
	v.Check(!(empty && in.Velocity == nil && in.Action == ActionBlock), "conditions", "koşulsuz bir engelleme kuralı tüm ödemeleri durdurur; en az bir koşul veya hız sınırı ekleyin")
	return v.Err()
}

func (s *Service) Create(ctx context.Context, merchantID string, in RuleInput) (*Rule, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	r := Rule{ID: idgen.New("rsk"), Name: in.Name, Priority: 100, Active: true, Action: in.Action, Conditions: in.Conditions, Velocity: in.Velocity}
	if in.Priority != nil {
		r.Priority = *in.Priority
	}
	if in.Active != nil {
		r.Active = *in.Active
	}
	if err := s.write(ctx, merchantID, r, true); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Service) Update(ctx context.Context, merchantID, id string, in RuleInput) (*Rule, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	row, err := dbx.One[ruleRow](ctx, s.db, `select `+cols+` from risk_rules where id=$1 and merchant_id=$2`, id, merchantID)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Kural bulunamadı")
	}
	if err != nil {
		return nil, err
	}
	r, err := row.rule()
	if err != nil {
		return nil, err
	}
	r.Name, r.Action, r.Conditions, r.Velocity = in.Name, in.Action, in.Conditions, in.Velocity
	if in.Priority != nil {
		r.Priority = *in.Priority
	}
	if in.Active != nil {
		r.Active = *in.Active
	}
	if err := s.write(ctx, merchantID, r, false); err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Service) write(ctx context.Context, merchantID string, r Rule, insert bool) error {
	cj, _ := json.Marshal(r.Conditions)
	var vj *string
	if r.Velocity != nil {
		b, _ := json.Marshal(r.Velocity)
		x := string(b)
		vj = &x
	}
	var err error
	if insert {
		_, err = s.db.Exec(ctx, `insert into risk_rules (id, merchant_id, name, priority, active, action, conditions, velocity) values ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb)`,
			r.ID, merchantID, r.Name, r.Priority, r.Active, r.Action, string(cj), vj)
	} else {
		_, err = s.db.Exec(ctx, `update risk_rules set name=$3, priority=$4, active=$5, action=$6, conditions=$7::jsonb, velocity=$8::jsonb, updated_at=now() where id=$1 and merchant_id=$2`,
			r.ID, merchantID, r.Name, r.Priority, r.Active, r.Action, string(cj), vj)
	}
	if err != nil {
		if _, dup := dbx.IsUniqueViolation(err); dup {
			return httpx.Conflict("duplicate_name", "Bu isimde bir kural zaten var")
		}
		return err
	}
	s.invalidate(merchantID)
	return nil
}

func (s *Service) Delete(ctx context.Context, merchantID, id string) error {
	tag, err := s.db.Exec(ctx, `delete from risk_rules where id=$1 and merchant_id=$2`, id, merchantID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.NotFound("Kural bulunamadı")
	}
	s.invalidate(merchantID)
	return nil
}

// Module kernel.Module.
type Module struct {
	Svc   *Service
	audit *audit.Service
	auth  *authn.Authenticator
}

func NewModule(db dbx.Querier, auditSvc *audit.Service) *Module {
	return &Module{Svc: NewService(db), audit: auditSvc}
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "risk" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

// Routes: risk kuralları yönlendirme yetkileriyle yönetilir (aynı "Yönlendirme ve risk" ekranı).
func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	authn.Scoped(r, auth, "/risk", func(g *httpx.Router) {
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
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "risk_rule.create", "risk_rule", rule.ID, map[string]any{"name": rule.Name, "action": rule.Action}))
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
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "risk_rule.update", "risk_rule", rule.ID, nil))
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
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "risk_rule.delete", "risk_rule", id, nil))
			w.WriteHeader(http.StatusNoContent)
			return nil
		}, authn.Require(authn.PermRoutingWrite))
	})
}
