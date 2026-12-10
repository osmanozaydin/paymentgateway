package merchants

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

type ProfileUpdate struct {
	Name      *string `json:"name"`
	LegalName *string `json:"legalName"`
	TaxOffice *string `json:"taxOffice"`
	TaxNumber *string `json:"taxNumber"`
	Email     *string `json:"email"`
	Phone     *string `json:"phone"`
	Website   *string `json:"website"`
}

type cachedKey struct {
	principal *authn.Principal
	key       APIKey
	merchant  Merchant
	expires   time.Time
	touched   time.Time
}

// Service iş kurallarını uygular: tenant çözümleme, API anahtarı doğrulama (önbellekli), durum yönetimi.
type Service struct {
	repo *Repo

	mu       sync.RWMutex
	keyCache map[string]*cachedKey // key_hash -> ...
	tenants  map[string]tenantEntry
	names    map[string]nameEntry
	keyTTL   time.Duration
}

type tenantEntry struct {
	id      string
	expires time.Time
}

func NewService(repo *Repo) *Service {
	return &Service{repo: repo, keyCache: map[string]*cachedKey{}, tenants: map[string]tenantEntry{}, keyTTL: 30 * time.Second}
}

// ResolveMerchant authn.TenantResolver: SSO tenant'ını üye işyeri kaydına çözer, yoksa oluşturur.
func (s *Service) ResolveMerchant(ctx context.Context, p *authn.Principal) (string, error) {
	s.mu.RLock()
	e, ok := s.tenants[p.TenantID]
	s.mu.RUnlock()
	if ok && time.Now().Before(e.expires) {
		return e.id, nil
	}
	m, err := s.repo.GetByTenant(ctx, p.TenantID)
	if dbx.IsNoRows(err) {
		name := firstNonEmpty(p.TenantName, p.Email, "Yeni Üye İşyeri")
		m, err = s.repo.Provision(ctx, p.TenantID, name, p.Email)
	}
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.tenants[p.TenantID] = tenantEntry{id: m.ID, expires: time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	return m.ID, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// ---- API anahtarları ----

// CreateKeyInput API anahtarı oluşturma girdisi.
type CreateKeyInput struct {
	Name        string   `json:"name"`
	Mode        string   `json:"mode"`
	IPAllowlist []string `json:"ipAllowlist"`
}

// CreatedKey oluşturulan anahtar; Secret yalnızca bu yanıtta görünür.
type CreatedKey struct {
	APIKey
	Secret string `json:"secret"`
}

func (s *Service) CreateKey(ctx context.Context, merchantID, actor string, in CreateKeyInput) (*CreatedKey, error) {
	v := httpx.NewValidation()
	in.Name = strings.TrimSpace(in.Name)
	v.Required("name", in.Name)
	v.Check(in.Mode == "test" || in.Mode == "live", "mode", "test veya live olmalı")
	if err := v.Err(); err != nil {
		return nil, err
	}
	m, err := s.repo.Get(ctx, merchantID)
	if err != nil {
		return nil, httpx.NotFound("Üye işyeri bulunamadı")
	}
	if in.Mode == "live" && (!m.LiveEnabled || m.Status != StatusActive) {
		return nil, httpx.Forbidden("Canlı API anahtarı için hesabınızın onaylanmış olması gerekir")
	}
	secret := "pgw_" + in.Mode + "_" + cryptox.RandomToken(24)
	k, err := s.repo.CreateKey(ctx, APIKey{
		ID: idgen.New("key"), MerchantID: merchantID, Name: in.Name, Mode: in.Mode, KeyPrefix: secret[:14],
		KeyHash: cryptox.SHA256Hex(secret), IPAllowlist: nonNil(in.IPAllowlist), CreatedBy: actor,
	})
	if err != nil {
		return nil, err
	}
	return &CreatedKey{APIKey: *k, Secret: secret}, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (s *Service) RevokeKey(ctx context.Context, merchantID, id string) (*APIKey, error) {
	k, err := s.repo.RevokeKey(ctx, merchantID, id)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("API anahtarı bulunamadı veya zaten iptal edilmiş")
	}
	if err == nil {
		s.mu.Lock()
		delete(s.keyCache, k.KeyHash)
		s.mu.Unlock()
	}
	return k, err
}

func (s *Service) ListKeys(ctx context.Context, merchantID string) ([]APIKey, error) {
	return s.repo.ListKeys(ctx, merchantID)
}

// AuthenticateKey authn.KeyAuthenticator: API anahtarını doğrular. Sıcak yol olduğundan sonuç kısa süre önbelleğe alınır.
func (s *Service) AuthenticateKey(ctx context.Context, secret, ip string) (*authn.Principal, error) {
	hash := cryptox.SHA256Hex(secret)
	now := time.Now()

	s.mu.RLock()
	c, ok := s.keyCache[hash]
	s.mu.RUnlock()
	if !ok || now.After(c.expires) {
		k, err := s.repo.KeyByHash(ctx, hash)
		if err != nil {
			if dbx.IsNoRows(err) {
				return nil, httpx.Unauthorized("Geçersiz API anahtarı")
			}
			return nil, err
		}
		m, err := s.repo.Get(ctx, k.MerchantID)
		if err != nil {
			return nil, err
		}
		c = &cachedKey{key: *k, merchant: *m, expires: now.Add(s.keyTTL), touched: now.Add(-time.Hour)}
		c.principal = &authn.Principal{Kind: authn.KindAPIKey, MerchantID: m.ID, Mode: k.Mode, KeyID: k.ID, TenantID: m.TenantID}
		s.mu.Lock()
		s.keyCache[hash] = c
		s.mu.Unlock()
	}
	if c.key.RevokedAt != nil {
		return nil, httpx.Unauthorized("API anahtarı iptal edilmiş")
	}
	switch {
	case c.merchant.Status == StatusSuspended:
		return nil, httpx.Forbidden("Hesap askıya alınmış")
	case c.key.Mode == "live" && (c.merchant.Status != StatusActive || !c.merchant.LiveEnabled):
		return nil, httpx.Forbidden("Canlı mod hesabınız için etkin değil")
	}
	if len(c.key.IPAllowlist) > 0 && !slices.Contains(c.key.IPAllowlist, ip) {
		return nil, httpx.Forbidden("İstek IP adresi bu anahtar için izinli değil")
	}
	if now.Sub(c.touched) > time.Minute {
		s.mu.Lock()
		c.touched = now
		s.mu.Unlock()
		go s.repo.TouchKey(context.WithoutCancel(ctx), c.key.ID)
	}
	p := *c.principal
	return &p, nil
}

// DisplayName üye işyerinin görünen adını verir (ödeme sayfası için; 5 dk önbellekli).
func (s *Service) DisplayName(ctx context.Context, id string) string {
	s.mu.RLock()
	n, ok := s.names[id]
	s.mu.RUnlock()
	if ok && time.Now().Before(n.expires) {
		return n.name
	}
	name := "İşyeri"
	if m, err := s.repo.Get(ctx, id); err == nil {
		name = firstNonEmpty(m.Name, m.LegalName, name)
	}
	s.mu.Lock()
	if s.names == nil {
		s.names = map[string]nameEntry{}
	}
	s.names[id] = nameEntry{name: name, expires: time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	return name
}

type nameEntry struct {
	name    string
	expires time.Time
}

// ---- Profil ve yönetim ----

func (s *Service) Get(ctx context.Context, id string) (*Merchant, error) {
	m, err := s.repo.Get(ctx, id)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Üye işyeri bulunamadı")
	}
	return m, err
}

func (s *Service) UpdateProfile(ctx context.Context, id string, p ProfileUpdate) (*Merchant, error) {
	v := httpx.NewValidation()
	if p.Name != nil {
		v.Check(strings.TrimSpace(*p.Name) != "", "name", "boş olamaz")
	}
	if p.TaxNumber != nil && *p.TaxNumber != "" {
		n := len(*p.TaxNumber)
		v.Check((n == 10 || n == 11) && digitsOnly(*p.TaxNumber), "taxNumber", "10 haneli vergi no veya 11 haneli TCKN olmalı")
	}
	if p.Email != nil && *p.Email != "" {
		v.Check(strings.Contains(*p.Email, "@"), "email", "geçersiz e-posta")
	}
	if p.Website != nil && *p.Website != "" {
		v.Check(strings.HasPrefix(*p.Website, "http://") || strings.HasPrefix(*p.Website, "https://"), "website", "http(s):// ile başlamalı")
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	m, err := s.repo.UpdateProfile(ctx, id, p)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Üye işyeri bulunamadı")
	}
	return m, err
}

func digitsOnly(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (s *Service) SetStatus(ctx context.Context, id string, status Status, liveEnabled bool) (*Merchant, error) {
	if status != StatusPending && status != StatusActive && status != StatusSuspended {
		return nil, httpx.Unprocessable(map[string]string{"status": "pending, active veya suspended olmalı"})
	}
	if liveEnabled && status != StatusActive {
		return nil, httpx.Unprocessable(map[string]string{"liveEnabled": "canlı mod yalnızca aktif hesaplarda açılabilir"})
	}
	m, err := s.repo.SetStatus(ctx, id, status, liveEnabled)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Üye işyeri bulunamadı")
	}
	if err == nil {
		s.mu.Lock() // durum değişince anahtar önbelleğini temizle
		s.keyCache = map[string]*cachedKey{}
		s.mu.Unlock()
	}
	return m, err
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]Merchant, int, error) {
	return s.repo.List(ctx, f)
}

// Settings üye işyeri ayarları (webhook varsayılanları, dönüş adresleri vb.).
func (s *Service) Settings(ctx context.Context, id string) (map[string]any, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.Settings == nil {
		return map[string]any{}, nil
	}
	return m.Settings, nil
}

// settingsKeys panelden değiştirilebilecek bilinen ayar anahtarlarıdır (rastgele veri saklanmasın).
var settingsKeys = map[string]func(v any) error{
	"installmentFeePassthrough": func(v any) error {
		if _, ok := v.(bool); !ok {
			return httpx.Unprocessable(map[string]string{"installmentFeePassthrough": "true veya false olmalı"})
		}
		return nil
	},
}

// UpdateSettings verilen anahtarları mevcut ayarlarla birleştirir (kısmi güncelleme).
func (s *Service) UpdateSettings(ctx context.Context, id string, patch map[string]any) (*Merchant, error) {
	for k, v := range patch {
		validate, ok := settingsKeys[k]
		if !ok {
			return nil, httpx.Unprocessable(map[string]string{k: "bilinmeyen ayar"})
		}
		if err := validate(v); err != nil {
			return nil, err
		}
	}
	m, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	merged := map[string]any{}
	for k, v := range m.Settings {
		merged[k] = v
	}
	for k, v := range patch {
		merged[k] = v
	}
	if err := s.repo.UpdateSettings(ctx, id, merged); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// InstallmentFeePassthrough checkout.MerchantNames uygular.
func (s *Service) InstallmentFeePassthrough(ctx context.Context, id string) bool {
	m, err := s.Get(ctx, id)
	if err != nil {
		return false
	}
	return m.InstallmentFeePassthrough()
}

var ErrNotFound = errors.New("üye işyeri bulunamadı")
