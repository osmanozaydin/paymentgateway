// Package adminapi, panelin (console) SSO ile konuştuğu JSON yönetim API'sidir:
// personel kullanıcı yönetimi (admin panel) ve kiracı ekip yönetimi (müşteri paneli).
// Yetki, SSO'nun kendi ürettiği access token'ın rol claim'lerinden gelir.
package adminapi

import (
	"net/http"
	"slices"
	"strconv"

	"paymentgateway/internal/sso/identity"
	"paymentgateway/internal/sso/oidc"
	"paymentgateway/pkg/httpx"
)

type Module struct {
	ids  *identity.Service
	prov *oidc.Provider
	keys *oidc.Keys
}

func NewModule(ids *identity.Service, prov *oidc.Provider, keys *oidc.Keys) *Module {
	return &Module{ids: ids, prov: prov, keys: keys}
}

func (m *Module) Name() string { return "adminapi" }

func hasRole(c *oidc.AccessClaims, roles ...string) bool {
	for _, r := range roles {
		if slices.Contains(c.Roles, r) {
			return true
		}
	}
	return false
}

// staff platform yöneticisi (super_admin | admin) gerektiren sarmalayıcı.
func (m *Module) staff(h func(w http.ResponseWriter, r *http.Request, c *oidc.AccessClaims) error) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		c, err := m.prov.Authenticate(r)
		if err != nil {
			return err
		}
		if !hasRole(c, "super_admin", "admin") {
			return httpx.Forbidden("Bu işlem için yetkiniz yok")
		}
		return h(w, r, c)
	}
}

// tenantAdmin kiracı owner/admin rolü gerektirir.
func (m *Module) tenantAdmin(h func(w http.ResponseWriter, r *http.Request, c *oidc.AccessClaims) error) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		c, err := m.prov.Authenticate(r)
		if err != nil {
			return err
		}
		if c.TenantID == "" || (c.TenantRole != "owner" && c.TenantRole != "admin") {
			return httpx.Forbidden("Ekip yönetimi için hesap sahibi veya yönetici olmalısınız")
		}
		return h(w, r, c)
	}
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func (m *Module) Routes(r *httpx.Router) {
	// ---- Platform personeli ----
	r.GET("/api/admin/users", m.staff(func(w http.ResponseWriter, req *http.Request, _ *oidc.AccessClaims) error {
		q := req.URL.Query()
		list, total, err := m.ids.Repo().ListUsers(req.Context(), q.Get("q"), q.Get("staff") == "1", atoi(q.Get("limit")), atoi(q.Get("offset")))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list, "total": total})
		return nil
	}))

	r.POST("/api/admin/users", m.staff(func(w http.ResponseWriter, req *http.Request, c *oidc.AccessClaims) error {
		var in identity.AdminCreateUser
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		if slices.Contains(in.PlatformRoles, "super_admin") && !hasRole(c, "super_admin") {
			return httpx.Forbidden("super_admin rolünü yalnızca super_admin atayabilir")
		}
		u, gen, err := m.ids.AdminCreate(req.Context(), in)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusCreated, map[string]any{"user": u, "temporaryPassword": gen})
		return nil
	}))

	r.PATCH("/api/admin/users/{id}", m.staff(func(w http.ResponseWriter, req *http.Request, c *oidc.AccessClaims) error {
		var in struct {
			Name          *string  `json:"name"`
			Status        *string  `json:"status"`
			PlatformRoles []string `json:"platformRoles"`
		}
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		id := req.PathValue("id")
		if id == c.UserID && (in.Status != nil || in.PlatformRoles != nil) {
			return httpx.Forbidden("Kendi durumunuzu veya rollerinizi değiştiremezsiniz")
		}
		if in.Status != nil && *in.Status != "active" && *in.Status != "disabled" {
			return httpx.Unprocessable(map[string]string{"status": "active veya disabled olmalı"})
		}
		for _, role := range in.PlatformRoles {
			if !slices.Contains(identity.PlatformRoles, role) {
				return httpx.Unprocessable(map[string]string{"platformRoles": "geçersiz rol: " + role})
			}
		}
		target, err := m.ids.Repo().UserByID(req.Context(), id)
		if err != nil {
			return httpx.NotFound("Kullanıcı bulunamadı")
		}
		touchesSuper := slices.Contains(in.PlatformRoles, "super_admin") || slices.Contains(target.PlatformRoles, "super_admin")
		if in.PlatformRoles != nil && touchesSuper && !hasRole(c, "super_admin") {
			return httpx.Forbidden("super_admin rolünü yalnızca super_admin değiştirebilir")
		}
		u, err := m.ids.Repo().UpdateUser(req.Context(), id, in.Name, in.Status, in.PlatformRoles, in.PlatformRoles != nil)
		if err != nil {
			return err
		}
		if in.Status != nil && *in.Status == "disabled" {
			_ = m.ids.Repo().RevokeUserSessions(req.Context(), id, "")
			_ = m.prov.RevokeAllForUser(req.Context(), id)
		}
		httpx.JSON(w, http.StatusOK, u)
		return nil
	}))

	r.POST("/api/admin/users/{id}/reset-password", m.staff(func(w http.ResponseWriter, req *http.Request, c *oidc.AccessClaims) error {
		id := req.PathValue("id")
		if target, err := m.ids.Repo().UserByID(req.Context(), id); err == nil && slices.Contains(target.PlatformRoles, "super_admin") && !hasRole(c, "super_admin") {
			return httpx.Forbidden("super_admin hesabının parolasını yalnızca super_admin sıfırlayabilir")
		}
		pw, err := m.ids.AdminResetPassword(req.Context(), id)
		if err != nil {
			return err
		}
		_ = m.prov.RevokeAllForUser(req.Context(), id)
		httpx.JSON(w, http.StatusOK, map[string]any{"temporaryPassword": pw})
		return nil
	}))

	r.POST("/api/admin/users/{id}/reset-mfa", m.staff(func(w http.ResponseWriter, req *http.Request, c *oidc.AccessClaims) error {
		id := req.PathValue("id")
		if target, err := m.ids.Repo().UserByID(req.Context(), id); err == nil && slices.Contains(target.PlatformRoles, "super_admin") && !hasRole(c, "super_admin") {
			return httpx.Forbidden("super_admin hesabının MFA'sını yalnızca super_admin sıfırlayabilir")
		}
		if err := m.ids.Repo().DisableTOTP(req.Context(), id); err != nil {
			return err
		}
		_ = m.ids.Repo().RevokeUserSessions(req.Context(), id, "")
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
		return nil
	}))

	r.GET("/api/admin/tenants", m.staff(func(w http.ResponseWriter, req *http.Request, _ *oidc.AccessClaims) error {
		q := req.URL.Query()
		list, total, err := m.ids.Repo().ListTenants(req.Context(), q.Get("q"), atoi(q.Get("limit")), atoi(q.Get("offset")))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list, "total": total})
		return nil
	}))

	r.GET("/api/admin/tenants/{id}/members", m.staff(func(w http.ResponseWriter, req *http.Request, _ *oidc.AccessClaims) error {
		list, err := m.ids.Repo().Members(req.Context(), req.PathValue("id"))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
		return nil
	}))

	r.GET("/api/admin/events", m.staff(func(w http.ResponseWriter, req *http.Request, _ *oidc.AccessClaims) error {
		q := req.URL.Query()
		list, err := m.ids.Repo().Events(req.Context(), q.Get("userId"), atoi(q.Get("limit")))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
		return nil
	}))

	r.POST("/api/admin/keys/rotate", func(w http.ResponseWriter, req *http.Request) error {
		c, err := m.prov.Authenticate(req)
		if err != nil {
			return err
		}
		if !hasRole(c, "super_admin") {
			return httpx.Forbidden("Yalnızca super_admin")
		}
		if err := m.keys.Rotate(req.Context()); err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
		return nil
	})

	// ---- Kiracı ekip yönetimi (müşteri paneli) ----
	r.GET("/api/tenant/members", m.tenantAdmin(func(w http.ResponseWriter, req *http.Request, c *oidc.AccessClaims) error {
		members, err := m.ids.Repo().Members(req.Context(), c.TenantID)
		if err != nil {
			return err
		}
		invs, err := m.ids.Repo().PendingInvitations(req.Context(), c.TenantID)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"members": members, "invitations": invs, "mailConfigured": m.ids.MailConfigured()})
		return nil
	}))

	r.POST("/api/tenant/invitations", m.tenantAdmin(func(w http.ResponseWriter, req *http.Request, c *oidc.AccessClaims) error {
		var in struct {
			Email string `json:"email"`
			Role  string `json:"role"`
		}
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		if in.Role == "admin" && c.TenantRole != "owner" {
			return httpx.Forbidden("Yönetici rolünü yalnızca hesap sahibi atayabilir")
		}
		link, err := m.ids.Invite(req.Context(), c.TenantID, c.Email, in.Email, in.Role)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusCreated, map[string]any{"link": link, "emailSent": m.ids.MailConfigured()})
		return nil
	}))

	r.PATCH("/api/tenant/members/{userId}", m.tenantAdmin(func(w http.ResponseWriter, req *http.Request, c *oidc.AccessClaims) error {
		var in struct {
			Role string `json:"role"`
		}
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		if in.Role == "admin" && c.TenantRole != "owner" {
			return httpx.Forbidden("Yönetici rolünü yalnızca hesap sahibi atayabilir")
		}
		if err := m.ids.SetMemberRole(req.Context(), c.TenantID, req.PathValue("userId"), in.Role); err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
		return nil
	}))

	r.DELETE("/api/tenant/members/{userId}", m.tenantAdmin(func(w http.ResponseWriter, req *http.Request, c *oidc.AccessClaims) error {
		uid := req.PathValue("userId")
		if uid == c.UserID {
			return httpx.Forbidden("Kendinizi çıkaramazsınız")
		}
		if err := m.ids.RemoveMember(req.Context(), c.TenantID, uid); err != nil {
			return err
		}
		_ = m.prov.RevokeAllForUser(req.Context(), uid)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	// Oturumdaki kullanıcının hesap listesi (hesap değiştirme menüsü için)
	r.GET("/api/me", func(w http.ResponseWriter, req *http.Request) error {
		c, err := m.prov.Authenticate(req)
		if err != nil {
			return err
		}
		ms, err := m.ids.Repo().MembershipsOf(req.Context(), c.UserID)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"userId": c.UserID, "email": c.Email, "roles": c.Roles, "tenantId": c.TenantID, "memberships": ms})
		return nil
	})
}
