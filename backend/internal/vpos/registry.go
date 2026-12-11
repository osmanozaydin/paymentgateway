package vpos

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	regMu    sync.RWMutex
	registry = map[string]Provider{}
)

// Register bir sağlayıcıyı kayıt defterine ekler. Sağlayıcı paketleri bunu init() içinde çağırır.
// Aynı kod iki kez kaydedilirse panic eder (programlama hatası).
func Register(p Provider) {
	def := p.Definition()
	if def.Code == "" {
		panic("vpos: boş sağlayıcı kodu")
	}
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := registry[def.Code]; dup {
		panic(fmt.Sprintf("vpos: %q sağlayıcısı iki kez kaydedildi", def.Code))
	}
	registry[def.Code] = p
}

// Lookup kodu verilen sağlayıcıyı döndürür.
func Lookup(code string) (Provider, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	p, ok := registry[code]
	return p, ok
}

var egressIP = ""

// SetEgressIP sağlayıcılara giden isteklerin çıkış IP adresini ayarlar. Bankaların IP tanımı isteyen notlarındaki
// {egressIP} yer tutucusu bununla doldurulur (boşsa "sunucunuzun çıkış IP" ifadesi kullanılır).
func SetEgressIP(ip string) { egressIP = strings.TrimSpace(ip) }

func withEgress(d Definition) Definition {
	if len(d.Notes) == 0 {
		return d
	}
	ip := egressIP
	if ip == "" {
		ip = "sunucunuzun çıkış IP"
	}
	notes := make([]string, len(d.Notes))
	for i, n := range d.Notes {
		notes[i] = strings.ReplaceAll(n, "{egressIP}", ip)
	}
	d.Notes = notes
	return d
}

// Definitions tüm sağlayıcı tanımlarını (grup, ad sırasıyla) döndürür.
func Definitions() []Definition {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]Definition, 0, len(registry))
	for _, p := range registry {
		out = append(out, withEgress(p.Definition()))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return groupOrder(out[i].Group) < groupOrder(out[j].Group)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func groupOrder(g ProviderGroup) int {
	switch g {
	case GroupBank:
		return 0
	case GroupParticipation:
		return 1
	case GroupIntl:
		return 3
	default:
		return 2
	}
}

// ImplementedCapabilities, sağlayıcının Go arayüzleri üzerinden fiilen uyguladığı yetenekleri çıkarır.
// Definition.Capabilities ile tutarlılık testinde kullanılır.
func ImplementedCapabilities(p Provider) map[Capability]bool {
	caps := map[Capability]bool{}
	_, seller := p.(Seller)
	_, tds := p.(ThreeDSer)
	_, post := p.(PostAuthorizer)
	_, cancel := p.(Canceller)
	_, refund := p.(Refunder)
	_, search := p.(Searcher)
	_, points := p.(PointsInquirer)
	_, wallet := p.(WalletConfigurer)
	caps[CapSale] = seller
	caps[CapPreauth] = seller
	caps[CapSale3D] = tds
	caps[CapPreauth3D] = tds
	caps[CapPostauth] = post
	caps[CapCancel] = cancel
	caps[CapRefund] = refund
	caps[CapSearch] = search
	caps[CapPointsInquiry] = points
	// puan satış/iade: ilgili temel arayüzün alt yeteneği
	caps[CapPointsSale] = seller || tds
	caps[CapPointsRefund] = refund
	caps[CapInsuranceSale] = seller
	caps[CapWallet] = tds && wallet
	return caps
}

// ValidateRegistry her sağlayıcı için "bildirilen yetenek ⊆ uygulanan arayüz" kuralını denetler.
func ValidateRegistry() []error {
	var errs []error
	regMu.RLock()
	defer regMu.RUnlock()
	for code, p := range registry {
		impl := ImplementedCapabilities(p)
		def := p.Definition()
		for _, c := range def.Capabilities {
			if !impl[c] {
				errs = append(errs, fmt.Errorf("%s: %q yeteneği bildirilmiş ama ilgili arayüz uygulanmamış", code, c))
			}
		}
		if len(def.CredentialFields) == 0 {
			errs = append(errs, fmt.Errorf("%s: kimlik bilgisi alanı tanımlı değil", code))
		}
		if def.MaxInstallment < 1 {
			errs = append(errs, fmt.Errorf("%s: MaxInstallment geçersiz", code))
		}
	}
	return errs
}
