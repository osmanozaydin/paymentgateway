package vakifbank

// Güvenli Ortak Ödeme (Common Payment): kart bilgisi VakıfBank'ın barındırdığı güvenli ödeme sayfasında alınır ya da
// isteğe bağlı olarak token oluşturulurken iletilir; provizyonu banka kendi sayfasında tamamlar.
//
// Akış (Güvenli Ortak Ödeme Entegrasyon Rehberi v1.2):
//   1. commonPayment/CreateTokenCPY (JSON) → PaymentToken + CommonPaymentUrl
//   2. Müşteri CommonPaymentUrl?PTKN=<token> adresine yönlendirilir; 3D ve provizyon bankada yapılır.
//   3. Banka müşteriyi SuccessUrl / FailUrl'e döndürür. Dönüş tek başına sonuç değildir (§8.2, §12.2):
//      sonuç her zaman commonPayment/GetVposTransaction ile sunucudan sorgulanır ve tutar karşılaştırılır.
//   4. İptal / iade / sorgu standart API (Vposreq, Search) ile, aynı üye işyeri bilgileriyle yapılır.

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"paymentgateway/internal/vpos"
)

// CommonAdapter VakıfBank Güvenli Ortak Ödeme bağdaştırıcısıdır.
type CommonAdapter struct{ std Adapter }

func init() { vpos.Register(&CommonAdapter{}) }

func (a *CommonAdapter) ConfirmsAsync() bool { return true }

func (a *CommonAdapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "vakifbank-ortak", Name: "Vakıfbank (Ortak Ödeme)", Group: vpos.GroupBank, Family: "vakifbank-common", IssuerKey: "vakifbank",
		Description: "VakıfBank Güvenli Ortak Ödeme: 3D doğrulama ve provizyon bankanın güvenli ödeme sayfasında",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantId", Label: "Üye İşyeri No", Required: true, Placeholder: "000000000007955"},
			{Key: "terminalId", Label: "POS (Terminal) No", Required: true, Placeholder: "VP000123"},
			{Key: "password", Label: "API Şifresi", Secret: true, Required: true, Type: "password"},
			{Key: "cardOnBankPage", Label: "Kart bilgisi", Type: "select", Options: []vpos.FieldOption{{Value: "0", Label: "Token ile bankaya iletilsin"}, {Value: "1", Label: "Müşteri banka sayfasında girsin"}},
				Help: "1: kart numarası bankaya iletilmez, müşteri bankanın sayfasında yeniden girer. 0 (varsayılan): kart bilgisi token ile iletilir, müşteri yalnızca 3D şifresini girer."},
			{Key: "allowNotEnrolled", Label: "3D'ye kayıtlı olmayan kartlar", Type: "select", Options: []vpos.FieldOption{{Value: "0", Label: "Reddedilsin"}, {Value: "1", Label: "3D'siz kabul edilsin"}},
				Help: "1 için üye işyerinde Non Secure yetkisi tanımlı olmalıdır."},
			{Key: "commonUrl", Label: "Özel token URL (opsiyonel)"},
			{Key: "commonQueryUrl", Label: "Özel sonuç sorgu URL (opsiyonel)"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale3D, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Ortak Ödeme yetkisi şube üzerinden tanımlanır; standart API (Vposreq) yetkisi gerekmez.",
			"Yalnızca satış (Sale) desteklenir; ön provizyon ve puan harcaması bu yöntemle yapılamaz.",
			"Sonuç bankanın dönüş adresine değil, GetVposTransaction sorgusuna göre kesinleştirilir.",
			"VakıfBank, API isteklerini yalnızca tanımlı sunucu IP'lerinden kabul eder (hata 6011): {egressIP} adresini tanımlatın.",
		},
		DocsURL:      "https://www.vakifbank.com.tr/tr/ticari/kobilere-ozel/posuye-is-yeri-hizmetleri/pos-destek/sanal-pos-kilavuzlari",
		ThreeDModels: []string{"common_payment"}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#f6a800",
	}
}

type commonEP struct{ token, query string }

var (
	commonTest = commonEP{"https://inbound.apigatewaytest.vakifbank.com.tr:8443/commonPayment/CreateTokenCPY",
		"https://inbound.apigatewaytest.vakifbank.com.tr:8443/commonPayment/GetVposTransaction"}
	commonLive = commonEP{"https://inbound.apigateway.vakifbank.com.tr:8443/commonPayment/CreateTokenCPY",
		"https://inbound.apigateway.vakifbank.com.tr:8443/commonPayment/GetVposTransaction"}
)

func commonEndpoints(env *vpos.Env) commonEP {
	e := commonLive
	if env.Environment == vpos.EnvTest {
		e = commonTest
	}
	return commonEP{env.Creds.Opt("commonUrl", e.token), env.Creds.Opt("commonQueryUrl", e.query)}
}

func postJSON(ctx context.Context, env *vpos.Env, url string, body map[string]any) (map[string]any, error) {
	b, _ := json.Marshal(body)
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: url, Body: b, Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}})
	if err != nil {
		return nil, err
	}
	m, perr := vpos.ParseJSON(string(res.Body))
	if perr != nil {
		if res.Status >= 500 {
			return nil, fmt.Errorf("VakıfBank HTTP %d", res.Status)
		}
		return nil, perr
	}
	return m, nil
}

func (a *CommonAdapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if req.Points != nil || req.IsPreauth() {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "VakıfBank Ortak Ödeme yalnızca satış (Sale) destekler"})
	}
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	ac, err := load(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	cur, _ := strconv.Atoi(currencyCode[req.Currency])
	body := map[string]any{
		"MerchantNumber": ac.mid, "Password": ac.pass, "TerminalNumber": ac.tid,
		"OrderId": req.OrderID, "TransactionId": req.OrderID, "TransactionType": "Sale",
		"Amount": json.Number(vpos.Decimal(req.Amount)), "CurrencyCode": cur, "InstallmentCount": max(req.Installment, 1),
		"SecureType": 1, "AllowNotEnrolledCard": atoi01(env.Creds.Opt("allowNotEnrolled", "0")),
		"TransactionChannel": 1, "TransactionSource": 1, "RequestLanguage": lang(req.Lang),
		"ClientIp": ip(req.Customer.IP), "SuccessUrl": req.CallbackURL, "FailUrl": req.CallbackURL,
	}
	if req.Description != "" {
		body["OrderDescription"] = truncate(req.Description, 2000)
	}
	if req.Customer.Email != "" {
		body["CHEmailAddress"] = req.Customer.Email
	}
	if p := digits(req.Customer.Phone); len(p) >= 10 {
		if len(p) == 10 {
			p = "90" + p
		}
		body["CHPhoneNumber"] = p
	}
	if env.Creds.Opt("cardOnBankPage", "0") != "1" && req.Card.Number != "" {
		body["Pan"], body["ExpireMonth"], body["ExpireYear"], body["Cvv"] = req.Card.Number, req.Card.MM(), year4(req.Card.ExpYear), req.Card.CVV
		if req.Card.Holder != "" {
			body["CardHoldersName"] = req.Card.Holder
		}
	}
	m, err := postJSON(ctx, env, commonEndpoints(env).token, body)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	code, token, base := jstr(m, "ErrorCode"), jstr(m, "PaymentToken"), jstr(m, "CommonPaymentUrl")
	if code != "0000" || token == "" {
		msg := nz(jstr(m, "ResponseMessage"), "Ortak ödeme oturumu açılamadı")
		r := mapResp(map[string]any{"ResultCode": nz(code, "NO_TOKEN"), "ResultDetail": msg}, req.Installment, req.OrderID)
		if !configCodes[code] && r.ErrorKind == vpos.ErrDeclined {
			r = vpos.Failure(vpos.ErrConfig, msg, nz(code, "NO_TOKEN"), vpos.TxResult{})
		}
		r.Raw = vpos.Redact(m)
		return nil, r
	}
	if base == "" {
		base = "https://guvenliodeme.vakifbank.com.tr/CommonPayment/SecurePayment"
		if env.Environment == vpos.EnvTest {
			base = "https://guvenliodeme-test.vakifbank.com.tr/CommonPayment/SecurePayment"
		}
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return &vpos.ThreeDSBegin{
		Init:  vpos.ThreeDSInit{Kind: vpos.ThreeDSRedirect, URL: base + sep + "PTKN=" + token},
		State: map[string]string{"paymentToken": token},
	}, nil
}

// Complete3DS dönüş parametrelerine güvenmez: sonucu GetVposTransaction ile sorgular, token ve tutarı karşılaştırır.
func (a *CommonAdapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	token := state["paymentToken"]
	if token == "" {
		return vpos.Failure(vpos.Err3DSFailed, "Ortak ödeme oturumu bulunamadı", "NO_TOKEN", vpos.TxResult{Raw: vpos.RedactStrings(cb)})
	}
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := postJSON(ctx, env, commonEndpoints(env).query, map[string]any{"MerchantNumber": ac.mid, "Password": ac.pass, "PaymentToken": token})
	if err != nil {
		return vpos.FromError(err) // belirsiz: mutabakat işçisi standart Search ile sonuca bağlar
	}
	raw := vpos.Redact(m)
	if t := jstr(m, "PaymentToken"); t != "" && t != token {
		return vpos.Failure(vpos.Err3DSFailed, "Banka yanıtındaki ödeme oturumu eşleşmiyor", "TOKEN_MISMATCH", vpos.TxResult{Raw: raw})
	}
	rc := nz(jstr(m, "Rc"), jstr(m, "AuthResultCode"))
	txID := nz(jstr(m, "TransactionId"), req.OrderID)
	res := vpos.TxResult{Code: rc, Message: nz(jstr(m, "Message"), jstr(m, "AuthResultDescription")), AuthCode: jstr(m, "AuthCode"), RRN: jstr(m, "Rrn"),
		ProviderTxID: txID, OrderID: req.OrderID, Installment: req.Installment, MaskedCard: jstr(m, "MaskedPan"), Raw: raw,
		Refs: map[string]string{"transactionId": txID, "paymentToken": token}}
	switch {
	case rc == "0000":
		if amt := jstr(m, "Amount"); amt != "" && vpos.ParseMinor(amt) != req.Amount {
			return vpos.Failure(vpos.Err3DSFailed, "Bankadaki işlem tutarı ödeme tutarıyla eşleşmiyor", "AMOUNT_MISMATCH", res)
		}
		return vpos.Approved(res)
	case rc == "":
		// Müşteri sayfada işlemi tamamlamadan döndü (token henüz kullanılmadı) ya da sonuç oluşmadı.
		return vpos.Failure(vpos.Err3DSFailed, nz(jstr(m, "StatusDetail"), "Ödeme bankanın sayfasında tamamlanmadı"), "NOT_COMPLETED", res)
	}
	return mapResp(map[string]any{"ResultCode": rc, "ResultDetail": res.Message, "AuthCode": res.AuthCode, "Rrn": res.RRN, "TransactionId": txID}, req.Installment, req.OrderID)
}

func (a *CommonAdapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.std.Cancel(ctx, env, req)
}

func (a *CommonAdapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	return a.std.Refund(ctx, env, req)
}

func (a *CommonAdapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	return a.std.Search(ctx, env, req)
}

// jstr JSON yanıtındaki değeri metin olarak okur (sayılar da dahil).
func jstr(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func atoi01(s string) int {
	if strings.TrimSpace(s) == "1" {
		return 1
	}
	return 0
}

func lang(l string) int {
	if strings.HasPrefix(strings.ToLower(l), "en") {
		return 2
	}
	return 1
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
