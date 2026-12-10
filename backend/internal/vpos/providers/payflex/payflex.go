// Package payflex, Ziraat ve diğer PayFlex (VPOS v3 + MPI) bankalarının bağdaştırıcısıdır.
// 3D akışı: MPI Enrollment (form) → ACS → MPI callback (Status/Eci/Cavv/VerifyEnrollmentRequestId) → VPOS provizyon (kartla).
// İstekler "prmstr=<XML>" form gövdesiyle gider; tutar "10.50", para kodu 949/840/978/826, taksit yoksa alan gönderilmez.
package payflex

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"paymentgateway/internal/vpos"
)

type Bank struct {
	Code, Name, IssuerKey, Color string
	Live, Test                   Endpoints
	Notes                        []string
}

type Endpoints struct{ API, MPI, Search string }

// Vakıfbank bu pakette değildir: VakıfBank "Standart API"ye geçtiği için ayrı bağdaştırıcıdadır (providers/vakifbank).
var banks = []Bank{
	{Code: "ziraat-payflex", Name: "Ziraat Bankası (PayFlex)", IssuerKey: "ziraat", Color: "#e2001a",
		Live:  Endpoints{"https://sanalpos.ziraatbank.com.tr/v4/v3/Vposreq.aspx", "https://mpi.ziraatbank.com.tr/Enrollment.aspx", "https://sanalpos.ziraatbank.com.tr/v4/UIWebService/Search.aspx"},
		Test:  Endpoints{"https://preprod.payflex.com.tr/Ziraatbank/VposWeb/v3/Vposreq.aspx", "https://preprod.payflex.com.tr/ZiraatBank/MpiWeb/MPI_Enrollment.aspx", "https://sanalpos.ziraatbank.com.tr/v4/UIWebService/Search.aspx"},
		Notes: []string{"NestPay tabanlı 'Ziraat Bankası' sağlayıcısından farklı bir üründür; hangisinin size tanımlandığını bankanızdan teyit edin."}},
	{Code: "payflex-custom", Name: "Diğer PayFlex Bankası", Color: "#64748b",
		Notes: []string{"Listede olmayan PayFlex bankaları için VPOS, MPI ve Arama URL'lerini kendiniz girin."}},
}

func init() {
	for _, b := range banks {
		vpos.Register(&Adapter{bank: b})
	}
}

type Adapter struct{ bank Bank }

func (a *Adapter) Definition() vpos.Definition {
	fields := []vpos.CredentialField{
		{Key: "merchantId", Label: "Üye İşyeri No", Required: true},
		{Key: "password", Label: "Şifre", Secret: true, Required: true, Type: "password"},
		{Key: "terminalId", Label: "Terminal No", Required: true},
		{Key: "merchantType", Label: "Üye İşyeri Tipi (opsiyonel)", Help: "0 standart, 1 ana bayi, 2 alt bayi; boşsa 0"},
		{Key: "subMerchantId", Label: "Alt Üye İşyeri No (opsiyonel)", Help: "Yalnızca alt bayi için"},
	}
	if a.bank.Live.API == "" {
		fields = append(fields,
			vpos.CredentialField{Key: "apiUrl", Label: "VPOS API URL", Required: true},
			vpos.CredentialField{Key: "mpiUrl", Label: "MPI Enrollment URL", Required: true},
			vpos.CredentialField{Key: "searchUrl", Label: "Sorgu (Search) URL", Required: true})
	} else {
		fields = append(fields,
			vpos.CredentialField{Key: "apiUrl", Label: "Özel VPOS API URL (opsiyonel)"},
			vpos.CredentialField{Key: "mpiUrl", Label: "Özel MPI URL (opsiyonel)"},
			vpos.CredentialField{Key: "searchUrl", Label: "Özel Sorgu URL (opsiyonel)"})
	}
	return vpos.Definition{
		Code: a.bank.Code, Name: a.bank.Name, Group: vpos.GroupBank, Family: "payflex", IssuerKey: a.bank.IssuerKey,
		Description:      a.bank.Name + " Sanal POS (PayFlex VPOS + MPI 3D)",
		CredentialFields: fields,
		Capabilities:     []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: append(append([]string{}, a.bank.Notes...),
			"3D doğrulama sonrası provizyon için kart bilgisi kısa süreliğine (en fazla 3D zaman aşımı kadar) şifreli tutulur ve callback'te silinir.",
			"Puanlı ödeme bu entegrasyonda desteklenmez."),
		ThreeDModels: []string{"3d"}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: a.bank.Color,
	}
}

func (a *Adapter) endpoints(env *vpos.Env) (api, mpi, search string, err error) {
	e := a.bank.Live
	if env.Environment == vpos.EnvTest && a.bank.Test.API != "" {
		e = a.bank.Test
	}
	api, mpi, search = env.Creds.Opt("apiUrl", e.API), env.Creds.Opt("mpiUrl", e.MPI), env.Creds.Opt("searchUrl", e.Search)
	if api == "" || mpi == "" {
		return "", "", "", &vpos.ConfigError{Msg: "VPOS ve MPI URL'leri tanımlı değil"}
	}
	return
}

type acct struct{ mid, pass, tid, mtype, sub string }

func load(env *vpos.Env) (*acct, error) {
	var a acct
	var err error
	if a.mid, err = env.Creds.Req("merchantId"); err != nil {
		return nil, err
	}
	if a.pass, err = env.Creds.Req("password"); err != nil {
		return nil, err
	}
	if a.tid, err = env.Creds.Req("terminalId"); err != nil {
		return nil, err
	}
	a.mtype, a.sub = env.Creds.Opt("merchantType", "0"), env.Creds.Opt("subMerchantId", "")
	return &a, nil
}

var currencyCode = map[vpos.Currency]string{vpos.TRY: "949", vpos.USD: "840", vpos.EUR: "978", vpos.GBP: "826"}

func brandCode(pan string) string {
	switch {
	case strings.HasPrefix(pan, "4"):
		return "100"
	case len(pan) >= 2 && pan[:2] >= "51" && pan[:2] <= "55", strings.HasPrefix(pan, "2"):
		return "200"
	case strings.HasPrefix(pan, "9792"):
		return "300"
	case strings.HasPrefix(pan, "34"), strings.HasPrefix(pan, "37"):
		return "400"
	}
	return "100"
}

func year4(y string) string {
	if len(y) == 2 {
		return "20" + y
	}
	return y
}

func ip(s string) string {
	if s == "" {
		return "127.0.0.1"
	}
	return s
}

func formBody(k, v string) []byte { return []byte(k + "=" + url.QueryEscape(v)) }

var formHeaders = map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

func (a *Adapter) vpos(ctx context.Context, env *vpos.Env, endpoint string, f vpos.Fields) (map[string]any, error) {
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: endpoint, Headers: formHeaders, Body: formBody("prmstr", vpos.XML("VposRequest", f, ""))})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("banka HTTP %d", res.Status)
	}
	m, _, err := vpos.ParseXML(res.Body)
	return m, err
}

func mapResp(m map[string]any, installment int) *vpos.TxResult {
	code := vpos.Get(m, "ResultCode")
	txID := vpos.Get(m, "TransactionId")
	res := vpos.TxResult{Code: code, Message: vpos.Get(m, "ResultDetail"), AuthCode: vpos.Get(m, "AuthCode"), RRN: vpos.Get(m, "Rrn"), ProviderTxID: txID,
		OrderID: vpos.Get(m, "OrderId"), Installment: installment, Raw: vpos.Redact(m), Refs: map[string]string{"transactionId": txID}}
	if res.RRN == "" {
		res.RRN = txID
	}
	switch {
	case code == "0000":
		return vpos.Approved(res)
	case code == "":
		return vpos.Failure(vpos.ErrTechnical, "Bankadan yanıt alınamadı", "", res)
	}
	if isConfigDetail(res.Message) {
		return vpos.Failure(vpos.ErrConfig, res.Message, code, res)
	}
	return vpos.Declined(orDefault(res.Message, "İşlem reddedildi"), code, res)
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// isConfigDetail: üye işyeri/şifre/terminal kaynaklı hatalar kart redlerinden ayrılır.
func isConfigDetail(msg string) bool {
	u := strings.ToUpper(vpos.ASCIIFold(msg))
	for _, k := range []string{"MERCHANT", "ISYERI", "SIFRE", "PASSWORD", "TERMINAL", "YETKISIZ", "UNAUTHORIZED"} {
		if strings.Contains(u, k) {
			return true
		}
	}
	return false
}

func txType(preauth bool) string {
	if preauth {
		return "Auth"
	}
	return "Sale"
}

func (a *Adapter) account(ac *acct) vpos.Fields {
	return vpos.Fields{vpos.F("MerchantId", ac.mid), vpos.F("Password", ac.pass), vpos.F("TerminalNo", ac.tid)}
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if req.Points != nil {
		return vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	}
	api, _, _, err := a.endpoints(env)
	if err != nil {
		return vpos.FromError(err)
	}
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	f := append(a.account(ac),
		vpos.F("TransactionType", txType(req.IsPreauth())), vpos.F("OrderId", req.OrderID), vpos.F("CurrencyAmount", vpos.Decimal(req.Amount)),
		vpos.F("CurrencyCode", currencyCode[req.Currency]), vpos.F("ClientIp", ip(req.Customer.IP)), vpos.F("TransactionDeviceSource", "0"),
		vpos.F("Pan", req.Card.Number), vpos.F("Expiry", year4(req.Card.ExpYear)+req.Card.MM()), vpos.F("Cvv", req.Card.CVV))
	if req.Installment > 1 {
		f = append(f, vpos.F("NumberOfInstallments", fmt.Sprint(req.Installment)))
	}
	m, err := a.vpos(ctx, env, api, f)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, req.Installment)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if req.Points != nil {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	}
	_, mpi, _, err := a.endpoints(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	ac, err := load(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	vid := req.OrderID + "V" // MPI'da benzersiz doğrulama kimliği; callback'te state ile eşleştirilir
	form := url.Values{
		"MerchantId": {ac.mid}, "MerchantPassword": {ac.pass}, "MerchantType": {ac.mtype}, "PurchaseAmount": {vpos.Decimal(req.Amount)},
		"VerifyEnrollmentRequestId": {vid}, "Currency": {currencyCode[req.Currency]}, "SuccessUrl": {req.CallbackURL}, "FailureUrl": {req.CallbackURL},
		"Pan": {req.Card.Number}, "ExpiryDate": {req.Card.YY() + req.Card.MM()}, "BrandName": {brandCode(req.Card.Number)}, "IsRecurring": {"false"},
	}
	if req.Installment > 1 {
		form.Set("InstallmentCount", fmt.Sprint(req.Installment))
	}
	if ac.mtype == "2" && ac.sub != "" {
		form.Set("SubMerchantId", ac.sub)
	}
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: mpi, Headers: formHeaders, Body: []byte(form.Encode())})
	if err != nil {
		return nil, vpos.FromError(err)
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil || res.Status >= 500 {
		return nil, vpos.Failure(vpos.ErrTechnical, "MPI yanıtı çözümlenemedi", "MPI_PARSE", vpos.TxResult{})
	}
	v := vpos.GetMap(m, "Message", "VERes")
	switch vpos.Get(v, "Status") {
	case "Y":
	case "N":
		return nil, vpos.Failure(vpos.Err3DSFailed, "Kart 3D Secure programına dahil değil", "3DS_NOT_ENROLLED", vpos.TxResult{Raw: vpos.Redact(m)})
	case "E":
		return nil, vpos.Failure(vpos.ErrTechnical, orDefault(vpos.Get(m, "ErrorMessage"), "MPI hatası"), orDefault(vpos.Get(m, "MessageErrorCode"), "MPI_E"), vpos.TxResult{Raw: vpos.Redact(m)})
	default:
		return nil, vpos.Failure(vpos.ErrTechnical, "3D doğrulama başlatılamadı", "MPI_"+orDefault(vpos.Get(v, "Status"), "NA"), vpos.TxResult{Raw: vpos.Redact(m)})
	}
	acs := vpos.Get(v, "ACSUrl")
	if acs == "" || vpos.Get(v, "PaReq") == "" {
		return nil, vpos.Failure(vpos.ErrTechnical, "ACS bilgisi alınamadı", "MPI_NO_ACS", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	fields := map[string]string{"PaReq": vpos.Get(v, "PaReq"), "TermUrl": vpos.Get(v, "TermUrl"), "MD": vpos.Get(v, "MD")}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: acs, Method: "POST", Fields: fields}, State: map[string]string{"vid": vid}, NeedsCard: true}, nil
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	raw := vpos.RedactStrings(cb)
	if cb["Status"] != "Y" {
		return vpos.Failure(vpos.Err3DSFailed, orDefault(cb["ErrorMessage"], "3D doğrulama başarısız (Status="+orDefault(cb["Status"], "NA")+")"), "3D_"+orDefault(cb["ErrorCode"], orDefault(cb["Status"], "NA")), vpos.TxResult{Raw: raw})
	}
	if want := state["vid"]; want == "" || cb["VerifyEnrollmentRequestId"] != want {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama kimliği eşleşmiyor", "VID_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if req.Card.Number == "" {
		return vpos.Failure(vpos.ErrTechnical, "Provizyon için kart bilgisi bulunamadı", "NO_CARD", vpos.TxResult{Raw: raw})
	}
	api, _, _, err := a.endpoints(env)
	if err != nil {
		return vpos.FromError(err)
	}
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	f := append(a.account(ac),
		vpos.F("TransactionType", txType(req.IsPreauth())), vpos.F("TransactionId", req.OrderID), vpos.F("CurrencyAmount", vpos.Decimal(req.Amount)),
		vpos.F("CurrencyCode", currencyCode[req.Currency]), vpos.F("ECI", cb["Eci"]), vpos.F("CAVV", cb["Cavv"]), vpos.F("MpiTransactionId", cb["VerifyEnrollmentRequestId"]),
		vpos.F("OrderId", req.OrderID), vpos.F("ClientIp", ip(req.Customer.IP)), vpos.F("TransactionDeviceSource", "0"),
		vpos.F("CardHoldersName", req.Card.Holder), vpos.F("Cvv", req.Card.CVV), vpos.F("Pan", req.Card.Number), vpos.F("Expiry", year4(req.Card.ExpYear)+req.Card.MM()))
	if req.Installment > 1 {
		f = append(f, vpos.F("NumberOfInstallments", fmt.Sprint(req.Installment)))
	}
	m, err := a.vpos(ctx, env, api, f)
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResp(m, req.Installment)
	res.Raw["3d"] = raw
	return res
}

func (a *Adapter) followUp(ctx context.Context, env *vpos.Env, kind string, refs map[string]string, clientIP string, amount int64, cur vpos.Currency, withTerminal bool) *vpos.TxResult {
	api, _, _, err := a.endpoints(env)
	if err != nil {
		return vpos.FromError(err)
	}
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	var f vpos.Fields
	if withTerminal {
		f = a.account(ac)
	} else {
		f = vpos.Fields{vpos.F("MerchantId", ac.mid), vpos.F("Password", ac.pass)}
	}
	f = append(f, vpos.F("TransactionType", kind), vpos.F("ReferenceTransactionId", refs["transactionId"]))
	if amount > 0 {
		f = append(f, vpos.F("CurrencyAmount", vpos.Decimal(amount)))
		if withTerminal {
			f = append(f, vpos.F("CurrencyCode", currencyCode[cur]))
		}
	}
	f = append(f, vpos.F("ClientIp", ip(clientIP)))
	m, err := a.vpos(ctx, env, api, f)
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResp(m, 0)
	if res.Approved() && res.Refs["transactionId"] == "" {
		res.Refs["transactionId"] = refs["transactionId"]
	}
	return res
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Capture", req.Refs, req.CustomerIP, req.Amount, req.Currency, true)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Cancel", req.Refs, req.CustomerIP, 0, req.Currency, false)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Refund", req.Refs, req.CustomerIP, req.Amount, req.Currency, false)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	unknown := func(r *vpos.TxResult) *vpos.SearchResult {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	_, _, search, err := a.endpoints(env)
	if err == nil && search == "" {
		err = &vpos.ConfigError{Msg: "Sorgu (Search) URL'si tanımlı değil"}
	}
	if err != nil {
		return unknown(vpos.FromError(err))
	}
	ac, err := load(env)
	if err != nil {
		return unknown(vpos.FromError(err))
	}
	body := vpos.XML("SearchRequest", vpos.Fields{
		vpos.F("MerchantCriteria", vpos.Fields{vpos.F("HostMerchantId", ac.mid), vpos.F("MerchantPassword", ac.pass)}),
		vpos.F("TransactionCriteria", vpos.Fields{vpos.F("TransactionId", req.Refs["transactionId"]), vpos.F("OrderId", req.OrderID), vpos.F("AuthCode", "")}),
	}, "")
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: search, Headers: formHeaders, Body: formBody("prmstr", body)})
	if err != nil {
		return unknown(vpos.FromError(err))
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil || res.Status >= 500 {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrTechnical, Message: "Sorgu yanıtı çözümlenemedi"}
	}
	info := vpos.GetMap(m, "ResponseInfo")
	if code := vpos.Get(info, "ResponseCode"); code != "0000" {
		msg := vpos.Get(info, "ResponseMessage")
		if isConfigDetail(msg) {
			return &vpos.SearchResult{State: vpos.SearchUnknown, Code: code, Message: msg, ErrorKind: vpos.ErrConfig, Raw: vpos.Redact(m)}
		}
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: msg, Raw: vpos.Redact(m)}
	}
	var items []map[string]any
	switch t := vpos.GetMap(m, "TransactionSearchResultInfo")["TransactionSearchResultInfo"].(type) {
	case map[string]any:
		items = []map[string]any{t}
	case []any:
		for _, e := range t {
			if mm, ok := e.(map[string]any); ok {
				items = append(items, mm)
			}
		}
	}
	if len(items) == 0 {
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Raw: vpos.Redact(m)}
	}
	it := items[0]
	for _, c := range items { // ilk satış/provizyon kaydını temel al
		if t := vpos.Get(c, "TransactionType"); t == "Sale" || t == "Auth" {
			it = c
			break
		}
	}
	state := vpos.SearchApproved
	switch {
	case vpos.Get(it, "ResultCode") != "0000":
		state = vpos.SearchDeclined
	case vpos.Get(it, "IsCanceled") == "true" || vpos.Get(it, "IsReversed") == "true":
		state = vpos.SearchCancelled
	case vpos.Get(it, "IsRefunded") == "true":
		state = vpos.SearchRefunded
	case vpos.Get(it, "TransactionType") == "Auth":
		state = vpos.SearchPreauth
	}
	amt := vpos.Get(it, "CurrencyAmount")
	if amt == "" {
		amt = vpos.Get(it, "Amount")
	}
	return &vpos.SearchResult{Found: true, State: state, Amount: vpos.ParseMinor(amt), Code: vpos.Get(it, "HostResultCode"), Message: vpos.Get(it, "ResponseMessage"),
		AuthCode: vpos.Get(it, "AuthCode"), RRN: vpos.Get(it, "Rrn"), Raw: vpos.Redact(m)}
}
