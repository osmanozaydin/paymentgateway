package accounts

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

// Service hesap CRUD'u, kimlik bilgisi doğrulama/şifreleme, komisyon matrisi ve çalışma-zamanı önbelleğini yönetir.
type Service struct {
	db     *dbx.DB
	repo   *Repo
	secret *cryptox.SecretBox

	mu    sync.RWMutex
	cache map[string]*cacheEntry // "merchantID|env"
	ttl   time.Duration
}

type cacheEntry struct {
	list    []*Runtime
	expires time.Time
}

func NewService(db *dbx.DB, secret *cryptox.SecretBox) *Service {
	return &Service{db: db, repo: NewRepo(db), secret: secret, cache: map[string]*cacheEntry{}, ttl: 15 * time.Second}
}

// ---------- Çalışma-zamanı görünümü (ödeme hattı) ----------

type rateKey struct {
	cardType, origin string
	installment      int
}

// Runtime ödeme hattında kullanılan, şifresi çözülmüş hesap görünümüdür. Bellekten dışarı çıkmaz (loglanmaz).
type Runtime struct {
	Account Account
	Def     vpos.Definition
	Creds   vpos.Credentials
	rates   map[rateKey]Rate
}

// NewRuntime hesap, sağlayıcı tanımı, kimlik bilgileri ve komisyon satırlarından çalışma-zamanı görünümü kurar.
func NewRuntime(a Account, def vpos.Definition, creds vpos.Credentials, rates []Rate) *Runtime {
	rt := &Runtime{Account: a, Def: def, Creds: creds, rates: map[rateKey]Rate{}}
	for _, r := range rates {
		rt.rates[rateKey{r.CardType, r.Origin, r.Installment}] = r
	}
	return rt
}

func (rt *Runtime) ID() string { return rt.Account.ID }

// HasRates hesabın komisyon tablosu tanımlı mı (tanımlıysa taksit/kart türü uygunluğu tabloya göre belirlenir).
func (rt *Runtime) HasRates() bool { return len(rt.rates) > 0 }

// Rate kart türü × köken × taksit için komisyon satırını verir. prepaid için debit satırına düşülür.
func (rt *Runtime) Rate(cardType, origin string, installment int) (Rate, bool) {
	if r, ok := rt.rates[rateKey{cardType, origin, installment}]; ok {
		return r, true
	}
	if cardType == "prepaid" {
		r, ok := rt.rates[rateKey{"debit", origin, installment}]
		return r, ok
	}
	return Rate{}, false
}

// Commission tutar için komisyon (kuruş) hesaplar: yuvarlama = en yakın kuruş.
func Commission(amount int64, r Rate) int64 {
	return int64(math.Round(float64(amount)*r.Rate/100)) + r.FixedFee
}

// Eligibility bir ödemenin bu hesaba uygunluğunu belirleyen girdilerdir.
type Eligibility struct {
	Currency    string
	Amount      int64
	Secure      bool
	CardType    string
	Origin      string
	Installment int
	Capability  vpos.Capability
	// IgnoreSecure: ödeme olmayan işlemlerde (puan sorgulama vb.) 3D politikası denetlenmez.
	IgnoreSecure bool
}

// Eligible hesabın bu ödeme için kullanılabilir olup olmadığını ve nedenini döndürür.
func (rt *Runtime) Eligible(e Eligibility) (bool, string) {
	a := rt.Account
	// Sigorta (ilk 8 / son 4) tahsilatında 3D Secure yoktur; hesabın 3D politikası bu yönteme uygulanmaz.
	// Cüzdan ödemesi (Google Pay / Apple Pay) cihazda doğrulanır; hesabın 3D politikası bu yönteme de uygulanmaz.
	if e.Capability == vpos.CapInsuranceSale || e.Capability == vpos.CapWallet {
		e.IgnoreSecure = true
	}
	switch {
	case a.Status != "active":
		return false, "hesap pasif"
	case !slices.Contains(a.Currencies, e.Currency):
		return false, "para birimi desteklenmiyor"
	case e.Amount < a.MinAmount:
		return false, "tutar alt limitin altında"
	case a.MaxAmount != nil && e.Amount > *a.MaxAmount:
		return false, "tutar üst limitin üstünde"
	case e.Installment > rt.Def.MaxInstallment:
		return false, "taksit sağlayıcı limitini aşıyor"
	case !e.IgnoreSecure && e.Secure && a.SecureMode == "off":
		return false, "3D Secure bu hesapta kapalı"
	case !e.IgnoreSecure && !e.Secure && a.SecureMode == "required":
		return false, "bu hesap yalnızca 3D Secure kabul eder"
	}
	if e.Capability != "" && !rt.Def.Has(e.Capability) {
		return false, "sağlayıcı bu işlemi desteklemiyor"
	}
	if rt.HasRates() {
		if _, ok := rt.Rate(e.CardType, e.Origin, e.Installment); !ok {
			return false, "bu kart türü/taksit için komisyon tanımlı değil"
		}
	}
	return true, ""
}

func cacheKey(merchantID, env string) string { return merchantID + "|" + env }

// Runtime bir üye işyerinin belirli ortamdaki (test/live) aktif hesaplarını döndürür. 15 sn önbellek; yazma anında geçersiz kılınır.
func (s *Service) Runtime(ctx context.Context, merchantID, env string) ([]*Runtime, error) {
	key := cacheKey(merchantID, env)
	s.mu.RLock()
	e, ok := s.cache[key]
	s.mu.RUnlock()
	if ok && time.Now().Before(e.expires) {
		return e.list, nil
	}
	accs, err := s.repo.List(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	rates, err := s.repo.RatesForMerchant(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	var out []*Runtime
	for _, a := range accs {
		if a.Environment != env || a.Status != "active" {
			continue
		}
		p, ok := vpos.Lookup(a.ProviderCode)
		if !ok {
			continue // sağlayıcı kaldırılmışsa atla
		}
		plain, err := s.secret.Open(a.CredentialsEnc, a.ID)
		if err != nil {
			return nil, fmt.Errorf("hesap %s kimlik bilgileri çözülemedi: %w", a.ID, err)
		}
		var creds map[string]string
		if err := json.Unmarshal(plain, &creds); err != nil {
			return nil, err
		}
		rt := &Runtime{Account: a, Def: p.Definition(), Creds: creds, rates: map[rateKey]Rate{}}
		for _, r := range rates[a.ID] {
			rt.rates[rateKey{r.CardType, r.Origin, r.Installment}] = r
		}
		out = append(out, rt)
	}
	s.mu.Lock()
	s.cache[key] = &cacheEntry{list: out, expires: time.Now().Add(s.ttl)}
	s.mu.Unlock()
	return out, nil
}

// RuntimeByID tek hesabı (ortamdan bağımsız) getirir; iade/iptal gibi sonraki işlemler için.
func (s *Service) RuntimeByID(ctx context.Context, merchantID, accountID string) (*Runtime, error) {
	for _, env := range []string{"test", "live"} {
		list, err := s.Runtime(ctx, merchantID, env)
		if err != nil {
			return nil, err
		}
		for _, rt := range list {
			if rt.Account.ID == accountID {
				return rt, nil
			}
		}
	}
	// Pasif hesaplar Runtime'da yok; sonraki işlemler için doğrudan yükle.
	a, err := s.repo.Get(ctx, merchantID, accountID)
	if err != nil {
		return nil, err
	}
	p, ok := vpos.Lookup(a.ProviderCode)
	if !ok {
		return nil, fmt.Errorf("sağlayıcı bulunamadı: %s", a.ProviderCode)
	}
	plain, err := s.secret.Open(a.CredentialsEnc, a.ID)
	if err != nil {
		return nil, err
	}
	var creds map[string]string
	if err := json.Unmarshal(plain, &creds); err != nil {
		return nil, err
	}
	return &Runtime{Account: *a, Def: p.Definition(), Creds: creds, rates: map[rateKey]Rate{}}, nil
}

// Invalidate üye işyeri önbelleğini temizler.
func (s *Service) Invalidate(merchantID string) {
	s.mu.Lock()
	delete(s.cache, cacheKey(merchantID, "test"))
	delete(s.cache, cacheKey(merchantID, "live"))
	s.mu.Unlock()
}

// ---------- CRUD ----------

func (s *Service) view(a Account, creds map[string]string, rateCount int) View {
	v := View{Account: a, Credentials: map[string]string{}, RateCount: rateCount}
	if p, ok := vpos.Lookup(a.ProviderCode); ok {
		def := p.Definition()
		v.ProviderName, v.Group, v.Capabilities = def.Name, def.Group, def.Capabilities
		for _, f := range def.CredentialFields {
			val := creds[f.Key]
			if f.Secret && val != "" {
				val = SecretMask
			}
			v.Credentials[f.Key] = val
		}
	}
	return v
}

func (s *Service) decrypt(a *Account) (map[string]string, error) {
	plain, err := s.secret.Open(a.CredentialsEnc, a.ID)
	if err != nil {
		return nil, err
	}
	var creds map[string]string
	return creds, json.Unmarshal(plain, &creds)
}

func (s *Service) List(ctx context.Context, merchantID string) ([]View, error) {
	accs, err := s.repo.List(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	counts, err := s.repo.RateCounts(ctx, merchantID)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(accs))
	for i := range accs {
		creds, err := s.decrypt(&accs[i])
		if err != nil {
			return nil, err
		}
		out = append(out, s.view(accs[i], creds, counts[accs[i].ID]))
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, merchantID, id string) (*View, error) {
	a, err := s.repo.Get(ctx, merchantID, id)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Hesap bulunamadı")
	}
	if err != nil {
		return nil, err
	}
	creds, err := s.decrypt(a)
	if err != nil {
		return nil, err
	}
	rates, err := s.repo.Rates(ctx, id)
	if err != nil {
		return nil, err
	}
	v := s.view(*a, creds, len(rates))
	return &v, nil
}

// validateCredentials sağlayıcı tanımına göre kimlik bilgilerini doğrular; existing verilirse maskeli/boş sır alanları korunur.
func validateCredentials(def vpos.Definition, in, existing map[string]string) (map[string]string, error) {
	out := map[string]string{}
	fields := map[string]vpos.CredentialField{}
	for _, f := range def.CredentialFields {
		fields[f.Key] = f
	}
	verr := map[string]string{}
	for k := range in {
		if _, ok := fields[k]; !ok {
			verr["credentials."+k] = "bu sağlayıcı için tanımlı olmayan alan"
		}
	}
	for _, f := range def.CredentialFields {
		val := strings.TrimSpace(in[f.Key])
		if existing != nil && f.Secret && (val == "" || val == SecretMask) {
			val = existing[f.Key]
		} else if existing != nil {
			if _, sent := in[f.Key]; !sent {
				val = existing[f.Key]
			}
		}
		if val == "" && f.Default != "" && !f.Required {
			val = f.Default
		}
		if f.Required && val == "" {
			verr["credentials."+f.Key] = f.Label + " zorunlu"
			continue
		}
		if f.Type == "select" && val != "" {
			okOpt := false
			for _, o := range f.Options {
				if o.Value == val {
					okOpt = true
				}
			}
			if !okOpt {
				verr["credentials."+f.Key] = "geçersiz seçenek"
				continue
			}
		}
		if val != "" {
			out[f.Key] = val
		}
	}
	if len(verr) > 0 {
		return nil, httpx.Unprocessable(verr)
	}
	return out, nil
}

func (s *Service) Create(ctx context.Context, merchantID string, in CreateInput) (*View, error) {
	p, ok := vpos.Lookup(in.ProviderCode)
	if !ok {
		return nil, httpx.Unprocessable(map[string]string{"providerCode": "bilinmeyen sağlayıcı"})
	}
	def := p.Definition()
	v := httpx.NewValidation()
	in.Name = strings.TrimSpace(in.Name)
	v.Required("name", in.Name)
	v.Check(in.Environment == "test" || in.Environment == "live", "environment", "test veya live olmalı")
	if in.SecureMode == "" {
		in.SecureMode = "required"
	}
	v.Check(slices.Contains([]string{"required", "optional", "off"}, in.SecureMode), "secureMode", "required, optional veya off olmalı")
	if in.Status == "" {
		in.Status = "active"
	}
	v.Check(in.Status == "active" || in.Status == "disabled", "status", "active veya disabled olmalı")
	curr := normalizeCurrencies(in.Currencies, def)
	v.Check(len(curr) > 0, "currencies", "en az bir desteklenen para birimi seçin")
	if err := v.Err(); err != nil {
		return nil, err
	}
	creds, err := validateCredentials(def, in.Credentials, nil)
	if err != nil {
		return nil, err
	}
	id := idgen.New("acc")
	plain, _ := json.Marshal(creds)
	enc, err := s.secret.Seal(plain, id)
	if err != nil {
		return nil, err
	}
	a := Account{ID: id, MerchantID: merchantID, ProviderCode: in.ProviderCode, Name: in.Name, Environment: in.Environment, CredentialsEnc: enc,
		Status: in.Status, Priority: intOr(in.Priority, 100), Weight: intOr(in.Weight, 1), Currencies: curr, MinAmount: int64Or(in.MinAmount, 0),
		MaxAmount: in.MaxAmount, SecureMode: in.SecureMode}
	saved, err := s.repo.Insert(ctx, a)
	if err != nil {
		if _, dup := dbx.IsUniqueViolation(err); dup {
			return nil, httpx.Conflict("duplicate_name", "Bu isimde bir hesap zaten var")
		}
		return nil, err
	}
	s.Invalidate(merchantID)
	vw := s.view(*saved, creds, 0)
	return &vw, nil
}

func (s *Service) Update(ctx context.Context, merchantID, id string, in UpdateInput) (*View, error) {
	a, err := s.repo.Get(ctx, merchantID, id)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Hesap bulunamadı")
	}
	if err != nil {
		return nil, err
	}
	p, ok := vpos.Lookup(a.ProviderCode)
	if !ok {
		return nil, httpx.Internal(fmt.Errorf("sağlayıcı yok: %s", a.ProviderCode))
	}
	def := p.Definition()
	existing, err := s.decrypt(a)
	if err != nil {
		return nil, err
	}
	if in.Credentials != nil {
		creds, err := validateCredentials(def, in.Credentials, existing)
		if err != nil {
			return nil, err
		}
		plain, _ := json.Marshal(creds)
		if a.CredentialsEnc, err = s.secret.Seal(plain, a.ID); err != nil {
			return nil, err
		}
		existing = creds
	}
	v := httpx.NewValidation()
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		v.Required("name", n)
		a.Name = n
	}
	if in.Priority != nil {
		a.Priority = *in.Priority
	}
	if in.Weight != nil {
		v.Check(*in.Weight >= 0, "weight", "negatif olamaz")
		a.Weight = *in.Weight
	}
	if in.Currencies != nil {
		curr := normalizeCurrencies(in.Currencies, def)
		v.Check(len(curr) > 0, "currencies", "en az bir desteklenen para birimi seçin")
		a.Currencies = curr
	}
	if in.MinAmount != nil {
		a.MinAmount = *in.MinAmount
	}
	if in.ClearMax {
		a.MaxAmount = nil
	} else if in.MaxAmount != nil {
		a.MaxAmount = in.MaxAmount
	}
	if in.SecureMode != nil {
		v.Check(slices.Contains([]string{"required", "optional", "off"}, *in.SecureMode), "secureMode", "required, optional veya off olmalı")
		a.SecureMode = *in.SecureMode
	}
	if in.Status != nil {
		v.Check(*in.Status == "active" || *in.Status == "disabled", "status", "active veya disabled olmalı")
		a.Status = *in.Status
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	saved, err := s.repo.Update(ctx, *a)
	if err != nil {
		if _, dup := dbx.IsUniqueViolation(err); dup {
			return nil, httpx.Conflict("duplicate_name", "Bu isimde bir hesap zaten var")
		}
		return nil, err
	}
	s.Invalidate(merchantID)
	n, _ := s.repo.Rates(ctx, id)
	vw := s.view(*saved, existing, len(n))
	return &vw, nil
}

func (s *Service) Delete(ctx context.Context, merchantID, id string) error {
	ok, err := s.repo.Delete(ctx, merchantID, id)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound("Hesap bulunamadı")
	}
	s.Invalidate(merchantID)
	return nil
}

func normalizeCurrencies(in []string, def vpos.Definition) []string {
	if len(in) == 0 {
		in = []string{"TRY"}
	}
	var out []string
	for _, c := range in {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" || slices.Contains(out, c) {
			continue
		}
		for _, dc := range def.Currencies {
			if string(dc) == c {
				out = append(out, c)
			}
		}
	}
	return out
}

func intOr(p *int, d int) int {
	if p == nil {
		return d
	}
	return *p
}
func int64Or(p *int64, d int64) int64 {
	if p == nil {
		return d
	}
	return *p
}

// ---------- Komisyon matrisi ----------

func (s *Service) Rates(ctx context.Context, merchantID, id string) ([]Rate, error) {
	if _, err := s.Get(ctx, merchantID, id); err != nil {
		return nil, err
	}
	return s.repo.Rates(ctx, id)
}

// ReplaceRates komisyon matrisini doğrular ve bütünüyle değiştirir.
func (s *Service) ReplaceRates(ctx context.Context, merchantID, id string, rates []Rate) ([]Rate, error) {
	v, err := s.Get(ctx, merchantID, id)
	if err != nil {
		return nil, err
	}
	p, _ := vpos.Lookup(v.ProviderCode)
	maxInst := 12
	if p != nil {
		maxInst = p.Definition().MaxInstallment
	}
	verr := map[string]string{}
	seen := map[rateKey]bool{}
	for i, r := range rates {
		f := fmt.Sprintf("rates[%d]", i)
		switch {
		case !slices.Contains([]string{"credit", "debit", "prepaid"}, r.CardType):
			verr[f+".cardType"] = "credit, debit veya prepaid olmalı"
		case !slices.Contains([]string{"domestic", "foreign"}, r.Origin):
			verr[f+".origin"] = "domestic veya foreign olmalı"
		case r.Installment < 1 || r.Installment > maxInst:
			verr[f+".installment"] = fmt.Sprintf("1-%d aralığında olmalı", maxInst)
		case r.Rate < 0 || r.Rate > 100 || math.IsNaN(r.Rate):
			verr[f+".rate"] = "0-100 aralığında olmalı"
		case r.FixedFee < 0:
			verr[f+".fixedFee"] = "negatif olamaz"
		case r.PayoutDays < 0 || r.PayoutDays > 365:
			verr[f+".payoutDays"] = "0-365 aralığında olmalı"
		default:
			k := rateKey{r.CardType, r.Origin, r.Installment}
			if seen[k] {
				verr[f] = "aynı kart türü/köken/taksit tekrar tanımlanmış"
			}
			seen[k] = true
		}
	}
	if len(verr) > 0 {
		return nil, httpx.Unprocessable(verr)
	}
	err = s.db.InTx(ctx, func(tx pgx.Tx) error { return NewRepo(tx).ReplaceRates(ctx, id, rates) })
	if err != nil {
		return nil, err
	}
	s.Invalidate(merchantID)
	return s.repo.Rates(ctx, id)
}

// ---------- Bağlantı doğrulama ----------

// VerifyResult kimlik bilgisi doğrulama sonucu.
type VerifyResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// Verify hesabın kimlik bilgilerini sağlayıcıya gerçek bir sorgu göndererek sınar (var olmayan bir siparişi sorgular).
// Kimlik/yapılandırma hatası veya erişim hatası dönmezse başarılı sayılır.
func (s *Service) Verify(ctx context.Context, merchantID, id string) (*VerifyResult, error) {
	rt, err := s.RuntimeByID(ctx, merchantID, id)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Hesap bulunamadı")
	}
	if err != nil {
		return nil, err
	}
	p, _ := vpos.Lookup(rt.Account.ProviderCode)
	searcher, ok := p.(vpos.Searcher)
	var res VerifyResult
	if !ok {
		res = VerifyResult{OK: false, Message: "Bu sağlayıcı için otomatik doğrulama yapılamıyor; küçük tutarlı gerçek bir işlemle test edin."}
	} else {
		tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		sr := searcher.Search(tctx, &vpos.Env{ProviderCode: rt.Account.ProviderCode, Creds: rt.Creds, Environment: vpos.Environment(rt.Account.Environment)},
			&vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: "PGVERIFY" + vpos.RandomAlnum(10), Currency: vpos.TRY, Refs: map[string]string{}}})
		switch sr.ErrorKind {
		case vpos.ErrConfig:
			res = VerifyResult{OK: false, Message: "Kimlik bilgileri reddedildi: " + sr.Message}
		case vpos.ErrTechnical:
			res = VerifyResult{OK: false, Message: "Sağlayıcıya ulaşılamadı: " + sr.Message}
		case vpos.ErrUnsupported:
			res = VerifyResult{OK: false, Message: "Bu sağlayıcı için otomatik doğrulama yapılamıyor."}
		default:
			res = VerifyResult{OK: true, Message: "Sağlayıcıya ulaşıldı; kimlik doğrulama hatası dönmedi."}
		}
	}
	_ = s.repo.SetVerify(ctx, id, res.OK, res.Message)
	s.Invalidate(merchantID)
	return &res, nil
}
