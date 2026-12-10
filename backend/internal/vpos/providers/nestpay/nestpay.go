// Package nestpay, NestPay (Asseco / EST) altyapısını kullanan bankaların ortak bağdaştırıcısıdır:
// İş Bankası, Akbank (Asseco), Halkbank, Ziraat (Asseco), TEB, Şekerbank, Anadolubank ...
//
// API: XML "CC5Request" (ISO-8859-9). 3D: hashAlgorithm=ver3 (SHA-512 → base64), storetype=3d_pay | 3d.
package nestpay

import (
	"context"
	"fmt"
	"strings"

	"paymentgateway/internal/vpos"
)

// Bank, aynı protokolü konuşan bir bankanın farklarını taşır.
type Bank struct {
	Code      string
	Name      string
	IssuerKey string
	Live      Endpoints
	Test      Endpoints // boşsa Asseco ortak test ortamı
	// PointField, puanla ödemede NestPay <Extra> alan adıdır (Payten dokümanındaki banka örneklerine göre).
	PointField string
	Color      string
	Notes      []string
}

type Endpoints struct{ API, Gate string }

var assecoTest = Endpoints{
	API:  "https://entegrasyon.asseco-see.com.tr/fim/api",
	Gate: "https://entegrasyon.asseco-see.com.tr/fim/est3Dgate",
}

// Adapter tek bir NestPay bankasını temsil eder.
type Adapter struct{ bank Bank }

func New(b Bank) *Adapter { return &Adapter{bank: b} }

func (a *Adapter) Definition() vpos.Definition {
	caps := []vpos.Capability{
		vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch,
	}
	notes := append([]string{}, a.bank.Notes...)
	if a.bank.PointField != "" {
		caps = append(caps, vpos.CapPointsSale, vpos.CapPointsRefund)
		notes = append(notes, "Puanla ödeme <Extra><"+a.bank.PointField+"> alanıyla gönderilir; puan iadesi banka tarafından otomatik yapılır. Puan sorgulama NestPay API'sinde standart değildir.")
	} else {
		notes = append(notes, "Bu bankada puanla ödeme tanımlı değil.")
	}
	return vpos.Definition{
		Code: a.bank.Code, Name: a.bank.Name, Group: vpos.GroupBank, Family: "nestpay", IssuerKey: a.bank.IssuerKey,
		Description: a.bank.Name + " Sanal POS (NestPay / Asseco altyapısı)",
		CredentialFields: []vpos.CredentialField{
			{Key: "clientId", Label: "Mağaza No (ClientId)", Required: true, Placeholder: "700655000200"},
			{Key: "username", Label: "API Kullanıcı Adı", Required: true, Help: "Bankanın verdiği API kullanıcısı (Name)"},
			{Key: "password", Label: "API Kullanıcı Şifresi", Secret: true, Required: true, Type: "password"},
			{Key: "storeKey", Label: "3D Store Key", Secret: true, Required: true, Type: "password", Help: "3D Secure için mağaza anahtarı"},
			{Key: "threeDModel", Label: "3D Modeli", Type: "select", Default: "3d_pay", Options: []vpos.FieldOption{
				{Value: "3d_pay", Label: "3D Pay (banka tahsilatı tamamlar)"},
				{Value: "3d", Label: "3D Secure (sonrasında provizyon çağrısı)"},
			}},
			{Key: "apiUrl", Label: urlLabel("API URL", a.bank), Required: a.bank.Live.API == "", Help: "Bankanın entegrasyon dokümanındaki API adresi", Placeholder: "https://.../fim/api"},
			{Key: "gateUrl", Label: urlLabel("3D Gate URL", a.bank), Required: a.bank.Live.Gate == "", Placeholder: "https://.../fim/est3Dgate"},
		},
		Capabilities: caps, Notes: notes, DocsURL: "https://www.asseco-see.com.tr",
		ThreeDModels: []string{"3d_pay", "3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: a.bank.Color,
	}
}

func urlLabel(name string, b Bank) string {
	if b.Live.API == "" {
		return name
	}
	return name + " (opsiyonel)"
}

// urls çalışma ortamına göre uç noktaları seçer; müşteri özel URL girdiyse o önceliklidir.
func (a *Adapter) urls(env *vpos.Env) (Endpoints, error) {
	e := a.bank.Live
	if env.Environment == vpos.EnvTest {
		e = a.bank.Test
		if e.API == "" {
			e = assecoTest
		}
	}
	out := Endpoints{API: env.Creds.Opt("apiUrl", e.API), Gate: env.Creds.Opt("gateUrl", e.Gate)}
	if out.API == "" || out.Gate == "" {
		return out, &vpos.ConfigError{Msg: "Bu banka için API ve 3D Gate URL'leri girilmelidir"}
	}
	return out, nil
}

func (a *Adapter) account(env *vpos.Env) (vpos.Fields, error) {
	user, err := env.Creds.Req("username")
	if err != nil {
		return nil, err
	}
	pass, err := env.Creds.Req("password")
	if err != nil {
		return nil, err
	}
	cid, err := env.Creds.Req("clientId")
	if err != nil {
		return nil, err
	}
	return vpos.Fields{vpos.F("Name", user), vpos.F("Password", pass), vpos.F("ClientId", cid)}, nil
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, body vpos.Fields) (map[string]any, error) {
	acct, err := a.account(env)
	if err != nil {
		return nil, err
	}
	ep, err := a.urls(env)
	if err != nil {
		return nil, err
	}
	xml := vpos.XML("CC5Request", append(acct, body...), `<?xml version="1.0" encoding="ISO-8859-9"?>`)
	res, err := env.Do(ctx, vpos.HTTPRequest{
		URL: ep.API, Headers: map[string]string{"Content-Type": "application/xml; charset=ISO-8859-9"}, Body: vpos.EncodeLatin5(xml),
	})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("banka HTTP %d", res.Status)
	}
	m, _, err := vpos.ParseXML(res.Body)
	return m, err
}

// mapResponse CC5Response -> TxResult.
func mapResponse(r map[string]any, installment int) *vpos.TxResult {
	proc := vpos.Get(r, "ProcReturnCode")
	extra := vpos.GetMap(r, "Extra")
	res := vpos.TxResult{
		Code: proc, Message: firstNonEmpty(vpos.Get(r, "ErrMsg"), vpos.Get(r, "Response")), AuthCode: vpos.Get(r, "AuthCode"),
		RRN: vpos.Get(r, "HostRefNum"), ProviderTxID: vpos.Get(r, "TransId"), OrderID: vpos.Get(r, "OrderId"), Installment: installment,
		Refs: map[string]string{"transId": vpos.Get(r, "TransId"), "hostRefNum": vpos.Get(r, "HostRefNum"), "orderId": vpos.Get(r, "OrderId")},
		Raw:  vpos.Redact(r),
	}
	if vpos.Get(r, "Response") == "Approved" && proc == "00" {
		return vpos.Approved(res)
	}
	if vpos.Get(r, "Response") == "Error" && proc == "" {
		return vpos.Failure(vpos.ErrTechnical, firstNonEmpty(vpos.Get(r, "ErrMsg"), "Bilinmeyen hata"), vpos.Get(extra, "ERRORCODE"), res)
	}
	errCode := firstNonEmpty(vpos.Get(extra, "ERRORCODE"), proc)
	if isAuthError(errCode, vpos.Get(r, "ErrMsg")) {
		return vpos.Failure(vpos.ErrConfig, firstNonEmpty(vpos.Get(r, "ErrMsg"), "Kimlik doğrulama hatası"), errCode, res)
	}
	return vpos.Declined(firstNonEmpty(vpos.Get(r, "ErrMsg"), "İşlem reddedildi"), errCode, res)
}

// isAuthError NestPay'in üye işyeri kimlik/yetki hatalarını (CORE-2xxx / "Authentication failure") ayırt eder.
func isAuthError(code, msg string) bool {
	if !strings.HasPrefix(code, "CORE-") && !strings.HasPrefix(code, "ERR-") {
		return false
	}
	m := strings.ToLower(msg)
	return strings.Contains(m, "authent") || strings.Contains(m, "user") || strings.Contains(m, "password") || strings.Contains(m, "client") ||
		strings.Contains(m, "merchant") || strings.Contains(m, "kullanıcı") || strings.Contains(m, "şifre")
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func txType(preauth bool) string {
	if preauth {
		return "PreAuth"
	}
	return "Auth"
}

func installmentStr(n int) string {
	if n > 1 {
		return vpos.MinorStr(int64(n))
	}
	return ""
}

func validate(def vpos.Definition, req *vpos.PaymentRequest) error {
	if req.Amount <= 0 {
		return &vpos.ConfigError{Msg: "Geçersiz tutar"}
	}
	if req.Installment < 1 || req.Installment > def.MaxInstallment {
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	if req.Points != nil && !def.Has(vpos.CapPointsSale) {
		return &vpos.ConfigError{Msg: "Bu banka puanla ödemeyi desteklemiyor"}
	}
	return nil
}

// Sale: nonsecure satış / ön provizyon.
func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(a.Definition(), req); err != nil {
		return vpos.FromError(err)
	}
	body := vpos.Fields{
		vpos.F("Type", txType(req.IsPreauth())),
		vpos.F("IPAddress", req.Customer.IP),
		vpos.F("Email", nilIfEmpty(req.Customer.Email)),
		vpos.F("OrderId", req.OrderID),
		vpos.F("Total", vpos.Decimal(req.Amount)),
		vpos.F("Currency", vpos.ISONum(req.Currency)),
		vpos.F("Taksit", installmentStr(req.Installment)),
		vpos.F("Number", req.Card.Number),
		vpos.F("Expires", req.Card.MM()+"/"+req.Card.YY()),
		vpos.F("Cvv2Val", req.Card.CVV),
		vpos.F("Mode", "P"),
	}
	if req.Points != nil {
		body = append(body, vpos.F("Extra", vpos.Fields{vpos.F(a.bank.PointField, vpos.Decimal(req.Points.Amount))}))
	}
	m, err := a.call(ctx, env, body)
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResponse(m, req.Installment)
	if req.Points != nil && res.Approved() {
		res.PointsUsed = req.Points.Amount
	}
	return res
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Hash3D NestPay ver3 hash: anahtarlar doğal/harf-duyarsız sıralanır, "|" ile birleştirilir, sona storeKey eklenir; SHA-512 base64.
func Hash3D(fields map[string]string, storeKey string) string {
	subset := map[string]string{}
	for k, v := range fields {
		switch strings.ToLower(k) {
		case "hash", "encoding", "nationalidno":
			continue
		}
		subset[k] = v
	}
	esc := func(v string) string {
		v = strings.ReplaceAll(v, `\`, `\\`)
		return strings.ReplaceAll(v, "|", `\|`)
	}
	keys := vpos.SortedKeys(subset, vpos.NatCaseCompare)
	parts := make([]string, 0, len(keys)+1)
	for _, k := range keys {
		parts = append(parts, esc(subset[k]))
	}
	parts = append(parts, esc(storeKey))
	return vpos.SHA512B64(strings.Join(parts, "|"))
}

// Begin3DS bankanın 3D geçidine gidecek formu hazırlar.
func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(a.Definition(), &req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	clientID, err := env.Creds.Req("clientId")
	if err != nil {
		return nil, vpos.FromError(err)
	}
	storeKey, err := env.Creds.Req("storeKey")
	if err != nil {
		return nil, vpos.FromError(err)
	}
	model := "3d_pay"
	if env.Creds.Opt("threeDModel", "3d_pay") == "3d" {
		model = "3d"
	}
	lang := req.Lang
	if lang == "" {
		lang = "tr"
	}
	f := map[string]string{
		"hashAlgorithm":                   "ver3",
		"clientid":                        clientID,
		"storetype":                       model,
		"amount":                          vpos.Decimal(req.Amount),
		"oid":                             req.OrderID,
		"okUrl":                           req.CallbackURL,
		"failUrl":                         req.CallbackURL,
		"rnd":                             vpos.RandomAlnum(24),
		"lang":                            lang,
		"currency":                        vpos.ISONum(req.Currency),
		"TranType":                        txType(req.IsPreauth()),
		"pan":                             req.Card.Number,
		"Ecom_Payment_Card_ExpDate_Month": req.Card.MM(),
		"Ecom_Payment_Card_ExpDate_Year":  req.Card.YY(),
		"cv2":                             req.Card.CVV,
	}
	if req.Installment > 1 {
		f["taksit"] = installmentStr(req.Installment)
	}
	if n := vpos.ASCIIFold(req.Customer.Name); n != "" {
		f["BillToName"] = n
	}
	if req.Customer.Email != "" {
		f["email"] = req.Customer.Email
	}
	if req.Points != nil && a.bank.PointField != "" {
		f[a.bank.PointField] = vpos.Decimal(req.Points.Amount)
	}
	f["hash"] = Hash3D(f, storeKey)
	ep, err := a.urls(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	return &vpos.ThreeDSBegin{
		Init:  vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: ep.Gate, Method: "POST", Fields: f},
		State: map[string]string{"model": model},
	}, nil
}

// Complete3DS bankanın callback'ini doğrular ve (3d modelinde) provizyonu tamamlar.
func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	storeKey, err := env.Creds.Req("storeKey")
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	got := firstNonEmpty(cb["HASH"], cb["hash"])
	if got == "" || !vpos.SafeEqual(Hash3D(cb, storeKey), got) {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama imzası (hash) geçersiz", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["oid"] != "" && cb["oid"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "Sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if md := cb["mdStatus"]; md != "1" {
		msg := firstNonEmpty(cb["mdErrorMsg"], "3D doğrulama başarısız (mdStatus="+md+")")
		return vpos.Failure(vpos.Err3DSFailed, msg, "MD_"+firstNonEmpty(md, "NA"), vpos.TxResult{Raw: raw})
	}
	if state["model"] == "3d_pay" || cb["storetype"] == "3d_pay" {
		if cb["Response"] == "Approved" && cb["ProcReturnCode"] == "00" {
			return vpos.Approved(vpos.TxResult{
				Code: "00", Message: "Approved", AuthCode: cb["AuthCode"], RRN: cb["HostRefNum"], ProviderTxID: cb["TransId"], OrderID: cb["oid"],
				Installment: req.Installment, Raw: raw,
				Refs: map[string]string{"transId": cb["TransId"], "hostRefNum": cb["HostRefNum"], "orderId": firstNonEmpty(cb["oid"], req.OrderID)},
			})
		}
		return vpos.Declined(firstNonEmpty(cb["ErrMsg"], "İşlem reddedildi"), cb["ProcReturnCode"], vpos.TxResult{Raw: raw})
	}
	m, err := a.call(ctx, env, vpos.Fields{
		vpos.F("Type", txType(req.IsPreauth())),
		vpos.F("IPAddress", req.Customer.IP),
		vpos.F("OrderId", req.OrderID),
		vpos.F("Total", vpos.Decimal(req.Amount)),
		vpos.F("Currency", vpos.ISONum(req.Currency)),
		vpos.F("Taksit", installmentStr(req.Installment)),
		vpos.F("Number", cb["md"]),
		vpos.F("PayerTxnId", cb["xid"]),
		vpos.F("PayerSecurityLevel", cb["eci"]),
		vpos.F("PayerAuthenticationCode", cb["cavv"]),
		vpos.F("Mode", "P"),
	})
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResponse(m, req.Installment)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	body := vpos.Fields{vpos.F("Type", "PostAuth"), vpos.F("OrderId", req.OrderID), vpos.F("Total", vpos.Decimal(req.Amount))}
	if req.Amount < req.OriginalAmount {
		body = append(body, vpos.F("Extra", vpos.Fields{vpos.F("PREAMT", vpos.Decimal(req.OriginalAmount))}))
	}
	m, err := a.call(ctx, env, body)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResponse(m, 0)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	m, err := a.call(ctx, env, vpos.Fields{vpos.F("Type", "Void"), vpos.F("OrderId", req.OrderID)})
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResponse(m, 0)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	m, err := a.call(ctx, env, vpos.Fields{
		vpos.F("Type", "Credit"), vpos.F("OrderId", req.OrderID), vpos.F("Total", vpos.Decimal(req.Amount)), vpos.F("Currency", vpos.ISONum(req.Currency)),
	})
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResponse(m, 0)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	m, err := a.call(ctx, env, vpos.Fields{vpos.F("OrderId", req.OrderID), vpos.F("Extra", vpos.Fields{vpos.F("ORDERSTATUS", "QUERY")})})
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	proc := vpos.Get(m, "ProcReturnCode")
	if proc != "00" {
		code := firstNonEmpty(vpos.Get(vpos.GetMap(m, "Extra"), "ERRORCODE"), proc)
		if isAuthError(code, vpos.Get(m, "ErrMsg")) {
			return &vpos.SearchResult{State: vpos.SearchUnknown, Code: code, Message: vpos.Get(m, "ErrMsg"), ErrorKind: vpos.ErrConfig, Raw: vpos.Redact(m)}
		}
		// Sipariş bulunamadı: kayıt yok (işlem gerçekleşmemiş).
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: vpos.Get(m, "ErrMsg"), Raw: vpos.Redact(m)}
	}
	e := vpos.GetMap(m, "Extra")
	stat, charge := vpos.Get(e, "TRANS_STAT"), vpos.Get(e, "CHARGE_TYPE_CD")
	orig := vpos.ParseMinor(vpos.Get(e, "ORIG_TRANS_AMT"))
	capStr := vpos.Get(e, "CAPTURE_AMT")
	state := vpos.SearchUnknown
	switch stat {
	case "V", "CNCL":
		state = vpos.SearchCancelled
	case "C":
		if charge == "C" {
			state = vpos.SearchRefunded
		} else {
			state = vpos.SearchApproved
		}
	case "S":
		state = vpos.SearchApproved
	case "A":
		if capStr == "" {
			state = vpos.SearchPreauth
		} else {
			state = vpos.SearchApproved
		}
	case "PN":
		state = vpos.SearchPending
	case "D", "ERR":
		state = vpos.SearchDeclined
	}
	return &vpos.SearchResult{
		Found: true, State: state, Amount: orig, Code: proc, AuthCode: vpos.Get(e, "AUTH_CODE"), RRN: vpos.Get(e, "HOST_REF_NUM"), Raw: vpos.Redact(m),
	}
}
