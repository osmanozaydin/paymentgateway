// Package akbank, Akbank Sanal POS (REST/JSON) bağdaştırıcısıdır (NestPay tabanlı eski Akbank POS'undan ayrı üründür).
// Kimlik: merchantSafeId + terminalSafeId + secretKey. İstek gövdesi HMAC-SHA512(secretKey) → base64, "auth-hash" başlığı.
// 3D: "3D_PAY" modeli — form (kart dahil) tarayıcıdan bankaya gider, banka provizyonu kendisi yapar ve imzalı sonucu okUrl'e POST eder
// (hashParams = "+" ile ayrılmış alan adları; hash = HMAC-SHA512(secretKey, değerlerin birleşimi)).
package akbank

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

const (
	success  = "VPS-0000"
	apiLive  = "https://api.akbank.com/api/v1/payment/virtualpos"
	apiTest  = "https://apipre.akbank.com/api/v1/payment/virtualpos"
	gateLive = "https://virtualpospaymentgateway.akbank.com/securepay"
	gateTest = "https://virtualpospaymentgatewaypre.akbank.com/securepay"
)

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "akbank", Name: "Akbank", Group: vpos.GroupBank, Family: "akbank-rest", IssuerKey: "akbank",
		Description: "Akbank Sanal POS (REST API)",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantSafeId", Label: "Merchant Safe ID", Required: true},
			{Key: "terminalSafeId", Label: "Terminal Safe ID", Required: true},
			{Key: "secretKey", Label: "Secret Key", Secret: true, Required: true, Type: "password"},
			{Key: "subMerchantId", Label: "Alt Üye İşyeri ID (opsiyonel)"},
			{Key: "apiUrl", Label: "Özel API URL (opsiyonel)"},
			{Key: "gateUrl", Label: "Özel 3D Gate URL (opsiyonel)"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"3D ödemeler '3D_PAY' modeliyle yapılır: kart bilgisi doğrudan bankanın ödeme sayfasına gönderilir, sonuç imzalı olarak döner.",
			"Chip-Para/Play/Axess ödül (puan) kullanımı bu sürümde desteklenmez.",
		},
		ThreeDModels: []string{"3d_pay"}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#e30613",
	}
}

var currencyCode = map[vpos.Currency]int{vpos.TRY: 949, vpos.USD: 840, vpos.EUR: 978, vpos.GBP: 826}

type acct struct{ merchant, terminal, secret, sub string }

func load(env *vpos.Env) (*acct, error) {
	var a acct
	var err error
	if a.merchant, err = env.Creds.Req("merchantSafeId"); err != nil {
		return nil, err
	}
	if a.terminal, err = env.Creds.Req("terminalSafeId"); err != nil {
		return nil, err
	}
	if a.secret, err = env.Creds.Req("secretKey"); err != nil {
		return nil, err
	}
	a.sub = env.Creds.Opt("subMerchantId", "")
	return &a, nil
}

func urls(env *vpos.Env) (api, gate string) {
	api, gate = apiLive, gateLive
	if env.Environment == vpos.EnvTest {
		api, gate = apiTest, gateTest
	}
	return env.Creds.Opt("apiUrl", api), env.Creds.Opt("gateUrl", gate)
}

var istanbul = func() *time.Location {
	if l, err := time.LoadLocation("Europe/Istanbul"); err == nil {
		return l
	}
	return time.FixedZone("TRT", 3*3600)
}()

func stamp(env *vpos.Env) string {
	return time.Unix(0, env.NowUnixNano()).In(istanbul).Format("2006-01-02T15:04:05") + ".000"
}

func year2(y string) string {
	if len(y) == 4 {
		return y[2:]
	}
	return y
}

func installCount(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

// hash: HMAC-SHA512(secret, s) → base64.
func hash(secret, s string) string { return vpos.HMACSHA512B64(secret, s) }

// formHash 3D form imzası: alan sırası bankanın dokümanına göre sabittir; olmayan alanlar boş metindir.
func formHash(secret string, f map[string]string) string {
	order := []string{"paymentModel", "txnCode", "merchantSafeId", "terminalSafeId", "orderId", "lang", "amount", "ccbRewardAmount", "pcbRewardAmount", "xcbRewardAmount",
		"currencyCode", "installCount", "okUrl", "failUrl", "emailAddress", "subMerchantId", "creditCard", "expiredDate", "cvv", "randomNumber", "requestDateTime", "b2bIdentityNumber"}
	var b strings.Builder
	for _, k := range order {
		b.WriteString(f[k])
	}
	return hash(secret, b.String())
}

// checkCallbackHash: hashParams ("a+b+c") sırasıyla alan değerlerini birleştirip HMAC-SHA512 ile doğrular.
func checkCallbackHash(secret string, cb map[string]string) bool {
	if cb["hashParams"] == "" || cb["hash"] == "" {
		return false
	}
	var b strings.Builder
	for _, k := range strings.Split(cb["hashParams"], "+") {
		b.WriteString(cb[k])
	}
	return vpos.SafeEqual(hash(secret, b.String()), cb["hash"])
}

func (a *Adapter) post(ctx context.Context, env *vpos.Env, ac *acct, body map[string]any) (map[string]any, error) {
	api, _ := urls(env)
	raw, _ := json.Marshal(body)
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: api + "/transaction/process", Body: raw,
		Headers: map[string]string{"Content-Type": "application/json", "auth-hash": hash(ac.secret, string(raw))}})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("banka HTTP %d", res.Status)
	}
	m, perr := vpos.ParseJSON(res.Body)
	if perr != nil {
		return nil, perr
	}
	if res.Status == 401 || res.Status == 403 {
		m["_httpConfig"] = "1"
	}
	return m, nil
}

func base(env *vpos.Env, ac *acct, txn string) map[string]any {
	m := map[string]any{
		"version": "1.00", "txnCode": txn, "requestDateTime": stamp(env), "randomNumber": vpos.RandomAlnum(128),
		"terminal": map[string]any{"merchantSafeId": ac.merchant, "terminalSafeId": ac.terminal},
	}
	if ac.sub != "" {
		m["subMerchant"] = map[string]any{"subMerchantId": ac.sub}
	}
	return m
}

func isConfig(m map[string]any) bool {
	if vpos.JStr(m, "_httpConfig") != "" {
		return true
	}
	u := strings.ToUpper(vpos.ASCIIFold(vpos.JStr(m, "responseMessage") + " " + vpos.JStr(m, "message")))
	for _, k := range []string{"HASH", "TERMINAL", "MERCHANT", "IMZA", "SIGNATURE", "YETKISIZ", "UNAUTHORIZED"} {
		if strings.Contains(u, k) {
			return true
		}
	}
	return false
}

func mapResp(m map[string]any, installment int) *vpos.TxResult {
	code := vpos.JStr(m, "responseCode")
	tx := vpos.JMap(m, "transaction")
	msg := vpos.JStr(m, "hostMessage")
	if msg == "" {
		msg = vpos.JStr(m, "responseMessage")
	}
	if msg == "" {
		msg = vpos.JStr(m, "message")
	}
	res := vpos.TxResult{Code: code, Message: msg, AuthCode: vpos.JStr(tx, "authCode"), RRN: vpos.JStr(tx, "rrn"), OrderID: vpos.JStr(m, "order", "orderId"),
		Installment: installment, Raw: vpos.Redact(m), Refs: map[string]string{}}
	res.ProviderTxID = res.RRN
	switch {
	case code == success:
		return vpos.Approved(res)
	case isConfig(m):
		return vpos.Failure(vpos.ErrConfig, orDefault(msg, "Akbank kimlik/imza hatası"), code, res)
	case code == "":
		return vpos.Failure(vpos.ErrTechnical, orDefault(msg, "Bankadan yanıt alınamadı"), "", res)
	}
	return vpos.Declined(orDefault(msg, "İşlem reddedildi"), code, res)
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if req.Points != nil {
		return vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	}
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	txn := "1000"
	if req.IsPreauth() {
		txn = "1004"
	}
	body := base(env, ac, txn)
	body["card"] = map[string]any{"cardNumber": req.Card.Number, "cvv2": req.Card.CVV, "expireDate": req.Card.MM() + year2(req.Card.ExpYear)}
	body["order"] = map[string]any{"orderId": req.OrderID}
	body["transaction"] = map[string]any{"amount": vpos.Decimal(req.Amount), "currencyCode": currencyCode[req.Currency], "motoInd": 0, "installCount": installCount(req.Installment)}
	body["customer"] = map[string]any{"ipAddress": ipOr(req.Customer.IP)}
	m, err := a.post(ctx, env, ac, body)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, req.Installment)
}

func ipOr(s string) string {
	if s == "" {
		return "127.0.0.1"
	}
	return s
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if req.Points != nil {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	}
	ac, err := load(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	_, gate := urls(env)
	txn, lang := "3000", "TR"
	if req.IsPreauth() {
		txn = "3004"
	}
	if req.Lang == "en" {
		lang = "EN"
	}
	f := map[string]string{
		"paymentModel": "3D_PAY", "txnCode": txn, "merchantSafeId": ac.merchant, "terminalSafeId": ac.terminal, "orderId": req.OrderID, "lang": lang,
		"amount": vpos.Decimal(req.Amount), "currencyCode": fmt.Sprint(currencyCode[req.Currency]), "installCount": fmt.Sprint(installCount(req.Installment)),
		"okUrl": req.CallbackURL, "failUrl": req.CallbackURL, "randomNumber": vpos.RandomAlnum(128), "requestDateTime": stamp(env),
		"creditCard": req.Card.Number, "expiredDate": req.Card.MM() + year2(req.Card.ExpYear), "cvv": req.Card.CVV,
	}
	if ac.sub != "" {
		f["subMerchantId"] = ac.sub
	}
	f["hash"] = formHash(ac.secret, f)
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: gate, Method: "POST", Fields: f}, State: map[string]string{}}, nil
}

func (a *Adapter) Complete3DS(_ context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, _ map[string]string) *vpos.TxResult {
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if !checkCallbackHash(ac.secret, cb) {
		return vpos.Failure(vpos.Err3DSFailed, "Banka dönüş imzası (hash) doğrulanamadı", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["orderId"] != req.OrderID || (cb["merchantSafeId"] != "" && cb["merchantSafeId"] != ac.merchant) {
		return vpos.Failure(vpos.Err3DSFailed, "Sipariş bilgisi eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	res := vpos.TxResult{Code: cb["responseCode"], Message: orDefault(cb["hostMessage"], cb["responseMessage"]), AuthCode: cb["authCode"], RRN: cb["rrn"], ProviderTxID: cb["rrn"],
		OrderID: cb["orderId"], Installment: req.Installment, Raw: raw, Refs: map[string]string{}}
	if cb["responseCode"] == success {
		return vpos.Approved(res)
	}
	// 3D doğrulaması veya provizyon reddedildi; banka mesajı müşteri/işyeri için anlamlıdır.
	if strings.HasPrefix(cb["txnCode"], "3") && cb["hostResponseCode"] == "" {
		return vpos.Failure(vpos.Err3DSFailed, orDefault(res.Message, "3D doğrulama başarısız"), orDefault(res.Code, "3D_FAIL"), res)
	}
	return vpos.Declined(orDefault(res.Message, "İşlem reddedildi"), res.Code, res)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	body := base(env, ac, "1005")
	body["order"] = map[string]any{"orderId": req.OrderID}
	body["transaction"] = map[string]any{"amount": vpos.Decimal(req.Amount), "currencyCode": currencyCode[req.Currency]}
	body["customer"] = map[string]any{"ipAddress": ipOr(req.CustomerIP)}
	m, err := a.post(ctx, env, ac, body)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, 0)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	body := base(env, ac, "1003")
	body["order"] = map[string]any{"orderId": req.OrderID}
	m, err := a.post(ctx, env, ac, body)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, 0)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	ac, err := load(env)
	if err != nil {
		return vpos.FromError(err)
	}
	body := base(env, ac, "1002")
	body["order"] = map[string]any{"orderId": req.OrderID}
	body["transaction"] = map[string]any{"amount": vpos.Decimal(req.Amount), "currencyCode": currencyCode[req.Currency]}
	m, err := a.post(ctx, env, ac, body)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, 0)
}

// Search sipariş geçmişini (txnCode 1010) okur.
func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	unknown := func(r *vpos.TxResult) *vpos.SearchResult {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	ac, err := load(env)
	if err != nil {
		return unknown(vpos.FromError(err))
	}
	body := base(env, ac, "1010")
	body["order"] = map[string]any{"orderId": req.OrderID}
	m, err := a.post(ctx, env, ac, body)
	if err != nil {
		return unknown(vpos.FromError(err))
	}
	if code := vpos.JStr(m, "responseCode"); code != success {
		if isConfig(m) {
			return &vpos.SearchResult{State: vpos.SearchUnknown, Code: code, Message: vpos.JStr(m, "responseMessage"), ErrorKind: vpos.ErrConfig, Raw: vpos.Redact(m)}
		}
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: vpos.JStr(m, "responseMessage"), Raw: vpos.Redact(m)}
	}
	list := vpos.JList(m, "txnDetailList")
	if len(list) == 0 {
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Raw: vpos.Redact(m)}
	}
	it := list[0]
	for _, c := range list {
		switch vpos.JStr(c, "txnCode") {
		case "1000", "1004", "3000", "3004", "3001", "3005":
			it = c
		}
		if it != nil && (vpos.JStr(it, "txnCode") == "1000" || vpos.JStr(it, "txnCode") == "3000") {
			break
		}
	}
	state := vpos.SearchApproved
	switch {
	case vpos.JStr(it, "responseCode") != success:
		state = vpos.SearchDeclined
	case vpos.JStr(it, "txnStatus") == "V":
		state = vpos.SearchCancelled
	case vpos.JStr(it, "txnStatus") == "R":
		state = vpos.SearchRefunded
	case vpos.JStr(it, "txnStatus") == "S":
		state = vpos.SearchDeclined
	case vpos.JStr(it, "preAuthStatus") == "O":
		state = vpos.SearchPreauth
	}
	return &vpos.SearchResult{Found: true, State: state, Amount: vpos.ParseMinor(vpos.JStr(it, "amount")), Code: vpos.JStr(it, "responseCode"),
		AuthCode: vpos.JStr(it, "authCode"), RRN: vpos.JStr(it, "rrn"), Raw: vpos.Redact(m)}
}
