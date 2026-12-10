// Package intervpos, DenizBank InterVPOS bağdaştırıcısıdır.
// API: form-encoded POST; yanıt "Anahtar=Değer;;Anahtar=Değer" biçimindedir.
// 3D: SecureType=3DPay (banka tahsil eder) ya da 3DModel; hash = base64(SHA1(...)); dönüş imzası HASHPARAMS ile doğrulanır.
package intervpos

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "denizbank", Name: "DenizBank", Group: vpos.GroupBank, Family: "intervpos", IssuerKey: "denizbank",
		Description: "DenizBank Sanal POS (InterVPOS)",
		CredentialFields: []vpos.CredentialField{
			{Key: "shopCode", Label: "Üye İşyeri No (ShopCode)", Required: true},
			{Key: "userCode", Label: "Kullanıcı Kodu (UserCode)", Required: true},
			{Key: "userPass", Label: "Kullanıcı Şifresi (UserPass)", Secret: true, Required: true, Type: "password"},
			{Key: "storeKey", Label: "3D Store Key", Secret: true, Required: true, Type: "password"},
			{Key: "threeDModel", Label: "3D Modeli", Type: "select", Default: "3DPay", Options: []vpos.FieldOption{
				{Value: "3DPay", Label: "3D Pay (banka tahsilatı tamamlar)"}, {Value: "3DModel", Label: "3D Model (sonrasında provizyon çağrısı)"},
			}},
			{Key: "apiUrl", Label: "Özel API/3D URL (opsiyonel)"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes:        []string{"Bonus (puan) işlemleri InterVPOS'ta bankaya özel alanlarla yapılır; bu sürümde desteklenmez."},
		ThreeDModels: []string{"3DPay", "3DModel"}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#0057b8",
	}
}

func endpoint(env *vpos.Env) string {
	def := "https://inter-vpos.com.tr/mpi/Default.aspx"
	if env.Environment == vpos.EnvTest {
		def = "https://test.inter-vpos.com.tr/mpi/Default.aspx"
	}
	return env.Creds.Opt("apiUrl", def)
}

type acct struct{ shop, user, pass, key string }

func load(env *vpos.Env, needKey bool) (*acct, error) {
	var a acct
	var err error
	if a.shop, err = env.Creds.Req("shopCode"); err != nil {
		return nil, err
	}
	if a.user, err = env.Creds.Req("userCode"); err != nil {
		return nil, err
	}
	if a.pass, err = env.Creds.Req("userPass"); err != nil {
		return nil, err
	}
	if needKey {
		if a.key, err = env.Creds.Req("storeKey"); err != nil {
			return nil, err
		}
	}
	return &a, nil
}

func (a *acct) base() map[string]string {
	return map[string]string{"UserCode": a.user, "UserPass": a.pass, "ShopCode": a.shop}
}

// parseResponse "a=b;;c=d" biçimini ayrıştırır.
func parseResponse(s string) (map[string]string, error) {
	out := map[string]string{}
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "<") {
		return nil, fmt.Errorf("beklenmeyen yanıt: %.80q", s)
	}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' }) {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = v
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("yanıt ayrıştırılamadı")
	}
	return out, nil
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, form map[string]string) (map[string]string, error) {
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: endpoint(env), Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, Body: []byte(vpos.FormEncode(form))})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("banka HTTP %d", res.Status)
	}
	return parseResponse(res.Body)
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func inst(n int) string {
	if n > 1 {
		return vpos.MinorStr(int64(n))
	}
	return ""
}

func mapResp(m map[string]string, installment int) *vpos.TxResult {
	code := m["ProcReturnCode"]
	res := vpos.TxResult{Code: first(code, m["ErrorCode"]), Message: m["ErrorMessage"], AuthCode: m["AuthCode"], RRN: m["HostRefNum"], ProviderTxID: m["TransId"],
		OrderID: m["OrderId"], Installment: installment, Raw: vpos.RedactStrings(m),
		Refs: map[string]string{"orderId": m["OrderId"], "transId": m["TransId"]}}
	if code == "00" {
		return vpos.Approved(res)
	}
	if code == "" {
		return vpos.Failure(vpos.ErrTechnical, first(res.Message, "Bankadan yanıt alınamadı"), res.Code, res)
	}
	msg := strings.ToLower(res.Message)
	if strings.Contains(msg, "kullanici") || strings.Contains(msg, "kullanıcı") || strings.Contains(msg, "sifre") || strings.Contains(msg, "şifre") || strings.Contains(msg, "shopcode") || strings.Contains(msg, "yetki") {
		return vpos.Failure(vpos.ErrConfig, res.Message, res.Code, res)
	}
	return vpos.Declined(first(res.Message, "İşlem reddedildi"), res.Code, res)
}

func txType(preauth bool) string {
	if preauth {
		return "PreAuth"
	}
	return "Auth"
}

// cardTypeCode InterVPOS kart türü: 0 Visa, 1 MasterCard, 2 Amex, 3 Troy ("" = belirsiz).
func cardTypeCode(brand, pan string) string {
	b := strings.ToLower(brand)
	switch {
	case b == "visa" || (b == "" && strings.HasPrefix(pan, "4")):
		return "0"
	case b == "mastercard" || b == "maestro" || (b == "" && (strings.HasPrefix(pan, "5") || strings.HasPrefix(pan, "2"))):
		return "1"
	case b == "amex":
		return "2"
	case b == "troy" || strings.HasPrefix(pan, "9792"):
		return "3"
	}
	return ""
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if req.Points != nil {
		return vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	}
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	f := ac.base()
	f["TxnType"], f["SecureType"], f["OrderId"] = txType(req.IsPreauth()), "NonSecure", req.OrderID
	f["PurchAmount"], f["Currency"], f["InstallmentCount"] = vpos.Decimal(req.Amount), vpos.ISONum(req.Currency), inst(req.Installment)
	f["MOTO"], f["Lang"] = "0", "tr"
	if ct := cardTypeCode(req.CardInfo.Brand, req.Card.Number); ct != "" {
		f["CardType"] = ct
	}
	f["Pan"], f["Expiry"], f["Cvv2"] = req.Card.Number, req.Card.MM()+req.Card.YY(), req.Card.CVV
	m, err := a.call(ctx, env, f)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, req.Installment)
}

func hash3D(f map[string]string, key string) string {
	return vpos.SHA1B64(f["ShopCode"] + f["OrderId"] + f["PurchAmount"] + f["OkUrl"] + f["FailUrl"] + f["TxnType"] + f["InstallmentCount"] + f["Rnd"] + key)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if req.Points != nil {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	}
	ac, err := load(env, true)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	model := env.Creds.Opt("threeDModel", "3DPay")
	if model != "3DModel" {
		model = "3DPay"
	}
	lang := "tr"
	if req.Lang == "en" {
		lang = "en"
	}
	f := map[string]string{
		"ShopCode": ac.shop, "TxnType": txType(req.IsPreauth()), "SecureType": model, "PurchAmount": vpos.Decimal(req.Amount), "OrderId": req.OrderID,
		"OkUrl": req.CallbackURL, "FailUrl": req.CallbackURL, "Rnd": vpos.RandomAlnum(20), "Lang": lang, "Currency": vpos.ISONum(req.Currency),
		"InstallmentCount": inst(req.Installment), "Pan": req.Card.Number, "Expiry": req.Card.MM() + req.Card.YY(), "Cvv2": req.Card.CVV,
	}
	f["CardType"] = cardTypeCode(req.CardInfo.Brand, req.Card.Number)
	f["Hash"] = hash3D(f, ac.key)
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: endpoint(env), Method: "POST", Fields: f}, State: map[string]string{"model": model}}, nil
}

// verifyHash: base64(SHA1(HASHPARAMS'taki alanların değerleri + storeKey)).
func verifyHash(cb map[string]string, key string) bool {
	params, got := cb["HASHPARAMS"], cb["HASH"]
	if params == "" || got == "" {
		return false
	}
	var b strings.Builder
	for _, name := range strings.Split(params, ":") {
		if name = strings.TrimSpace(name); name != "" {
			b.WriteString(cb[name])
		}
	}
	b.WriteString(key)
	return vpos.SafeEqual(vpos.SHA1B64(b.String()), got)
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	ac, err := load(env, true)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if !verifyHash(cb, ac.key) {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama imzası (hash) geçersiz", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["OrderId"] != "" && cb["OrderId"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "Sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if s := cb["3DStatus"]; s != "1" && s != "2" && s != "3" && s != "4" {
		return vpos.Failure(vpos.Err3DSFailed, first(cb["ErrorMessage"], "3D doğrulama başarısız (3DStatus="+s+")"), "3D_"+first(s, "NA"), vpos.TxResult{Raw: raw})
	}
	if state["model"] == "3DModel" {
		f := ac.base()
		f["TxnType"], f["SecureType"], f["OrderId"] = txType(req.IsPreauth()), "NonSecure", req.OrderID
		f["PurchAmount"], f["Currency"], f["InstallmentCount"] = vpos.Decimal(req.Amount), vpos.ISONum(req.Currency), inst(req.Installment)
		f["MD"], f["PayerTxnId"], f["Eci"], f["PayerAuthenticationCode"], f["MOTO"], f["Lang"] = cb["MD"], cb["PayerTxnId"], cb["Eci"], cb["PayerAuthenticationCode"], "0", "tr"
		m, err := a.call(ctx, env, f)
		if err != nil {
			return vpos.FromError(err)
		}
		return mapResp(m, req.Installment)
	}
	res := vpos.TxResult{Code: first(cb["ProcReturnCode"], cb["ErrorCode"]), Message: cb["ErrorMessage"], AuthCode: cb["AuthCode"], RRN: cb["HostRefNum"], ProviderTxID: cb["TransId"],
		OrderID: cb["OrderId"], Installment: req.Installment, Raw: raw, Refs: map[string]string{"orderId": req.OrderID, "transId": cb["TransId"]}}
	if cb["ProcReturnCode"] == "00" {
		return vpos.Approved(res)
	}
	return vpos.Declined(first(res.Message, "İşlem reddedildi"), res.Code, res)
}

func (a *Adapter) followUp(ctx context.Context, env *vpos.Env, txn, orderID string, amount int64, cur vpos.Currency) *vpos.TxResult {
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	f := ac.base()
	f["TxnType"], f["SecureType"], f["OrgOrderId"], f["orgOrderId"], f["MOTO"], f["Lang"] = txn, "NonSecure", orderID, orderID, "0", "tr"
	if amount > 0 {
		f["PurchAmount"], f["Currency"] = vpos.Decimal(amount), vpos.ISONum(cur)
	}
	m, err := a.call(ctx, env, f)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, 0)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "PostAuth", req.OrderID, req.Amount, req.Currency)
}
func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Void", req.OrderID, 0, req.Currency)
}
func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "Refund", req.OrderID, req.Amount, req.Currency)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	ac, err := load(env, false)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	f := ac.base()
	f["TxnType"], f["SecureType"], f["OrgOrderId"], f["orgOrderId"], f["Lang"] = "StatusHistory", "NonSecure", req.OrderID, req.OrderID, "tr"
	m, err := a.call(ctx, env, f)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	if m["ProcReturnCode"] != "00" {
		msg := strings.ToLower(m["ErrorMessage"])
		if strings.Contains(msg, "kullanici") || strings.Contains(msg, "sifre") || strings.Contains(msg, "yetki") {
			return &vpos.SearchResult{State: vpos.SearchUnknown, Code: m["ProcReturnCode"], Message: m["ErrorMessage"], ErrorKind: vpos.ErrConfig, Raw: vpos.RedactStrings(m)}
		}
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: m["ProcReturnCode"], Message: m["ErrorMessage"], Raw: vpos.RedactStrings(m)}
	}
	state := vpos.SearchApproved
	switch strings.ToUpper(first(m["TxnStat"], m["TransactionStatus"])) {
	case "V", "VOID":
		state = vpos.SearchCancelled
	case "R", "REFUND":
		state = vpos.SearchRefunded
	}
	return &vpos.SearchResult{Found: true, State: state, Code: "00", AuthCode: m["AuthCode"], RRN: m["HostRefNum"], Raw: vpos.RedactStrings(m)}
}

var _ = url.QueryEscape
