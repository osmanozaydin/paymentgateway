package merchants

import (
	"embed"
	"io/fs"
	"net/http"
	"strconv"

	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module kernel.Module: üye işyeri profili, API anahtarları, yönetici onay akışı.
type Module struct {
	Svc   *Service
	audit *audit.Service
	auth  *authn.Authenticator
}

func NewModule(db dbx.Querier, auditSvc *audit.Service) *Module {
	return &Module{Svc: NewService(NewRepo(db)), audit: auditSvc}
}

// SetAuthenticator rotalar için kimlik doğrulayıcıyı bağlar (composition root'ta).
func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }

func (m *Module) Name() string { return "merchants" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

// Routes:
//
//	GET    /v1/me                          oturum + üye işyeri özeti
//	PATCH  /v1/me/merchant                 profil güncelle
//	GET    /v1/me/api-keys                 anahtarlar
//	POST   /v1/me/api-keys                 anahtar oluştur (secret bir kez döner)
//	DELETE /v1/me/api-keys/{id}            anahtarı iptal et
//	GET    /v1/admin/merchants             yönetici: liste
//	GET    /v1/admin/merchants/{mid}       yönetici: detay
//	POST   /v1/admin/merchants/{mid}/status  yönetici: onay/askıya alma/canlı mod
//	GET    /v1/admin/merchants/{mid}/api-keys yönetici: anahtar listesi
func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	me := r.Group("/v1/me", auth)

	me.GET("", func(w http.ResponseWriter, req *http.Request) error {
		p, err := authn.Must(req)
		if err != nil {
			return err
		}
		out := map[string]any{"user": map[string]any{
			"id": p.UserID, "email": p.Email, "name": p.Name, "platformRoles": p.PlatformRoles,
			"tenantId": p.TenantID, "tenantRole": p.TenantRole, "isStaff": p.IsStaff(),
		}}
		if p.MerchantID != "" {
			merchant, err := m.Svc.Get(req.Context(), p.MerchantID)
			if err != nil {
				return err
			}
			out["merchant"] = merchant
		}
		httpx.JSON(w, http.StatusOK, out)
		return nil
	})

	me.PATCH("/merchant", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := scope(req)
		if err != nil {
			return err
		}
		var in ProfileUpdate
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		merchant, err := m.Svc.UpdateProfile(req.Context(), mid, in)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "merchant.update", "merchant", mid, nil))
		httpx.JSON(w, http.StatusOK, merchant)
		return nil
	}, authn.Require(authn.PermMerchantWrite))

	me.PATCH("/settings", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := scope(req)
		if err != nil {
			return err
		}
		var patch map[string]any
		if err := httpx.Decode(req, &patch); err != nil {
			return err
		}
		merchant, err := m.Svc.UpdateSettings(req.Context(), mid, patch)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "merchant.settings_update", "merchant", mid, patch))
		httpx.JSON(w, http.StatusOK, merchant)
		return nil
	}, authn.Require(authn.PermMerchantWrite))

	me.GET("/api-keys", func(w http.ResponseWriter, req *http.Request) error {
		_, mid, err := scope(req)
		if err != nil {
			return err
		}
		keys, err := m.Svc.ListKeys(req.Context(), mid)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": keys})
		return nil
	}, authn.Require(authn.PermKeysManage))

	me.POST("/api-keys", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := scope(req)
		if err != nil {
			return err
		}
		var in CreateKeyInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		k, err := m.Svc.CreateKey(req.Context(), mid, firstNonEmpty(p.Email, p.UserID), in)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "api_key.create", "api_key", k.ID, map[string]any{"mode": k.Mode, "name": k.Name}))
		httpx.JSON(w, http.StatusCreated, k)
		return nil
	}, authn.Require(authn.PermKeysManage))

	me.DELETE("/api-keys/{id}", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := scope(req)
		if err != nil {
			return err
		}
		k, err := m.Svc.RevokeKey(req.Context(), mid, req.PathValue("id"))
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "api_key.revoke", "api_key", k.ID, nil))
		httpx.JSON(w, http.StatusOK, k)
		return nil
	}, authn.Require(authn.PermKeysManage))

	adm := r.Group("/v1/admin/merchants", auth)
	adm.GET("", func(w http.ResponseWriter, req *http.Request) error {
		q := req.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		list, total, err := m.Svc.List(req.Context(), ListFilter{Query: q.Get("q"), Status: q.Get("status"), Limit: limit, Offset: offset})
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list, "total": total})
		return nil
	}, authn.Require(authn.PermAdminMerchants))

	adm.GET("/{mid}", func(w http.ResponseWriter, req *http.Request) error {
		merchant, err := m.Svc.Get(req.Context(), req.PathValue("mid"))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, merchant)
		return nil
	}, authn.Require(authn.PermAdminMerchants))

	adm.POST("/{mid}/status", func(w http.ResponseWriter, req *http.Request) error {
		p, _ := authn.Must(req)
		var in struct {
			Status      Status `json:"status"`
			LiveEnabled bool   `json:"liveEnabled"`
		}
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		mid := req.PathValue("mid")
		merchant, err := m.Svc.SetStatus(req.Context(), mid, in.Status, in.LiveEnabled)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "merchant.status", "merchant", mid,
			map[string]any{"status": in.Status, "liveEnabled": in.LiveEnabled}))
		httpx.JSON(w, http.StatusOK, merchant)
		return nil
	}, authn.Require(authn.PermAdminMerchants))

	adm.GET("/{mid}/api-keys", func(w http.ResponseWriter, req *http.Request) error {
		keys, err := m.Svc.ListKeys(req.Context(), req.PathValue("mid"))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": keys})
		return nil
	}, authn.Require(authn.PermAdminMerchants))
}

// scope istekteki üye işyeri kapsamını belirler: kiracı kullanıcısı için kendi hesabı.
func scope(req *http.Request) (*authn.Principal, string, error) {
	p, err := authn.Must(req)
	if err != nil {
		return nil, "", err
	}
	mid := p.MerchantID
	if mid == "" {
		return nil, "", httpx.Forbidden("Bu oturum bir üye işyeri hesabına bağlı değil")
	}
	return p, mid, nil
}
