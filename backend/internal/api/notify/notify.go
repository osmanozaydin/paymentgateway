// Package notify, panel kullanıcılarına giden işletimsel e-posta bildirimlerini yönetir: abonelik tahsilatı
// başarısız/düşürüldü, günlük işlem sınırının %80'ine ulaşıldı, tekrarlayan ödeme gecikmede.
//
// Kimler alır: authn.Authenticator her panel isteğinde (Contacts hook'u ile) kullanıcıyı notify_contacts'a
// işler; bu yüzden ayrı bir "ekip listesi" senkronizasyonuna gerek yoktur. Her kullanıcı kendi tercihlerini
// panelden açıp kapatabilir (notify_prefs; kayıt yoksa varsayılan açık). Aynı olay tekrar tekrar gönderilmesin
// diye dedupeKey verilen bildirimler notify_log'da tekilleştirilir.
package notify

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"

	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/mailx"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Type bildirim türüdür; her biri panelde ayrı ayrı açılıp kapatılabilir.
type Type struct{ Key, Label, Desc string }

var Types = []Type{
	{Key: "subscription_past_due", Label: "Abonelik tahsilatı başarısız", Desc: "Abonelik ücreti kayıtlı karttan çekilemediğinde."},
	{Key: "subscription_downgraded", Label: "Abonelik düşürüldü", Desc: "Ödenmeyen abonelik ücretsiz pakete geçirildiğinde."},
	{Key: "quota_warning", Label: "Günlük sınıra yaklaşıldı", Desc: "Günlük canlı işlem sayısı paket sınırının %80'ine ulaştığında."},
	{Key: "recurring_past_due", Label: "Tekrarlayan ödeme gecikmede", Desc: "Bir tekrarlayan ödeme planı deneme hakkını tükettiğinde."},
}

func validType(t string) bool {
	for _, x := range Types {
		if x.Key == t {
			return true
		}
	}
	return false
}

// eligibleRoles bu bildirimleri alacak kiracı rolleri (finans/işletme konuları; geliştirici ve görüntüleyici hariç).
var eligibleRoles = []string{"owner", "admin", "finance"}

type Service struct {
	db   *dbx.DB
	mail *mailx.SMTP
	log  *slog.Logger
}

func NewService(db *dbx.DB, mail *mailx.SMTP, log *slog.Logger) *Service {
	return &Service{db: db, mail: mail, log: log}
}

// Touch authn.ContactTracker: panel isteği yapan kullanıcıyı üye işyerinin bildirim alıcıları listesine işler.
func (s *Service) Touch(ctx context.Context, merchantID, userID, email, name, role string) {
	if userID == "" || merchantID == "" || email == "" {
		return
	}
	if _, err := s.db.Exec(ctx, `insert into notify_contacts (user_id, merchant_id, email, name, role) values ($1,$2,$3,$4,$5)
		on conflict (user_id, merchant_id) do update set email=excluded.email, name=excluded.name, role=excluded.role, updated_at=now()`,
		userID, merchantID, email, name, role); err != nil {
		s.log.Error("bildirim alıcısı işlenemedi", "err", err)
	}
}

// Notify bildirim gönderir. dedupeKey boşsa her çağrıda gönderilir; doluysa aynı (merchantID, typ, dedupeKey) için yalnızca ilk çağrı gönderir.
// SMTP yapılandırılmamışsa ya da alıcı yoksa sessizce döner; hata iş akışını bozmaz.
func (s *Service) Notify(ctx context.Context, merchantID, typ, dedupeKey, subject, body string) {
	if dedupeKey != "" {
		tag, err := s.db.Exec(ctx, `insert into notify_log (merchant_id, type, dedupe_key) values ($1,$2,$3) on conflict (merchant_id, type, dedupe_key) do nothing`, merchantID, typ, dedupeKey)
		if err != nil {
			s.log.Error("bildirim tekilleştirme kaydı yazılamadı", "type", typ, "err", err)
			return
		}
		if tag.RowsAffected() == 0 {
			return // bu olay için zaten gönderildi
		}
	}
	if s.mail == nil || !s.mail.Configured() {
		s.log.Warn("e-posta servisi yapılandırılmamış; bildirim gönderilmedi", "type", typ, "merchant", merchantID)
		return
	}
	rows, err := s.db.Query(ctx, `select nc.email, nc.name from notify_contacts nc
		left join notify_prefs np on np.user_id = nc.user_id and np.type = $2
		where nc.merchant_id = $1 and nc.role = any($3) and coalesce(np.enabled, true)`, merchantID, typ, eligibleRoles)
	if err != nil {
		s.log.Error("bildirim alıcıları okunamadı", "type", typ, "err", err)
		return
	}
	type recipient struct{ email, name string }
	var to []recipient
	for rows.Next() {
		var r recipient
		if err := rows.Scan(&r.email, &r.name); err == nil {
			to = append(to, r)
		}
	}
	rows.Close()
	for _, r := range to {
		if err := s.mail.Send(ctx, r.email, subject, body); err != nil {
			s.log.Error("bildirim e-postası gönderilemedi", "type", typ, "to", r.email, "err", err)
		}
	}
}

// Prefs kullanıcının bildirim tercihleridir (kayıt yoksa açık).
type Pref struct {
	Type    string `json:"type"`
	Label   string `json:"label"`
	Desc    string `json:"desc"`
	Enabled bool   `json:"enabled"`
}

func (s *Service) Prefs(ctx context.Context, userID string) ([]Pref, error) {
	rows, err := s.db.Query(ctx, `select type, enabled from notify_prefs where user_id=$1`, userID)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for rows.Next() {
		var t string
		var e bool
		if err := rows.Scan(&t, &e); err == nil {
			set[t] = e
		}
	}
	rows.Close()
	out := make([]Pref, len(Types))
	for i, t := range Types {
		enabled, ok := set[t.Key]
		if !ok {
			enabled = true
		}
		out[i] = Pref{Type: t.Key, Label: t.Label, Desc: t.Desc, Enabled: enabled}
	}
	return out, nil
}

func (s *Service) SetPref(ctx context.Context, userID, typ string, enabled bool) error {
	if !validType(typ) {
		return httpx.NotFound("Bilinmeyen bildirim türü")
	}
	_, err := s.db.Exec(ctx, `insert into notify_prefs (user_id, type, enabled) values ($1,$2,$3)
		on conflict (user_id, type) do update set enabled=excluded.enabled, updated_at=now()`, userID, typ, enabled)
	return err
}

// ---------------------------------------------------------------- Module

type Module struct {
	Svc  *Service
	auth *authn.Authenticator
}

func NewModule(db *dbx.DB, mail *mailx.SMTP, log *slog.Logger) *Module {
	return &Module{Svc: NewService(db, mail, log)}
}

func (m *Module) Name() string { return "notify" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}
func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }

// Routes: panel kullanıcısının kendi bildirim tercihleri.
//
//	GET /v1/me/notifications             tür listesi + açık/kapalı
//	PUT /v1/me/notifications/{type}      {enabled: bool}
func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	r.GET("/v1/me/notifications", func(w http.ResponseWriter, req *http.Request) error {
		p, err := authn.Must(req)
		if err != nil {
			return err
		}
		if p.Kind != authn.KindUser {
			return httpx.Forbidden("Bu uç yalnızca panel oturumu içindir")
		}
		list, err := m.Svc.Prefs(req.Context(), p.UserID)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
		return nil
	}, auth)

	r.PUT("/v1/me/notifications/{type}", func(w http.ResponseWriter, req *http.Request) error {
		p, err := authn.Must(req)
		if err != nil {
			return err
		}
		if p.Kind != authn.KindUser {
			return httpx.Forbidden("Bu uç yalnızca panel oturumu içindir")
		}
		var in struct {
			Enabled bool `json:"enabled"`
		}
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		if err := m.Svc.SetPref(req.Context(), p.UserID, req.PathValue("type"), in.Enabled); err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"type": req.PathValue("type"), "enabled": in.Enabled})
		return nil
	}, auth)
}
