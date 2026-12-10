// Package param, Param (TURK Elektronik Para A.Ş.) TURKPOS SOAP servisi bağdaştırıcısıdır.
//
// İstek imzası (Islem_Hash): base64(SHA1(ISO-8859-9(CLIENT_CODE + GUID + Taksit + Islem_Tutar + Toplam_Tutar + Siparis_ID))).
// 3D: TP_WMD_UCD bankanın 3D sayfasını (UCD_HTML) döndürür → müşteri doğrular → Param dönüş adresine md, mdStatus,
// islemGUID, islemHash ile POST eder → islemHash doğrulanıp TP_WMD_Pay ile tahsilat tamamlanır.
package param

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "param", Name: "Param", Group: vpos.GroupPSP, Family: "turkpos", Description: "Param (TURK Elektronik Para) TURKPOS sanal POS",
		CredentialFields: []vpos.CredentialField{
			{Key: "clientCode", Label: "Terminal No (CLIENT_CODE)", Required: true, Placeholder: "10738"},
			{Key: "clientUsername", Label: "Kullanıcı Adı (CLIENT_USERNAME)", Required: true},
			{Key: "clientPassword", Label: "Şifre (CLIENT_PASSWORD)", Secret: true, Required: true, Type: "password"},
			{Key: "guid", Label: "Anahtar (GUID)", Secret: true, Required: true, Type: "password", Help: "Param panel → Entegrasyon bilgileri"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Yalnızca TL ile ödeme desteklenir.",
			"Puan işlemleri desteklenmez.",
			"Param kartın 3D'ye kayıtlı olmadığı durumda işlemi 3D'siz tamamlayabilir; bu durumda sonuç Param'da sorgulanarak doğrulanır.",
		},
		DocsURL: "https://dev.param.com.tr", ThreeDModels: []string{"3d"}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY}, Color: "#0b5cff",
	}
}

func serviceURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://test-dmz.param.com.tr/turkpos.ws/service_turkpos_test.asmx"
	}
	return "https://posws.param.com.tr/turkpos.ws/service_turkpos_prod.asmx"
}

type creds struct{ code, user, pass, guid string }

func credsOf(env *vpos.Env) (creds, error) {
	var c creds
	var err error
	if c.code, err = env.Creds.Req("clientCode"); err != nil {
		return c, err
	}
	if c.user, err = env.Creds.Req("clientUsername"); err != nil {
		return c, err
	}
	if c.pass, err = env.Creds.Req("clientPassword"); err != nil {
		return c, err
	}
	c.guid, err = env.Creds.Req("guid")
	return c, err
}

// Hash Param imzası: metin ISO-8859-9'a çevrilip SHA1 → base64.
func Hash(parts ...string) string {
	h := vpos.SHA1B64(string(vpos.EncodeLatin5(strings.Join(parts, ""))))
	return h
}

// CallbackHash 3D dönüşündeki islemHash: base64(SHA1(islemGUID + md + mdStatus + orderId + GUID)).
func CallbackHash(guid string, cb map[string]string) string {
	return Hash(cb["islemGUID"], cb["md"], cb["mdStatus"], cb["orderId"], guid)
}

func amountComma(minor int64) string { return vpos.DecimalComma(minor) } // "100,25"
func amountDot(minor int64) string   { return vpos.Decimal(minor) }      // "100.25"

func taksit(n int) string {
	if n > 1 {
		return strconv.Itoa(n)
	}
	return "1"
}

func (c creds) head() vpos.Fields {
	return vpos.Fields{
		vpos.F("G", vpos.Fields{vpos.F("CLIENT_CODE", c.code), vpos.F("CLIENT_USERNAME", c.user), vpos.F("CLIENT_PASSWORD", c.pass)}),
		vpos.F("GUID", c.guid),
	}
}

// call SOAP 1.1 isteği gönderir ve <method>Result içeriğini döndürür.
func (a *Adapter) call(ctx context.Context, env *vpos.Env, method string, f vpos.Fields) (map[string]any, error) {
	inner := strings.TrimSuffix(strings.TrimPrefix(vpos.XML("r", f, ""), "<r>"), "</r>")
	body := `<?xml version="1.0" encoding="utf-8"?><soap:Envelope xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body>` +
		`<` + method + ` xmlns="https://turkpos.com.tr/">` + inner + `</` + method + `></soap:Body></soap:Envelope>`
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: serviceURL(env), Body: []byte(body), Headers: map[string]string{
		"Content-Type": "text/xml; charset=utf-8", "SOAPAction": `"https://turkpos.com.tr/` + method + `"`,
	}})
	if err != nil {
		return nil, err
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil {
		if res.Status >= 500 {
			return nil, fmt.Errorf("Param HTTP %d", res.Status)
		}
		return nil, perr
	}
	if f := vpos.GetMap(m, "Body", "Fault"); len(f) > 0 {
		msg := vpos.Get(f, "faultstring")
		if res.Status >= 500 && !strings.Contains(strings.ToLower(msg), "hash") {
			return nil, fmt.Errorf("Param servis hatası: %s", msg)
		}
		return nil, &vpos.ConfigError{Msg: "Param servis hatası: " + msg}
	}
	return vpos.GetMap(m, "Body", method+"Response", method+"Result"), nil
}

func sonuc(m map[string]any) int {
	n, _ := strconv.Atoi(strings.TrimSpace(vpos.Get(m, "Sonuc")))
	return n
}

func positive(m map[string]any, key string) bool {
	n, _ := strconv.ParseInt(strings.TrimSpace(vpos.Get(m, key)), 10, 64)
	return n > 0
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// payResult ödeme yanıtını sonuca çevirir. Sonuc > 0 ve idKey > 0 ise onay.
func payResult(m map[string]any, idKey string, installment int, kind string) *vpos.TxResult {
	r := vpos.TxResult{
		Code: vpos.Get(m, "Sonuc"), Message: nz(vpos.Get(m, "Sonuc_Str"), nz(vpos.Get(m, "Sonuc_Ack"), vpos.Get(m, "Bank_HostMsg"))),
		AuthCode: vpos.Get(m, "Bank_AuthCode"), RRN: vpos.Get(m, "Bank_HostRefNum"), ProviderTxID: vpos.Get(m, "Bank_Trans_ID"),
		OrderID: vpos.Get(m, "Siparis_ID"), Installment: installment,
		Refs: map[string]string{"kind": kind, "dekontId": vpos.Get(m, "Dekont_ID"), "islemId": vpos.Get(m, "Islem_ID")},
		Raw:  vpos.Redact(m),
	}
	if sonuc(m) > 0 && (idKey == "" || positive(m, idKey)) {
		return vpos.Approved(r)
	}
	if r.Message == "" {
		r.Message = "İşlem reddedildi"
	}
	if sonuc(m) < 0 && strings.Contains(strings.ToLower(r.Message), "hash") {
		return vpos.Failure(vpos.ErrConfig, r.Message, r.Code, r)
	}
	return vpos.Declined(r.Message, r.Code, r)
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Currency != vpos.TRY:
		return &vpos.ConfigError{Msg: "Param bağdaştırıcısı yalnızca TL destekler"}
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Param puanla ödemeyi desteklemiyor"}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

// paymentFields TP_WMD_UCD / TP_Islem_Odeme_OnProv_WMD ortak alanları ve imzası.
func paymentFields(c creds, req *vpos.PaymentRequest, secType, okURL, failURL string) (string, vpos.Fields) {
	amt := amountComma(req.Amount)
	f := append(c.head(),
		vpos.F("Islem_Guvenlik_Tip", secType), vpos.F("Islem_ID", vpos.RandomAlnum(24)), vpos.F("IPAdr", nz(req.Customer.IP, "127.0.0.1")),
		vpos.F("Siparis_ID", req.OrderID), vpos.F("Islem_Tutar", amt), vpos.F("Toplam_Tutar", amt),
	)
	if okURL != "" {
		f = append(f, vpos.F("Basarili_URL", okURL), vpos.F("Hata_URL", failURL))
	}
	f = append(f, vpos.F("Taksit", taksit(req.Installment)), vpos.F("KK_Sahibi", nz(req.Card.Holder, "KART SAHIBI")), vpos.F("KK_No", req.Card.Number),
		vpos.F("KK_SK_Ay", req.Card.MM()), vpos.F("KK_SK_Yil", req.Card.ExpYear), vpos.F("KK_CVC", req.Card.CVV), vpos.F("KK_Sahibi_GSM", ""))
	method, hash := "TP_WMD_UCD", Hash(c.code, c.guid, taksit(req.Installment), amt, amt, req.OrderID)
	if req.IsPreauth() {
		method, hash = "TP_Islem_Odeme_OnProv_WMD", Hash(c.code, c.guid, amt, amt, req.OrderID, failURL, okURL)
	}
	return method, append(f, vpos.F("Islem_Hash", hash))
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	method, f := paymentFields(c, req, "NS", "", "")
	m, err := a.call(ctx, env, method, f)
	if err != nil {
		return vpos.FromError(err)
	}
	kind := "sale"
	if req.IsPreauth() {
		kind = "preauth"
	}
	return payResult(m, "Islem_ID", req.Installment, kind)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	method, f := paymentFields(c, &req.PaymentRequest, "3D", req.CallbackURL, req.CallbackURL)
	m, err := a.call(ctx, env, method, f)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if sonuc(m) <= 0 {
		return nil, payResult(m, "", req.Installment, "")
	}
	html := vpos.Get(m, "UCD_HTML")
	switch {
	case strings.EqualFold(strings.TrimSpace(html), "NONSECURE"):
		// Kart 3D'ye kayıtlı değil ve Param işlemi 3D'siz tamamladı: müşteriyi doğrudan dönüş adresine gönder;
		// sonuç orada Param'da sorgulanarak doğrulanır (yanıta güvenip başka POS'a geçilmez).
		return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: vpos.AutoPostHTML(req.CallbackURL, map[string]string{"pgw_nonsecure": "1"})},
			State: map[string]string{"nonsecure": "1"}}, nil
	case strings.TrimSpace(html) == "":
		return nil, vpos.Failure(vpos.ErrTechnical, "3D sayfası alınamadı", "NO_3DS_HTML", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: html}, State: map[string]string{}}, nil
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	kind := "sale"
	if req.IsPreauth() {
		kind = "preauth"
	}
	if state["nonsecure"] == "1" {
		sr := a.Search(ctx, env, &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: req.OrderID, Currency: req.Currency, OriginalAmount: req.Amount}})
		switch {
		case sr.Found && (sr.State == vpos.SearchApproved || sr.State == vpos.SearchPreauth):
			return vpos.Approved(vpos.TxResult{AuthCode: sr.AuthCode, RRN: sr.RRN, Message: "3D'siz tamamlandı (Param sorgusu ile doğrulandı)", Refs: map[string]string{"kind": kind}, Raw: sr.Raw})
		case sr.Found && sr.State == vpos.SearchDeclined:
			return vpos.Declined(nz(sr.Message, "İşlem reddedildi"), sr.Code, vpos.TxResult{Raw: sr.Raw})
		}
		return &vpos.TxResult{Status: vpos.StatusPending, Pending: true, Message: "Sonuç Param'da doğrulanıyor", Code: "VERIFYING"}
	}
	raw := vpos.RedactStrings(cb)
	if cb["mdStatus"] != "1" {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama başarısız (mdStatus="+nz(cb["mdStatus"], "yok")+")", "MD_"+nz(cb["mdStatus"], "NA"), vpos.TxResult{Raw: raw})
	}
	if !vpos.SafeEqual(CallbackHash(c.guid, cb), cb["islemHash"]) {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama imzası geçersiz", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["orderId"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if amt := cb["transactionAmount"]; amt != "" && vpos.ParseMinor(amt) != req.Amount {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki tutar eşleşmiyor", "AMOUNT_MISMATCH", vpos.TxResult{Raw: raw})
	}
	m, err := a.call(ctx, env, "TP_WMD_Pay", append(c.head(), vpos.F("UCD_MD", cb["md"]), vpos.F("Islem_GUID", cb["islemGUID"]), vpos.F("Siparis_ID", req.OrderID)))
	if err != nil {
		return vpos.FromError(err)
	}
	return payResult(m, "Dekont_ID", req.Installment, kind)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, "TP_Islem_Odeme_OnProv_Kapa", append(c.head(), vpos.F("Prov_ID", ""), vpos.F("Prov_Tutar", amountComma(req.Amount)), vpos.F("Siparis_ID", req.OrderID)))
	if err != nil {
		return vpos.FromError(err)
	}
	r := payResult(m, "", 0, "preauth")
	r.Refs["closed"] = "1"
	return r
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	if req.Refs["kind"] == "preauth" && req.Refs["closed"] != "1" {
		m, err := a.call(ctx, env, "TP_Islem_Iptal_OnProv", append(c.head(), vpos.F("Prov_ID", ""), vpos.F("Siparis_ID", req.OrderID)))
		if err != nil {
			return vpos.FromError(err)
		}
		return payResult(m, "", 0, "preauth")
	}
	return a.iptalIade(ctx, env, c, "IPTAL", req.OrderID, req.OriginalAmount)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	return a.iptalIade(ctx, env, c, "IADE", req.OrderID, req.Amount)
}

func (a *Adapter) iptalIade(ctx context.Context, env *vpos.Env, c creds, durum, orderID string, amount int64) *vpos.TxResult {
	m, err := a.call(ctx, env, "TP_Islem_Iptal_Iade_Kismi2", append(c.head(), vpos.F("Durum", durum), vpos.F("Siparis_ID", orderID), vpos.F("Tutar", amountDot(amount))))
	if err != nil {
		return vpos.FromError(err)
	}
	return payResult(m, "", 0, "")
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	c, err := credsOf(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	m, err := a.call(ctx, env, "TP_Islem_Sorgulama4", append(c.head(), vpos.F("Siparis_ID", req.OrderID)))
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	if sonuc(m) <= 0 {
		sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: vpos.Get(m, "Sonuc"), Message: vpos.Get(m, "Sonuc_Str"), Raw: vpos.Redact(m)}
		if vpos.LooksLikeAuthError(sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	dt := vpos.GetMap(m, "DT_Bilgi")
	sr := &vpos.SearchResult{Found: true, Code: vpos.Get(m, "Sonuc"), Message: vpos.Get(m, "Sonuc_Str"), AuthCode: vpos.Get(dt, "Bank_AuthCode"),
		RRN: vpos.Get(dt, "Bank_HostRefNum"), Amount: vpos.ParseMinor(vpos.Get(dt, "Toplam_Tutar")), Refunded: vpos.ParseMinor(vpos.Get(dt, "Toplam_Iade_Tutar")), Raw: vpos.Redact(m)}
	switch strings.ToUpper(vpos.Get(dt, "Durum")) {
	case "SUCCESS":
		sr.State = vpos.SearchApproved
		if strings.ToUpper(vpos.Get(dt, "Islem_Tip")) == "PRE_AUTH" {
			sr.State = vpos.SearchPreauth
		}
	case "FAIL", "BANK_FAIL":
		sr.State = vpos.SearchDeclined
	case "CANCEL":
		sr.State = vpos.SearchCancelled
	case "REFUND":
		sr.State = vpos.SearchRefunded
	case "PARTIAL_REFUND":
		sr.State = vpos.SearchPartiallyRefunded
	default:
		sr.State = vpos.SearchUnknown
	}
	return sr
}
