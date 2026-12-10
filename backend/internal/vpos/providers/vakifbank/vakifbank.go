// Package vakifbank, VakıfBank Sanal POS "Standart API" bağdaştırıcısıdır (Entegrasyon Rehberi v1.3, 31/08/2026).
//
// Akış: Enrollment (x-www-form-urlencoded) → VERes (Status=Y, PaReq, MD, ACSUrl) → tarayıcı PaReq+MD ile ACS'ye →
// SuccessUrl/FailureUrl'e Status, MdStatus, Eci, Cavv, VerifyEnrollmentRequestId döner → "3DS Metodlu Provizyon":
// kart bilgisi yeniden gönderilmeden, MpiTransactionId (= VerifyEnrollmentRequestId) ile eşleştirilerek provizyon alınır.
// Finansal istekler /virtualPos/Vposreq'e düz XML (application/xml) olarak gider; tutar "10.50", para kodu 949/840/978/826.
package vakifbank

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "vakifbank", Name: "Vakıfbank", Group: vpos.GroupBank, Family: "vakifbank-standard", IssuerKey: "vakifbank",
		Description: "VakıfBank Sanal POS (Standart API, 3D Secure 2)",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantId", Label: "Üye İşyeri No", Required: true, Placeholder: "000100000013506"},
			{Key: "terminalId", Label: "POS (Terminal) No", Required: true, Placeholder: "VP000579"},
			{Key: "password", Label: "API Şifresi", Secret: true, Required: true, Type: "password",
				Help: "sanalpos.vakifbank.com.tr → Üye İşyeri İşlemleri → Üye İşyeri Yetkileri → Şifre"},
			{Key: "apiUrl", Label: "Özel Provizyon URL (opsiyonel)"},
			{Key: "mpiUrl", Label: "Özel 3D Enrollment URL (opsiyonel)"},
			{Key: "searchUrl", Label: "Özel Sorgu URL (opsiyonel)"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund,
			vpos.CapSearch, vpos.CapPointsSale, vpos.CapPointsInquiry},
		Notes: []string{
			"VakıfBank, API isteklerini yalnızca tanımlı sunucu IP'lerinden kabul eder (hata 6011): {egressIP} adresini şubenizden tanımlatın.",
			"3D provizyonu '3DS Metodlu' yapılır: kart bilgisi doğrulamadan sonra yeniden gönderilmez; banka MpiTransactionId ile eşleştirir.",
			"İptal yalnızca aynı gün yapılabilir; iade aynı gün ve sonrasında, kısmi olarak da yapılabilir.",
			"3D'siz (non-secure) işlem yetkisi bankanın güvenlik birimi onayıyla tanımlanır.",
			"Yurt dışı kart ve yabancı para (USD, EUR, GBP) yetkileri şube üzerinden açılır.",
			"Puan harcaması (PointSale) tutarın tamamı puanla, TL ve tek çekim olarak, 3D'siz yapılır; kısmi puan + kart bölüşümü desteklenmez.",
		},
		DocsURL:      "https://www.vakifbank.com.tr/tr/ticari/kobilere-ozel/pos-uye-is-yeri-hizmetleri/pos-destek/sanal-pos-kilavuzlari",
		ThreeDModels: []string{"3d"}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#f6a800",
	}
}

type endpoints struct{ vpos, enroll, search string }

var (
	testEP = endpoints{"https://inbound.apigatewaytest.vakifbank.com.tr:8443/virtualPos/Vposreq", "https://inbound.apigatewaytest.vakifbank.com.tr:8443/threeDGateway/Enrollment",
		"https://inbound.apigatewaytest.vakifbank.com.tr:8443/virtualPos/Search"}
	liveEP = endpoints{"https://apigw.vakifbank.com.tr:8443/virtualPos/Vposreq", "https://inbound.apigateway.vakifbank.com.tr:8443/threeDGateway/Enrollment",
		"https://apigw.vakifbank.com.tr:8443/virtualPos/Search"}
)

func endpointsOf(env *vpos.Env) endpoints {
	e := liveEP
	if env.Environment == vpos.EnvTest {
		e = testEP
	}
	return endpoints{env.Creds.Opt("apiUrl", e.vpos), env.Creds.Opt("mpiUrl", e.enroll), env.Creds.Opt("searchUrl", e.search)}
}

type acct struct{ mid, tid, pass string }

func load(env *vpos.Env) (*acct, error) {
	var a acct
	var err error
	if a.mid, err = env.Creds.Req("merchantId"); err != nil {
		return nil, err
	}
	if a.tid, err = env.Creds.Req("terminalId"); err != nil {
		return nil, err
	}
	a.pass, err = env.Creds.Req("password")
	return &a, err
}

var currencyCode = map[vpos.Currency]string{vpos.TRY: "949", vpos.USD: "840", vpos.EUR: "978", vpos.GBP: "826"}

// CallbackHash 3D dönüş bütünlük özeti (Rehber §15): base64(SHA256(ISO-8859-9(VerifyEnrollmentRequestId + MerchantId +
// PurchCurrency + PurchAmount(kuruş tamsayı) + Eci(2 hane) + Cavv + MdStatus + Status + MerchantPassword))).
func CallbackHash(vid, merchantID, currency, amountMinor, eci, cavv, mdStatus, status, password string) string {
	s := vid + merchantID + currency + amountMinor + pad2(eci) + cavv + mdStatus + status + password
	return vpos.SHA256B64(string(vpos.EncodeLatin5(s)))
}

func pad2(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

func year4(y string) string {
	if len(y) == 2 {
		return "20" + y
	}
	return y
}

func ip(s string) string {
	if strings.TrimSpace(s) == "" {
		return "127.0.0.1"
	}
	return s
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func brandCode(pan string) string {
	switch {
	case strings.HasPrefix(pan, "4"):
		return "100"
	case len(pan) >= 2 && pan[:2] >= "51" && pan[:2] <= "55", strings.HasPrefix(pan, "2"):
		return "200"
	case strings.HasPrefix(pan, "9792"), strings.HasPrefix(pan, "65"):
		return "300"
	case strings.HasPrefix(pan, "34"), strings.HasPrefix(pan, "37"):
		return "400"
	}
	return "100"
}

func txType(preauth bool) string {
	if preauth {
		return "Auth"
	}
	return "Sale"
}

func (a *acct) head() vpos.Fields {
	return vpos.Fields{vpos.F("MerchantId", a.mid), vpos.F("TerminalNo", a.tid), vpos.F("Password", a.pass)}
}

// post düz XML gönderir ve yanıtı çözer.
func post(ctx context.Context, env *vpos.Env, endpoint, body string) (map[string]any, error) {
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: endpoint, Body: []byte(body), Headers: map[string]string{"Content-Type": "application/xml", "Accept": "application/xml"}})
	if err != nil {
		return nil, err
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil {
		if res.Status >= 500 {
			return nil, fmt.Errorf("VakıfBank HTTP %d", res.Status)
		}
		return nil, perr
	}
	return m, nil
}

// Rehber §16: sistem kaynaklı yapılandırma/istek hataları (kart reddi değil; para çekilmemiştir).
var configCodes = map[string]bool{"1005": true, "1006": true, "1008": true, "1096": true, "1115": true, "1128": true, "2005": true, "2023": true,
	"5001": true, "5002": true, "6000": true, "6011": true, "9039": true, "9093": true, "972": true, "0972": true, "570": true, "0570": true, "574": true, "0574": true}

func mapResp(m map[string]any, installment int, fallbackTxID string) *vpos.TxResult {
	code := vpos.Get(m, "ResultCode")
	txID := nz(vpos.Get(m, "TransactionId"), fallbackTxID)
	res := vpos.TxResult{Code: code, Message: vpos.Get(m, "ResultDetail"), AuthCode: vpos.Get(m, "AuthCode"), RRN: vpos.Get(m, "Rrn"), ProviderTxID: txID,
		OrderID: vpos.Get(m, "OrderId"), Installment: installment, Raw: vpos.Redact(m), Refs: map[string]string{"transactionId": txID}}
	switch {
	case code == "0000":
		return vpos.Approved(res)
	case code == "":
		return vpos.Failure(vpos.ErrTechnical, "Bankadan yanıt alınamadı", "NO_RESULT", res)
	case code == "1001":
		return vpos.Failure(vpos.ErrTechnical, nz(res.Message, "Banka sistem hatası"), code, res)
	case configCodes[code]:
		return vpos.Failure(vpos.ErrConfig, nz(res.Message, "Üye işyeri tanımı / istek hatası"), code, res)
	}
	return vpos.Declined(nz(res.Message, "İşlem reddedildi"), code, res)
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil && req.Points.Amount != req.Amount:
		return &vpos.ConfigError{Msg: "VakıfBank puan harcamasında tutarın tamamı puanla ödenmelidir (points.amount = amount)"}
	case req.Points != nil && (req.Currency != vpos.TRY || req.Installment > 1 || req.IsPreauth()):
		return &vpos.ConfigError{Msg: "VakıfBank puan harcaması yalnızca TL, tek çekim satış olarak yapılır"}
	case currencyCode[req.Currency] == "":
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

// Sale 3D'siz satış / ön provizyon.
func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	if req.Points != nil {
		return a.pointSale(ctx, env, ac, req)
	}
	f := append(ac.head(),
		vpos.F("TransactionType", txType(req.IsPreauth())), vpos.F("TransactionId", req.OrderID), vpos.F("OrderId", req.OrderID),
		vpos.F("CurrencyAmount", vpos.Decimal(req.Amount)), vpos.F("CurrencyCode", currencyCode[req.Currency]),
		vpos.F("Pan", req.Card.Number), vpos.F("Expiry", year4(req.Card.ExpYear)+req.Card.MM()), vpos.F("Cvv", req.Card.CVV),
		vpos.F("ClientIp", ip(req.Customer.IP)), vpos.F("TransactionDeviceSource", "0"))
	if req.Installment > 1 {
		f = append(f, vpos.F("NumberOfInstallments", fmt.Sprint(req.Installment)))
	}
	m, err := post(ctx, env, endpointsOf(env).vpos, vpos.XML("VposRequest", f, ""))
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, req.Installment, req.OrderID)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if req.Points != nil {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "VakıfBank puan harcaması 3D'siz yapılır (secure: false)"})
	}
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	ac, err := load(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	// Her deneme için benzersiz doğrulama kimliği; provizyonda MpiTransactionId olarak aynen kullanılır.
	vid := req.OrderID + "V"
	form := url.Values{
		"Pan": {req.Card.Number}, "ExpiryDate": {req.Card.YY() + req.Card.MM()}, "PurchaseAmount": {vpos.Decimal(req.Amount)}, "Currency": {currencyCode[req.Currency]},
		"VerifyEnrollmentRequestId": {vid}, "MerchantId": {ac.mid}, "MerchantPassword": {ac.pass}, "SuccessUrl": {req.CallbackURL}, "FailureUrl": {req.CallbackURL},
		"BrandName": {brandCode(req.Card.Number)}, "Language": {"tr-TR"},
	}
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: endpointsOf(env).enroll, Body: []byte(form.Encode()), Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}})
	if err != nil {
		return nil, vpos.FromError(err)
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil {
		return nil, vpos.Failure(vpos.ErrTechnical, "3D kart doğrulama yanıtı çözümlenemedi", "ENROLL_PARSE", vpos.TxResult{})
	}
	raw := vpos.Redact(m)
	v := vpos.GetMap(m, "Message", "VERes")
	switch vpos.Get(v, "Status") {
	case "Y":
	case "N":
		return nil, vpos.Failure(vpos.Err3DSFailed, "Kart 3D Secure programına dahil değil", "3DS_NOT_ENROLLED", vpos.TxResult{Raw: raw})
	default:
		code := nz(vpos.Get(m, "MessageErrorCode"), "ENROLL_"+nz(vpos.Get(v, "Status"), "NA"))
		msg := nz(vpos.Get(m, "ErrorMessage"), "3D doğrulama başlatılamadı")
		if configCodes[code] || vpos.LooksLikeAuthError(msg) {
			return nil, vpos.Failure(vpos.ErrConfig, msg, code, vpos.TxResult{Raw: raw})
		}
		return nil, vpos.Failure(vpos.ErrTechnical, msg, code, vpos.TxResult{Raw: raw})
	}
	acs, pareq := vpos.Get(v, "ACSUrl"), vpos.Get(v, "PaReq")
	if acs == "" || pareq == "" {
		return nil, vpos.Failure(vpos.ErrTechnical, "ACS bilgisi alınamadı", "NO_ACS", vpos.TxResult{Raw: raw})
	}
	fields := map[string]string{"PaReq": pareq, "MD": vpos.Get(v, "MD")}
	if t := vpos.Get(v, "TermUrl"); t != "" {
		fields["TermUrl"] = t
	}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: acs, Method: "POST", Fields: fields}, State: map[string]string{"vid": vid}}, nil
}

// cbGet 3D dönüş alanını büyük/küçük harf duyarsız okur.
func cbGet(cb map[string]string, keys ...string) string {
	for _, k := range keys {
		for ck, v := range cb {
			if strings.EqualFold(ck, k) {
				return v
			}
		}
	}
	return ""
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	fail := func(msg, code string) *vpos.TxResult {
		return vpos.Failure(vpos.Err3DSFailed, msg, code, vpos.TxResult{Raw: raw})
	}
	status, md := cbGet(cb, "Status"), cbGet(cb, "MdStatus")
	eci, cavv, vid := pad2(cbGet(cb, "Eci")), cbGet(cb, "Cavv"), cbGet(cb, "VerifyEnrollmentRequestId")
	// Rehber §5.3: yalnızca Status=Y, MdStatus=1, ECI 02/05, CAVV dolu ve MpiTransactionId doğrulanmışsa provizyona çıkılır (Half Secure yok).
	switch {
	case status != "Y":
		return fail(nz(cbGet(cb, "ErrorMessage"), "3D doğrulama başarısız (Status="+nz(status, "yok")+")"), "3D_"+nz(cbGet(cb, "ErrorCode"), nz(status, "NA")))
	case md != "1":
		return fail("3D doğrulama tam değil (MdStatus="+nz(md, "yok")+")", "MD_"+nz(md, "NA"))
	case eci != "02" && eci != "05":
		return fail("3D doğrulama tam değil (ECI="+nz(eci, "yok")+")", "ECI_"+nz(eci, "NA"))
	case cavv == "":
		return fail("3D doğrulama değeri (CAVV) yok", "NO_CAVV")
	case state["vid"] == "" || vid != state["vid"]:
		return fail("3D doğrulama kimliği eşleşmiyor", "VID_MISMATCH")
	}
	if pa := cbGet(cb, "PurchAmount"); pa != "" && vpos.ParseMinor(pa) != req.Amount && vpos.ParseMinorInt(pa) != req.Amount {
		return fail("3D dönüşündeki tutar ödemeyle eşleşmiyor", "AMOUNT_MISMATCH")
	}
	if h := cbGet(cb, "Hash", "HashData", "ResponseHash"); h != "" {
		amt := vpos.MinorStr(req.Amount)
		if pa := cbGet(cb, "PurchAmount"); pa != "" {
			amt = strings.ReplaceAll(pa, ".", "")
		}
		want := CallbackHash(vid, nz(cbGet(cb, "MerchantId"), ac.mid), nz(cbGet(cb, "PurchCurrency"), currencyCode[req.Currency]), amt, eci, cavv, md, status, ac.pass)
		if !vpos.SafeEqual(want, h) {
			return fail("3D dönüş imzası geçersiz", "HASH_MISMATCH")
		}
	}
	// 3DS Metodlu Provizyon: kart, vade, tutar ve para birimi banka tarafından MpiTransactionId ile eşleştirilir.
	f := append(ac.head(),
		vpos.F("TransactionType", txType(req.IsPreauth())), vpos.F("TransactionId", req.OrderID), vpos.F("OrderId", req.OrderID),
		vpos.F("ClientIp", ip(req.Customer.IP)), vpos.F("CAVV", cavv), vpos.F("ECI", eci), vpos.F("MpiTransactionId", vid), vpos.F("TransactionDeviceSource", "0"))
	if req.Installment > 1 {
		f = append(f, vpos.F("NumberOfInstallments", fmt.Sprint(req.Installment)))
	}
	m, err := post(ctx, env, endpointsOf(env).vpos, vpos.XML("VposRequest", f, ""))
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResp(m, req.Installment, req.OrderID)
	if res.Approved() {
		if amt := vpos.Get(m, "CurrencyAmount"); amt != "" && vpos.ParseMinor(amt) != req.Amount {
			// Banka farklı tutarla provizyon vermiş: otomatik onaylama, incelemeye bırak.
			return &vpos.TxResult{Status: vpos.StatusPending, Pending: true, Code: "AMOUNT_MISMATCH", Message: "Banka provizyon tutarı ödeme tutarından farklı; manuel inceleme gerekli",
				AuthCode: res.AuthCode, RRN: res.RRN, Refs: res.Refs, Raw: res.Raw}
		}
	}
	res.Raw["3d"] = raw
	return res
}

func (a *Adapter) followUp(ctx context.Context, env *vpos.Env, kind string, fu vpos.FollowUp, amount int64) *vpos.TxResult {
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	ref := nz(fu.Refs["transactionId"], fu.OrderID)
	f := append(ac.head(), vpos.F("TransactionType", kind))
	if amount > 0 {
		f = append(f, vpos.F("CurrencyAmount", vpos.Decimal(amount)))
	}
	f = append(f, vpos.F("ReferenceTransactionId", ref), vpos.F("ClientIp", ip(fu.CustomerIP)))
	m, err := post(ctx, env, endpointsOf(env).vpos, vpos.XML("VposRequest", f, ""))
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResp(m, 0, "")
	if kind == "Capture" && res.Approved() {
		res.Refs["transactionId"] = ref // kapama sonrası iptal/iade asıl işleme referansla yapılır
	} else {
		delete(res.Refs, "transactionId") // iptal/iade kaydının kimliği asıl işlemin referansını ezmemeli
	}
	return res
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Capture", req.FollowUp, req.Amount)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Cancel", req.FollowUp, 0)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Refund", req.FollowUp, req.Amount)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	unknown := func(r *vpos.TxResult) *vpos.SearchResult {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	ac, err := load(env)
	if err != nil {
		return unknown(vpos.FromError(err))
	}
	start := req.TransactionDate
	if start.IsZero() {
		start = time.Now().AddDate(0, 0, -30)
	}
	body := vpos.XML("SearchRequest", vpos.Fields{
		vpos.F("MerchantCriteria", vpos.Fields{vpos.F("HostMerchantId", ac.mid), vpos.F("MerchantPassword", ac.pass)}),
		vpos.F("DateCriteria", vpos.Fields{vpos.F("StartDate", start.AddDate(0, 0, -1).Format("2006-01-02")), vpos.F("EndDate", time.Now().AddDate(0, 0, 1).Format("2006-01-02"))}),
		vpos.F("TransactionCriteria", vpos.Fields{vpos.F("TransactionId", nz(req.Refs["transactionId"], req.OrderID))}),
	}, "")
	m, err := post(ctx, env, endpointsOf(env).search, body)
	if err != nil {
		return unknown(vpos.FromError(err))
	}
	info := vpos.GetMap(m, "ResponseInfo")
	if code := vpos.Get(info, "ResponseCode"); code != "0000" {
		msg := vpos.Get(info, "ResponseMessage")
		sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: msg, Raw: vpos.Redact(m)}
		if configCodes[code] || vpos.LooksLikeAuthError(msg) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	items := searchItems(m["TransactionSearchResultInfo"])
	if len(items) == 0 {
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Raw: vpos.Redact(m)}
	}
	it := items[0]
	for _, c := range items { // varsa ilk satış / provizyon kaydını temel al
		if t := vpos.Get(c, "TransactionType"); t == "Sale" || t == "Auth" {
			it = c
			break
		}
	}
	host := vpos.Get(it, "HostResultCode")
	state := vpos.SearchApproved
	switch {
	case (host != "" && host != "000" && host != "00") || (vpos.Get(it, "ResultCode") != "" && vpos.Get(it, "ResultCode") != "0000"):
		state = vpos.SearchDeclined
	case vpos.Get(it, "IsCanceled") == "true" || vpos.Get(it, "IsReversed") == "true":
		state = vpos.SearchCancelled
	case vpos.Get(it, "IsRefunded") == "true":
		state = vpos.SearchRefunded
	case vpos.Get(it, "TransactionType") == "Auth" && vpos.Get(it, "IsCaptured") != "true":
		state = vpos.SearchPreauth
	}
	amt := nz(vpos.Get(it, "CurrencyAmount"), vpos.Get(it, "Amount"))
	return &vpos.SearchResult{Found: true, State: state, Amount: vpos.ParseMinor(amt), Code: host, Message: vpos.Get(it, "ResponseMessage"),
		AuthCode: vpos.Get(it, "AuthCode"), RRN: vpos.Get(it, "Rrn"), Raw: vpos.Redact(m)}
}

// searchItems sorgu sonuç düğümünü (tekil, liste ya da iç içe) kayıt listesine çevirir.
func searchItems(v any) []map[string]any {
	var out []map[string]any
	switch t := v.(type) {
	case map[string]any:
		if inner, ok := t["TransactionSearchResultInfo"]; ok {
			return searchItems(inner)
		}
		out = append(out, t)
	case []any:
		for _, e := range t {
			out = append(out, searchItems(e)...)
		}
	}
	return out
}

// pointSale tutarın tamamını kart puanıyla tahsil eder (Rehber §9.2, TransactionType=PointSale).
// PointCode, puanın para birimi kodudur (TL = 949). İptal/iade normal işlemler gibi TransactionId ile yapılır.
func (a *Adapter) pointSale(ctx context.Context, env *vpos.Env, ac *acct, req *vpos.PaymentRequest) *vpos.TxResult {
	f := append(ac.head(),
		vpos.F("TransactionType", "PointSale"), vpos.F("TransactionId", req.OrderID),
		vpos.F("PointAmount", vpos.Decimal(req.Points.Amount)), vpos.F("PointCode", currencyCode[vpos.TRY]),
		vpos.F("Pan", req.Card.Number), vpos.F("Expiry", year4(req.Card.ExpYear)+req.Card.MM()),
		vpos.F("ClientIp", ip(req.Customer.IP)), vpos.F("TransactionDeviceSource", "0"))
	m, err := post(ctx, env, endpointsOf(env).vpos, vpos.XML("VposRequest", f, ""))
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResp(m, 1, req.OrderID)
	if res.Approved() {
		res.PointsUsed = vpos.ParseMinor(nz(vpos.Get(m, "PointAmount"), vpos.Decimal(req.Points.Amount)))
		if t := vpos.Get(m, "TotalPoint"); t != "" {
			res.Points = []vpos.PointBalance{{Name: "Kalan puan", Value: t, AmountMinor: vpos.ParseMinor(t)}}
		}
	}
	return res
}

// PointsInquiry kartın puan bakiyesini sorgular (TransactionType=PointSearch).
func (a *Adapter) PointsInquiry(ctx context.Context, env *vpos.Env, req *vpos.PointsInquiryRequest) *vpos.PointsInquiryResult {
	ac, err := load(env)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.PointsInquiryResult{ErrorKind: r.ErrorKind, Message: r.Message}
	}
	f := append(ac.head(), vpos.F("TransactionType", "PointSearch"), vpos.F("Pan", req.Card.Number), vpos.F("Expiry", year4(req.Card.ExpYear)+req.Card.MM()),
		vpos.F("ClientIp", ip(req.Customer.IP)), vpos.F("TransactionDeviceSource", "0"))
	m, err := post(ctx, env, endpointsOf(env).vpos, vpos.XML("VposRequest", f, ""))
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.PointsInquiryResult{ErrorKind: r.ErrorKind, Message: r.Message}
	}
	code := vpos.Get(m, "ResultCode")
	if code != "0000" {
		r := mapResp(m, 0, "")
		return &vpos.PointsInquiryResult{Code: code, Message: r.Message, ErrorKind: r.ErrorKind, Raw: vpos.Redact(m)}
	}
	total := vpos.ParseMinor(vpos.Get(m, "TotalPoint"))
	return &vpos.PointsInquiryResult{OK: true, Code: code, TotalAmount: total, Raw: vpos.Redact(m),
		Balances: []vpos.PointBalance{{Name: "Puan", Value: vpos.Get(m, "TotalPoint"), AmountMinor: total}}}
}
