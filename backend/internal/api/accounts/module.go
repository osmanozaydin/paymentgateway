package accounts

import (
	"embed"
	"io/fs"
	"net/http"

	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module kernel.Module: sağlayıcı kataloğu, hesaplar, komisyon matrisi.
type Module struct {
	Svc   *Service
	audit *audit.Service
	auth  *authn.Authenticator
}

func NewModule(db *dbx.DB, secret *cryptox.SecretBox, auditSvc *audit.Service) *Module {
	return &Module{Svc: NewService(db, secret), audit: auditSvc}
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "accounts" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()

	// Sağlayıcı kataloğu: hangi banka/ödeme kuruluşu hangi alanları ve işlemleri destekler.
	r.GET("/v1/providers", func(w http.ResponseWriter, req *http.Request) error {
		httpx.JSON(w, http.StatusOK, map[string]any{"data": vpos.Definitions()})
		return nil
	}, auth)

	// Herkese açık katalog (pazarlama sitesi ve dokümantasyon için): kimlik bilgisi alanları ve notlar hariç, yalnızca yetenek özeti.
	r.GET("/v1/catalog/providers", func(w http.ResponseWriter, req *http.Request) error {
		type entry struct {
			Code           string             `json:"code"`
			Name           string             `json:"name"`
			Group          vpos.ProviderGroup `json:"group"`
			Family         string             `json:"family"`
			Capabilities   []vpos.Capability  `json:"capabilities"`
			ThreeDModels   []string           `json:"threeDModels,omitempty"`
			MaxInstallment int                `json:"maxInstallment"`
			Currencies     []vpos.Currency    `json:"currencies"`
			Color          string             `json:"color,omitempty"`
		}
		defs := vpos.Definitions()
		out := make([]entry, 0, len(defs))
		for _, d := range defs {
			out = append(out, entry{d.Code, d.Name, d.Group, d.Family, d.Capabilities, d.ThreeDModels, d.MaxInstallment, d.Currencies, d.Color})
		}
		w.Header().Set("Cache-Control", "public, max-age=300")
		httpx.JSON(w, http.StatusOK, map[string]any{"data": out})
		return nil
	})

	authn.Scoped(r, auth, "/accounts", func(g *httpx.Router) {
		g.GET("", func(w http.ResponseWriter, req *http.Request) error {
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
		}, authn.Require(authn.PermAccountsRead))

		g.POST("", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in CreateInput
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			v, err := m.Svc.Create(req.Context(), mid, in)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "provider_account.create", "provider_account", v.ID,
				map[string]any{"provider": v.ProviderCode, "environment": v.Environment}))
			httpx.JSON(w, http.StatusCreated, v)
			return nil
		}, authn.Require(authn.PermAccountsWrite))

		g.GET("/{id}", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			v, err := m.Svc.Get(req.Context(), mid, req.PathValue("id"))
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, v)
			return nil
		}, authn.Require(authn.PermAccountsRead))

		g.PATCH("/{id}", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in UpdateInput
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			v, err := m.Svc.Update(req.Context(), mid, req.PathValue("id"), in)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "provider_account.update", "provider_account", v.ID,
				map[string]any{"credentialsChanged": in.Credentials != nil}))
			httpx.JSON(w, http.StatusOK, v)
			return nil
		}, authn.Require(authn.PermAccountsWrite))

		g.DELETE("/{id}", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			id := req.PathValue("id")
			if err := m.Svc.Delete(req.Context(), mid, id); err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "provider_account.delete", "provider_account", id, nil))
			w.WriteHeader(http.StatusNoContent)
			return nil
		}, authn.Require(authn.PermAccountsWrite))

		g.POST("/{id}/verify", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			id := req.PathValue("id")
			res, err := m.Svc.Verify(req.Context(), mid, id)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "provider_account.verify", "provider_account", id, map[string]any{"ok": res.OK}))
			httpx.JSON(w, http.StatusOK, res)
			return nil
		}, authn.Require(authn.PermAccountsWrite))

		g.GET("/{id}/commissions", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			rates, err := m.Svc.Rates(req.Context(), mid, req.PathValue("id"))
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"data": rates})
			return nil
		}, authn.Require(authn.PermAccountsRead))

		g.PUT("/{id}/commissions", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in struct {
				Rates []Rate `json:"rates"`
			}
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			id := req.PathValue("id")
			rates, err := m.Svc.ReplaceRates(req.Context(), mid, id, in.Rates)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "commission.replace", "provider_account", id, map[string]any{"count": len(rates)}))
			httpx.JSON(w, http.StatusOK, map[string]any{"data": rates})
			return nil
		}, authn.Require(authn.PermAccountsWrite))
	})
}
