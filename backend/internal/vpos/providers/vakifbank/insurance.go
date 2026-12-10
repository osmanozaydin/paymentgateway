package vakifbank

// Sigorta sektörü tahsilatı (Sigorta İlk 8 / Son 4 + TCKN / VKN / YKN Entegrasyon Rehberi v1.0):
// kartın tamamı, son kullanma tarihi ve CVV2 gönderilmez; kartın ilk 8 ve son 4 hanesi ile kart sahibinin
// TCKN / VKN / YKN'si kullanılır. Satış x-www-form-urlencoded olarak virtualPos/transaction/insurance'a,
// iptal / iade standart Vposreq'e, sorgu Search servisine gider. Ana bayi, alt bayi adına işlem geçirebilir
// (MerchantType=2 + HostSubMerchantId); iptal ve iadede aynı bayi ilişkisi korunur.

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"paymentgateway/internal/vpos"
)

// InsuranceAdapter VakıfBank sigorta (ilk 8 / son 4 + kimlik) bağdaştırıcısıdır.
type InsuranceAdapter struct{ std Adapter }

func init() { vpos.Register(&InsuranceAdapter{}) }

const (
	insuranceTest = "https://inbound.apigatewaytest.vakifbank.com.tr:8443/virtualPos/transaction/insurance"
	insuranceLive = "https://apigw.vakifbank.com.tr:8443/virtualPos/transaction/insurance"
)

func (a *InsuranceAdapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "vakifbank-sigorta", Name: "Vakıfbank (Sigorta: ilk 8 / son 4)", Group: vpos.GroupBank, Family: "vakifbank-insurance", IssuerKey: "vakifbank",
		Description: "Sigorta sektörü için kartın ilk 8 / son 4 hanesi ve kart sahibinin TCKN / VKN / YKN'si ile tahsilat",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantId", Label: "Üye İşyeri No", Required: true, Placeholder: "000000000007955", Help: "Ana bayi adına işlemde ana bayinin üye işyeri numarası."},
			{Key: "terminalId", Label: "POS (Terminal) No", Required: true, Placeholder: "VP000123", Help: "Alt bayi adına işlemde alt bayinin terminal numarası."},
			{Key: "password", Label: "API Şifresi", Secret: true, Required: true, Type: "password",
				Help: "Sanal POS paneli → Üye İşyeri İşlemleri → Üye İşyeri Yetkileri → Şifre."},
			{Key: "hostSubMerchantId", Label: "Alt bayi üye işyeri no (opsiyonel)", Placeholder: "000100000012854",
				Help: "Yalnızca ana bayi, alt bayi adına tahsilat yapıyorsa doldurun (MerchantType=2 ile gönderilir)."},
			{Key: "insuranceUrl", Label: "Özel satış URL (opsiyonel)"},
			{Key: "apiUrl", Label: "Özel iptal/iade URL (opsiyonel)"},
			{Key: "searchUrl", Label: "Özel sorgu URL (opsiyonel)"},
		},
		Capabilities: []vpos.Capability{vpos.CapInsuranceSale, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Bu yöntem için üye işyerine banka tarafından 'ilk 8 – son 4' ve 'TCKN/VKN ile işlem' yetkisi tanımlanmalıdır (hata 6400 / 9138).",
			"Ödeme isteğinde card yerine insurance { cardFirst8, cardLast4, identityNumber } gönderilir; işlem 3D'siz ve yalnızca TL'dir.",
			"İptal aynı gün, iade sonraki günlerde tam ya da kısmi yapılır.",
			"VakıfBank, API isteklerini yalnızca tanımlı sunucu IP'lerinden kabul eder (hata 6011): {egressIP} adresini tanımlatın.",
		},
		DocsURL:        "https://www.vakifbank.com.tr/tr/ticari/kobilere-ozel/posuye-is-yeri-hizmetleri/pos-destek/sanal-pos-kilavuzlari",
		MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY}, Color: "#f6a800",
	}
}

var insuranceCodes = map[string]bool{"1082": true, "6400": true, "9134": true, "9138": true, "9141": true, "9143": true, "9145": true,
	"9149": true, "9151": true, "9153": true, "9155": true, "9157": true}

func digitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Sale kartın ilk 8 / son 4 hanesi ve kimlik numarasıyla satış yapar (Rehber §6).
func (a *InsuranceAdapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	pc := req.PartialCard
	switch {
	case pc == nil:
		return vpos.FromError(&vpos.ConfigError{Msg: "Sigorta tahsilatı için insurance { cardFirst8, cardLast4, identityNumber } gönderilmelidir"})
	case len(pc.First8) != 8 || !digitsOnly(pc.First8) || len(pc.Last4) != 4 || !digitsOnly(pc.Last4):
		return vpos.FromError(&vpos.ConfigError{Msg: "Kartın ilk 8 ve son 4 hanesi rakam olmalıdır"})
	case !digitsOnly(pc.IdentityNo) || (len(pc.IdentityNo) != 10 && len(pc.IdentityNo) != 11):
		return vpos.FromError(&vpos.ConfigError{Msg: "Kimlik numarası VKN için 10, TCKN/YKN için 11 haneli olmalıdır"})
	case req.Currency != vpos.TRY:
		return vpos.FromError(&vpos.ConfigError{Msg: "Sigorta tahsilatı yalnızca TL ile yapılır"})
	case req.IsPreauth() || req.Points != nil:
		return vpos.FromError(&vpos.ConfigError{Msg: "Sigorta tahsilatında ön provizyon ve puan kullanılamaz"})
	case req.Installment < 1 || req.Installment > 12:
		return vpos.FromError(&vpos.ConfigError{Msg: "Geçersiz taksit sayısı"})
	}
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	f := url.Values{}
	f.Set("MerchantId", ac.mid)
	f.Set("TerminalNo", ac.tid)
	f.Set("Password", ac.pass)
	f.Set("TransactionType", "Sale")
	f.Set("TransactionId", req.OrderID)
	f.Set("OrderId", req.OrderID)
	f.Set("InquiryValue", pc.IdentityNo)
	f.Set("CurrencyAmount", vpos.Decimal(req.Amount))
	f.Set("CurrencyCode", "949")
	f.Set("CardNoFirst", pc.First8)
	f.Set("CardNoLast", pc.Last4)
	f.Set("ClientIp", ip(req.Customer.IP))
	f.Set("TransactionDeviceSource", "0")
	if req.Installment > 1 { // peşin satışta gönderilmez (Rehber §5)
		f.Set("NumberOfInstallments", fmt.Sprint(req.Installment))
	}
	if sub := strings.TrimSpace(env.Creds.Opt("hostSubMerchantId", "")); sub != "" {
		f.Set("MerchantType", "2")
		f.Set("HostSubMerchantId", sub)
	}
	ep := insuranceLive
	if env.Environment == vpos.EnvTest {
		ep = insuranceTest
	}
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: env.Creds.Opt("insuranceUrl", ep), Body: []byte(f.Encode()),
		Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Accept": "application/json"}})
	if err != nil {
		return vpos.FromError(err)
	}
	m, perr := parseAny(res.Body)
	if perr != nil {
		if res.Status >= 500 {
			return vpos.FromError(fmt.Errorf("VakıfBank HTTP %d", res.Status))
		}
		return vpos.FromError(perr)
	}
	out := mapResp(m, req.Installment, req.OrderID)
	if !out.Approved() && insuranceCodes[out.Code] {
		out.ErrorKind = vpos.ErrConfig
	}
	return out
}

// parseAny yanıtı JSON (rehberdeki örnekler) ya da XML (standart API) olarak çözer.
func parseAny(b string) (map[string]any, error) {
	t := strings.TrimSpace(b)
	if strings.HasPrefix(t, "{") {
		m, err := vpos.ParseJSON(b)
		if err != nil {
			return nil, err
		}
		return jsonStrings(m), nil
	}
	m, _, err := vpos.ParseXML(b)
	return m, err
}

// jsonStrings sayıları metne çevirir (mapResp vpos.Get ile metin okur).
func jsonStrings(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch t := v.(type) {
		case map[string]any:
			out[k] = jsonStrings(t)
		case float64:
			out[k] = strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", t), "0"), ".")
		case nil:
			out[k] = ""
		default:
			out[k] = fmt.Sprint(t)
		}
	}
	return out
}

// followUp iptal / iade: alt bayi adına yapılan satışta aynı bayi ilişkisiyle (MerchantType=2, HostSubMerchantId; TerminalNo yok) gönderilir (Rehber §7.3–7.4).
func (a *InsuranceAdapter) followUp(ctx context.Context, env *vpos.Env, kind string, fu vpos.FollowUp, amount int64) *vpos.TxResult {
	sub := strings.TrimSpace(env.Creds.Opt("hostSubMerchantId", ""))
	if sub == "" {
		return a.std.followUp(ctx, env, kind, fu, amount)
	}
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	f := vpos.Fields{vpos.F("MerchantId", ac.mid), vpos.F("Password", ac.pass), vpos.F("HostSubMerchantId", sub), vpos.F("TransactionType", kind), vpos.F("MerchantType", "2")}
	if amount > 0 {
		f = append(f, vpos.F("CurrencyAmount", vpos.Decimal(amount)))
	}
	f = append(f, vpos.F("ReferenceTransactionId", nz(fu.Refs["transactionId"], fu.OrderID)), vpos.F("ClientIp", ip(fu.CustomerIP)))
	m, err := post(ctx, env, endpointsOf(env).vpos, vpos.XML("VposRequest", f, ""))
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResp(m, 0, "")
	delete(res.Refs, "transactionId")
	return res
}

func (a *InsuranceAdapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Cancel", req.FollowUp, 0)
}

func (a *InsuranceAdapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Refund", req.FollowUp, req.Amount)
}

func (a *InsuranceAdapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	return a.std.Search(ctx, env, req)
}
