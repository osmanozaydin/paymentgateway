package authn

import (
	"net/http"

	"paymentgateway/pkg/httpx"
)

// Scope isteğin çalıştığı üye işyeri kapsamını belirler.
//   - /v1/me/...                      → oturumdaki kullanıcının / API anahtarının kendi üye işyeri
//   - /v1/admin/merchants/{mid}/...   → yalnızca platform personeli; yol'daki üye işyeri
func Scope(r *http.Request) (*Principal, string, error) {
	p, err := Must(r)
	if err != nil {
		return nil, "", err
	}
	if mid := r.PathValue("mid"); mid != "" {
		if !p.IsStaff() {
			return nil, "", httpx.Forbidden("Yalnızca platform personeli")
		}
		return p, mid, nil
	}
	if p.MerchantID == "" {
		return nil, "", httpx.Forbidden("Bu oturum bir üye işyeri hesabına bağlı değil")
	}
	return p, p.MerchantID, nil
}

// Scoped aynı üye işyeri kaynağını hem kendi hesabı (/v1/me{sub}) hem de personel görünümü
// (/v1/admin/merchants/{mid}{sub}) altında bağlar; handler kodu tek kalır, kapsam Scope() ile çözülür.
func Scoped(r *httpx.Router, auth httpx.Middleware, sub string, register func(g *httpx.Router)) {
	register(r.Group("/v1/me"+sub, auth))
	register(r.Group("/v1/admin/merchants/{mid}"+sub, auth))
}
