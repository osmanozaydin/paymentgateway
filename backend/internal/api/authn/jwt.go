package authn

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"paymentgateway/pkg/httpx"
)

// Claims SSO'nun ürettiği access token içeriğidir.
type Claims struct {
	jwt.RegisteredClaims
	Email      string   `json:"email,omitempty"`
	Name       string   `json:"name,omitempty"`
	Roles      []string `json:"roles,omitempty"` // platform rolleri
	TenantID   string   `json:"tid,omitempty"`
	TenantName string   `json:"tname,omitempty"`
	TenantRole string   `json:"trole,omitempty"`
}

// Verifier SSO access token'larını JWKS ile doğrular (ES256).
type Verifier struct {
	issuer   string
	audience string
	jwksURL  string
	http     *http.Client

	mu        sync.RWMutex
	keys      map[string]*ecdsa.PublicKey
	lastFetch time.Time
}

func NewVerifier(issuer, audience, jwksURL string) *Verifier {
	return &Verifier{issuer: issuer, audience: audience, jwksURL: jwksURL, http: &http.Client{Timeout: 10 * time.Second}, keys: map[string]*ecdsa.PublicKey{}}
}

func (v *Verifier) keyFor(ctx context.Context, kid string) (*ecdsa.PublicKey, error) {
	v.mu.RLock()
	k, ok := v.keys[kid]
	stale := time.Since(v.lastFetch)
	v.mu.RUnlock()
	if ok {
		return k, nil
	}
	// Bilinmeyen kid: anahtar dönüşümü olabilir; en fazla 10 sn'de bir yenile.
	if stale < 10*time.Second {
		return nil, errors.New("bilinmeyen anahtar kimliği")
	}
	if err := v.refresh(ctx); err != nil {
		return nil, err
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	return nil, errors.New("bilinmeyen anahtar kimliği")
}

func (v *Verifier) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return err
	}
	res, err := v.http.Do(req)
	if err != nil {
		return fmt.Errorf("JWKS alınamadı: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("JWKS HTTP %d", res.StatusCode)
	}
	var doc struct {
		Keys []struct {
			Kty, Crv, Kid, X, Y, Alg, Use string
		} `json:"keys"`
	}
	if err := json.NewDecoder(res.Body).Decode(&doc); err != nil {
		return err
	}
	keys := map[string]*ecdsa.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kty != "EC" || k.Crv != "P-256" {
			continue
		}
		xb, err1 := base64.RawURLEncoding.DecodeString(k.X)
		yb, err2 := base64.RawURLEncoding.DecodeString(k.Y)
		if err1 != nil || err2 != nil {
			continue
		}
		keys[k.Kid] = &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(xb), Y: new(big.Int).SetBytes(yb)}
	}
	v.mu.Lock()
	v.keys, v.lastFetch = keys, time.Now()
	v.mu.Unlock()
	return nil
}

// Verify token'ı doğrular ve claim'leri döndürür.
func (v *Verifier) Verify(ctx context.Context, token string) (*Claims, error) {
	claims := &Claims{}
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"ES256"}), jwt.WithIssuer(v.issuer), jwt.WithExpirationRequired(), jwt.WithLeeway(10 * time.Second),
	}
	if v.audience != "" {
		opts = append(opts, jwt.WithAudience(v.audience))
	}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return v.keyFor(ctx, kid)
	}, opts...)
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// KeyAuthenticator üye işyeri API anahtarlarını doğrular (merchants modülü uygular).
type KeyAuthenticator interface {
	AuthenticateKey(ctx context.Context, secret, ip string) (*Principal, error)
}

// TenantResolver SSO tenant'ını üye işyeri kaydına çözer (yoksa oluşturur).
type TenantResolver interface {
	ResolveMerchant(ctx context.Context, p *Principal) (merchantID string, err error)
}

// ContactTracker panel kullanıcılarının (e-posta, ad, rol) izini tutar; bildirim tercihleri bunu kullanır (isteğe bağlı, notify modülü uygular).
type ContactTracker interface {
	Touch(ctx context.Context, merchantID, userID, email, name, role string)
}

// Authenticator Authorization başlığından Principal üretir.
type Authenticator struct {
	Verifier *Verifier
	Keys     KeyAuthenticator
	Tenants  TenantResolver
	Contacts ContactTracker
	Log      *slog.Logger
}

// Middleware kimlik doğrulaması zorunlu tutar.
func (a *Authenticator) Middleware() httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := a.authenticate(r)
			if err != nil {
				httpx.WriteError(w, r, a.Log, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(With(r.Context(), p)))
		})
	}
}

func (a *Authenticator) authenticate(r *http.Request) (*Principal, error) {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || strings.TrimSpace(tok) == "" {
		if a.Log != nil {
			a.Log.Warn("oturum token'ı reddedildi", "reason", "Authorization başlığı yok ya da boş", "path", r.URL.Path)
		}
		return nil, httpx.Unauthorized("Authorization: Bearer <anahtar veya token> başlığı gerekli")
	}
	tok = strings.TrimSpace(tok)
	if strings.HasPrefix(tok, "pgw_") {
		if a.Keys == nil {
			return nil, httpx.Unauthorized("API anahtarı doğrulaması kapalı")
		}
		return a.Keys.AuthenticateKey(r.Context(), tok, httpx.ClientIPFrom(r.Context()))
	}
	if a.Verifier == nil {
		return nil, httpx.Unauthorized("Oturum doğrulaması kapalı")
	}
	c, err := a.Verifier.Verify(r.Context(), tok)
	if err != nil {
		if a.Log != nil { // token'ın kendisi loglanmaz; yalnızca ret nedeni
			a.Log.Warn("oturum token'ı reddedildi", "reason", err.Error(), "path", r.URL.Path)
		}
		return nil, httpx.Unauthorized("Geçersiz veya süresi dolmuş oturum")
	}
	p := &Principal{
		Kind: KindUser, UserID: c.Subject, Email: c.Email, Name: c.Name, PlatformRoles: c.Roles,
		TenantID: c.TenantID, TenantName: c.TenantName, TenantRole: c.TenantRole,
	}
	if p.TenantID != "" && a.Tenants != nil {
		mid, err := a.Tenants.ResolveMerchant(r.Context(), p)
		if err != nil {
			return nil, httpx.Internal(err)
		}
		p.MerchantID = mid
	}
	if a.Contacts != nil && p.MerchantID != "" && p.UserID != "" {
		a.Contacts.Touch(r.Context(), p.MerchantID, p.UserID, p.Email, p.Name, p.TenantRole)
	}
	return p, nil
}
