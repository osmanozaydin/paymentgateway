// Package authn, API'ye gelen isteklerin kimliğini (SSO JWT ya da üye işyeri API anahtarı) ve yetkilerini (RBAC) yönetir.
package authn

import (
	"context"
	"log/slog"
	"net/http"
	"slices"

	"paymentgateway/pkg/httpx"
)

type Kind string

const (
	KindUser   Kind = "user"
	KindAPIKey Kind = "apikey"
)

// Principal isteği yapan tarafın kimliğidir.
type Principal struct {
	Kind          Kind
	UserID        string
	Email         string
	Name          string
	PlatformRoles []string // super_admin, admin, support, finance
	TenantID      string   // SSO tenant (= üye işyeri hesabı)
	TenantName    string
	TenantRole    string // owner, admin, developer, finance, viewer
	MerchantID    string // çözümlenmiş üye işyeri kaydı (tenant → merchants)
	Mode          string // API anahtarı için: test | live
	KeyID         string
}

// IsStaff platform personeli midir (admin panel erişimi).
func (p *Principal) IsStaff() bool { return len(p.PlatformRoles) > 0 }

// Can izin kontrolü: platform rollerinden veya kiracı rolünden gelen izinlerin birleşimi.
func (p *Principal) Can(perm string) bool {
	if p.Kind == KindAPIKey {
		return slices.Contains(apiKeyPerms, perm)
	}
	for _, r := range p.PlatformRoles {
		if slices.Contains(platformRolePerms[r], perm) || slices.Contains(platformRolePerms[r], "*") {
			return true
		}
	}
	return slices.Contains(tenantRolePerms[p.TenantRole], perm)
}

// ---- İzinler ----
const (
	PermPaymentsRead   = "payments:read"
	PermPaymentsWrite  = "payments:write" // ödeme başlatma/iptal/iade/kapama
	PermAccountsRead   = "accounts:read"
	PermAccountsWrite  = "accounts:write"
	PermRoutingRead    = "routing:read"
	PermRoutingWrite   = "routing:write"
	PermKeysManage     = "keys:manage"
	PermWebhooksManage = "webhooks:manage"
	PermReportsRead    = "reports:read"
	PermMerchantRead   = "merchant:read"
	PermMerchantWrite  = "merchant:write"

	PermAdminMerchants = "admin:merchants" // üye işyeri listesi / onay / askıya alma
	PermAdminBins      = "admin:bins"
	PermAdminAudit     = "admin:audit"
	PermAdminPayments  = "admin:payments" // tüm işlemleri görme
	PermAdminBilling   = "admin:billing"  // abonelik paketleri, fiyatlar, paket atama
)

// API anahtarı yalnızca ödeme operasyonlarını yapabilir.
var apiKeyPerms = []string{PermPaymentsRead, PermPaymentsWrite}

var tenantRolePerms = map[string][]string{
	"owner": {
		PermPaymentsRead, PermPaymentsWrite, PermAccountsRead, PermAccountsWrite, PermRoutingRead, PermRoutingWrite,
		PermKeysManage, PermWebhooksManage, PermReportsRead, PermMerchantRead, PermMerchantWrite,
	},
	"admin": {
		PermPaymentsRead, PermPaymentsWrite, PermAccountsRead, PermAccountsWrite, PermRoutingRead, PermRoutingWrite,
		PermKeysManage, PermWebhooksManage, PermReportsRead, PermMerchantRead,
	},
	"developer": {PermPaymentsRead, PermAccountsRead, PermRoutingRead, PermKeysManage, PermWebhooksManage, PermReportsRead, PermMerchantRead},
	"finance":   {PermPaymentsRead, PermPaymentsWrite, PermReportsRead, PermAccountsRead, PermMerchantRead},
	"viewer":    {PermPaymentsRead, PermReportsRead, PermAccountsRead, PermRoutingRead, PermMerchantRead},
}

var platformRolePerms = map[string][]string{
	"super_admin": {"*"},
	"admin": {
		PermAdminMerchants, PermAdminBins, PermAdminAudit, PermAdminPayments, PermAdminBilling, PermPaymentsRead, PermPaymentsWrite, PermAccountsRead, PermAccountsWrite,
		PermRoutingRead, PermRoutingWrite, PermReportsRead, PermMerchantRead, PermMerchantWrite, PermKeysManage, PermWebhooksManage,
	},
	"support": {PermAdminMerchants, PermAdminPayments, PermPaymentsRead, PermAccountsRead, PermRoutingRead, PermReportsRead, PermMerchantRead},
	"finance": {PermAdminPayments, PermPaymentsRead, PermPaymentsWrite, PermReportsRead, PermMerchantRead},
}

// TenantRoles / PlatformRoles panelde gösterim ve doğrulama için.
func TenantRoles() []string   { return []string{"owner", "admin", "developer", "finance", "viewer"} }
func PlatformRoles() []string { return []string{"super_admin", "admin", "support", "finance"} }

type ctxKey struct{}

// With principal'ı bağlama koyar.
func With(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// From bağlamdaki principal'ı verir (yoksa nil).
func From(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}

// Must principal yoksa 401 döndürür.
func Must(r *http.Request) (*Principal, error) {
	p := From(r.Context())
	if p == nil {
		return nil, httpx.Unauthorized("Kimlik doğrulaması gerekli")
	}
	return p, nil
}

// Require izin gerektiren bir middleware'dir.
func Require(perm string) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := From(r.Context())
			if p == nil {
				writeErr(w, r, httpx.Unauthorized("Kimlik doğrulaması gerekli"))
				return
			}
			if !p.Can(perm) {
				writeErr(w, r, httpx.Forbidden("Bu işlem için yetkiniz yok ("+perm+")"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireStaff platform personeli gerektirir.
func RequireStaff() httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := From(r.Context())
			if p == nil {
				writeErr(w, r, httpx.Unauthorized("Kimlik doğrulaması gerekli"))
				return
			}
			if !p.IsStaff() {
				writeErr(w, r, httpx.Forbidden("Yalnızca platform personeli"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	httpx.WriteError(w, r, slog.Default(), err)
}
