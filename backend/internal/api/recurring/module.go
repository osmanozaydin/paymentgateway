package recurring

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/kernel"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module kernel.Module: tekrarlayan ödeme planları ve tahsilat işçisi.
type Module struct {
	Svc   *Service
	audit *audit.Service
	auth  *authn.Authenticator
}

func NewModule(db *dbx.DB, pay Charger, events Publisher, log *slog.Logger, auditSvc *audit.Service) *Module {
	return &Module{Svc: NewService(db, pay, events, log), audit: auditSvc}
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "recurring" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

func (m *Module) Workers() []kernel.Worker { return []kernel.Worker{&worker{svc: m.Svc}} }

type worker struct{ svc *Service }

func (w *worker) Name() string { return "recurring-charger" }
func (w *worker) Run(ctx context.Context) error {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			for {
				n, err := w.svc.RunDue(ctx)
				if err != nil {
					w.svc.log.Error("tekrarlayan tahsilat hatası", "err", err)
					break
				}
				if n > 0 {
					w.svc.log.Info("tekrarlayan tahsilatlar işlendi", "count", n)
				}
				if n < 25 {
					break
				}
			}
		}
	}
}

// Routes:
//
//	POST   /v1/recurring                  plan oluştur (kayıtlı kart gerekir)
//	GET    /v1/recurring                  liste (?status, customerRef, cardId)
//	GET    /v1/recurring/{id}             detay (+kart, son denemeler)
//	PATCH  /v1/recurring/{id}             tutar / açıklama / kart / maxRuns güncelle
//	POST   /v1/recurring/{id}/pause       duraklat
//	POST   /v1/recurring/{id}/resume      sürdür (gecikmişse hemen tekrar dener)
//	POST   /v1/recurring/{id}/cancel      iptal
//
// Aynı uçlar panel için /v1/me/recurring ve personel için /v1/admin/merchants/{mid}/recurring altında da bağlıdır.
func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	m.mount(r.Group("/v1/recurring", auth))
	authn.Scoped(r, auth, "/recurring", m.mount)
}

func by(p *authn.Principal) string {
	if p.Kind == authn.KindAPIKey {
		return "key:" + p.KeyID
	}
	return p.Email
}

func (m *Module) mount(g *httpx.Router) {
	g.POST("", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		var in CreateInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		mode := in.Mode
		if p.Kind == authn.KindAPIKey {
			mode = p.Mode
		} else if mode == "" {
			mode = "test"
		}
		plan, err := m.Svc.Create(req.Context(), mid, mode, by(p), in)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "recurring.create", "recurring", plan.ID, map[string]any{"amount": plan.Amount, "interval": plan.IntervalUnit, "cardId": plan.CardID}))
		httpx.JSON(w, http.StatusCreated, plan)
		return nil
	}, authn.Require(authn.PermPaymentsWrite))

	g.GET("", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		q := req.URL.Query()
		f := ListFilter{Mode: q.Get("mode"), Status: q.Get("status"), CustomerRef: q.Get("customerRef"), CardID: q.Get("cardId")}
		if p.Kind == authn.KindAPIKey {
			f.Mode = p.Mode
		}
		f.Limit, _ = strconv.Atoi(q.Get("limit"))
		f.Offset, _ = strconv.Atoi(q.Get("offset"))
		list, total, err := m.Svc.List(req.Context(), mid, f)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list, "total": total})
		return nil
	}, authn.Require(authn.PermPaymentsRead))

	g.GET("/{id}", func(w http.ResponseWriter, req *http.Request) error {
		_, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		plan, err := m.Svc.Get(req.Context(), mid, req.PathValue("id"))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, plan)
		return nil
	}, authn.Require(authn.PermPaymentsRead))

	g.PATCH("/{id}", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		var in UpdateInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		plan, err := m.Svc.Update(req.Context(), mid, req.PathValue("id"), in)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "recurring.update", "recurring", plan.ID, nil))
		httpx.JSON(w, http.StatusOK, plan)
		return nil
	}, authn.Require(authn.PermPaymentsWrite))

	for action, fn := range map[string]func(context.Context, string, string) (*Plan, error){
		"pause": m.Svc.Pause, "resume": m.Svc.Resume, "cancel": m.Svc.Cancel,
	} {
		g.POST("/{id}/"+action, func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			plan, err := fn(req.Context(), mid, req.PathValue("id"))
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "recurring."+action, "recurring", plan.ID, nil))
			httpx.JSON(w, http.StatusOK, plan)
			return nil
		}, authn.Require(authn.PermPaymentsWrite))
	}
}
