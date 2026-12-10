// Package audit, hassas yönetim işlemlerinin (anahtar oluşturma, hesap değişikliği, onay ...) denetim kaydını tutar.
package audit

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Entry struct {
	ActorID    string
	ActorEmail string
	ActorRole  string
	MerchantID string
	Action     string // ör. "api_key.create"
	Entity     string
	EntityID   string
	Meta       map[string]any
	IP         string
}

type Record struct {
	ID         int64          `db:"id" json:"id"`
	ActorID    string         `db:"actor_id" json:"actorId"`
	ActorEmail string         `db:"actor_email" json:"actorEmail"`
	ActorRole  string         `db:"actor_role" json:"actorRole"`
	MerchantID string         `db:"merchant_id" json:"merchantId"`
	Action     string         `db:"action" json:"action"`
	Entity     string         `db:"entity" json:"entity"`
	EntityID   string         `db:"entity_id" json:"entityId"`
	Meta       map[string]any `db:"meta" json:"meta"`
	IP         string         `db:"ip" json:"ip"`
	CreatedAt  time.Time      `db:"created_at" json:"createdAt"`
}

// Service denetim kaydı yazar/okur.
type Service struct {
	db  dbx.Querier
	log *slog.Logger
}

func NewService(db dbx.Querier, log *slog.Logger) *Service { return &Service{db: db, log: log} }

// Record en iyi çaba ile kayıt yazar; hata iş akışını bozmaz, loglanır.
func (s *Service) Record(ctx context.Context, e Entry) {
	meta, _ := json.Marshal(e.Meta)
	if e.Meta == nil {
		meta = []byte("{}")
	}
	_, err := s.db.Exec(ctx, `insert into audit_logs (actor_id, actor_email, actor_role, merchant_id, action, entity, entity_id, meta, ip)
		values ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9)`, e.ActorID, e.ActorEmail, e.ActorRole, e.MerchantID, e.Action, e.Entity, e.EntityID, string(meta), e.IP)
	if err != nil {
		s.log.Error("denetim kaydı yazılamadı", "action", e.Action, "err", err)
	}
}

// ByPrincipal Principal + istekten Entry doldurur.
func ByPrincipal(r *http.Request, p *authn.Principal, merchantID, action, entity, entityID string, meta map[string]any) Entry {
	role := p.TenantRole
	if len(p.PlatformRoles) > 0 {
		role = "platform:" + p.PlatformRoles[0]
	}
	if p.Kind == authn.KindAPIKey {
		role = "api_key"
	}
	return Entry{ActorID: firstNonEmpty(p.UserID, p.KeyID), ActorEmail: p.Email, ActorRole: role, MerchantID: merchantID, Action: action,
		Entity: entity, EntityID: entityID, Meta: meta, IP: httpx.ClientIPFrom(r.Context())}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func (s *Service) List(ctx context.Context, merchantID, action string, limit, offset int) ([]Record, error) {
	var w dbx.Where
	if merchantID != "" {
		w.Add("merchant_id = ?", merchantID)
	}
	if action != "" {
		w.Add("action like ?", action+"%")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	lim, off := w.Next(limit), w.Next(offset)
	return dbx.Many[Record](ctx, s.db, `select id, actor_id, actor_email, actor_role, merchant_id, action, entity, entity_id, meta, ip, created_at
		from audit_logs where `+w.SQL()+` order by id desc limit `+lim+` offset `+off, w.Args...)
}

// Module kernel.Module uygulaması.
type Module struct {
	Svc *Service
}

func NewModule(db dbx.Querier, log *slog.Logger) *Module { return &Module{Svc: NewService(db, log)} }

func (m *Module) Name() string { return "audit" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

// Routes: yönetici denetim günlüğü.
func (m *Module) Routes(r *httpx.Router) {
	r.GET("/v1/admin/audit-logs", func(w http.ResponseWriter, req *http.Request) error {
		q := req.URL.Query()
		limit, offset := atoi(q.Get("limit")), atoi(q.Get("offset"))
		list, err := m.Svc.List(req.Context(), q.Get("merchantId"), q.Get("action"), limit, offset)
		if err != nil {
			return httpx.Internal(err)
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
		return nil
	}, authn.Require(authn.PermAdminAudit))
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
