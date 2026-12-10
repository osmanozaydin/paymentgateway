// Package garanti, Garanti BBVA "GVP" sanal POS bağdaştırıcısıdır.
//
// API: XML "GVPSRequest" (UTF-8, ham gövde). Tutarlar kuruş (tamsayı). HashData = SHA512(OrderID+TerminalID+Card+Amount+Currency+SecurityData).
// 3D: gt3dengine formu, secure3dhash; modeller "3D_PAY" (banka tahsil eder) ve "3D" (mdstatus sonrası provizyon).
// Puan: Type=rewardinq (sorgu), RewardList/Reward{Type=BNS|FBB, UsedAmount} (puanlı satış).
package garanti

import (
	"context"
	"fmt"
	"strings"

	"paymentgateway/internal/vpos"
)

const apiVersion = "512"

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "garanti", Name: "Garanti BBVA", Group: vpos.GroupBank, Family: "gvp", IssuerKey: "garanti",
		Description: "Garanti BBVA Sanal POS (GVP)",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantId", Label: "Üye İşyeri No (MerchantID)", Required: true},
			{Key: "terminalId", Label: "Terminal No (TerminalID)", Required: true, Help: "Bankanın verdiği haliyle girin (güvenlik verisi için 9 haneye otomatik tamamlanır)"},
			{Key: "provUserId", Label: "Provizyon Kullanıcı Adı", Required: true, Default: "PROVAUT"},
			{Key: "provPassword", Label: "Provizyon Şifresi", Secret: true, Required: true, Type: "password"},
			{Key: "refundUserId", Label: "İade Kullanıcı Adı", Default: "PROVRFN", Help: "İptal/iade işlemleri için (PROVRFN)"},
			{Key: "refundPassword", Label: "İade Şifresi", Secret: true, Type: "password"},
			{Key: "storeKey", Label: "3D Secure Anahtarı (StoreKey)", Secret: true, Required: true, Type: "password"},
			{Key: "threeDModel", Label: "3D Modeli", Type: "select", Default: "3D_PAY", Options: []vpos.FieldOption{
				{Value: "3D_PAY", Label: "3D Pay (banka tahsilatı tamamlar)"}, {Value: "3D", Label: "3D (sonrasında provizyon çağrısı)"},
			}},
		},
		Capabilities: []vpos.Capability{
			vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch,
			vpos.CapPointsSale, vpos.CapPointsRefund, vpos.CapPointsInquiry,
		},
		Notes: []string{
			"İptal ve iade işlemleri PROVRFN (iade) kullanıcısıyla yapılır.",
			"Puanlı satış RewardList/Reward (BNS=Bonus, FBB=Firma Bonus) ile gönderilir; puan tutarı GVP'nin kuruş biçimindedir.",
		},
		DocsURL: "https://dev.garantibbva.com.tr", ThreeDModels: []string{"3D_PAY", "3D"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#00854a",
	}
}

func endpoints(env *vpos.Env) (api, gate string) {
	if env.Environment == vpos.EnvTest {
		return "https://sanalposprovtest.garantibbva.com.tr/VPServlet", "https://sanalposprovtest.garantibbva.com.tr/servlet/gt3dengine"
	}
	return "https://sanalposprov.garanti.com.tr/VPServlet", "https://sanalposprov.garanti.com.tr/servlet/gt3dengine"
}

func mode(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "TEST"
	}
	return "PROD"
}

type acct struct {
	merchantID, terminalID, provUser, provPass, refundUser, refundPass, storeKey string
}

func loadAcct(env *vpos.Env, needStore bool) (*acct, error) {
	var a acct
	var err error
	if a.merchantID, err = env.Creds.Req("merchantId"); err != nil {
		return nil, err
	}
	tid, err := env.Creds.Req("terminalId")
	if err != nil {
		return nil, err
	}
	a.terminalID = tid // istekte ham; yalnızca güvenlik verisinde 9 haneye tamamlanır
	if a.provUser, err = env.Creds.Req("provUserId"); err != nil {
		return nil, err
	}
	if a.provPass, err = env.Creds.Req("provPassword"); err != nil {
		return nil, err
	}
	a.refundUser = env.Creds.Opt("refundUserId", "PROVRFN")
	a.refundPass = env.Creds.Opt("refundPassword", "")
	if needStore {
		if a.storeKey, err = env.Creds.Req("storeKey"); err != nil {
			return nil, err
		}
	}
	return &a, nil
}

// securityData: SHA1(password + TerminalID'nin 9 haneye sıfırla tamamlanmış hali), büyük harf hex.
func (a *acct) securityData(password string) string {
	padded := a.terminalID
	if n := 9 - len(padded); n > 0 {
		padded = strings.Repeat("0", n) + padded
	}
	return strings.ToUpper(vpos.SHA1Hex(password + padded))
}

// apiHash: SHA512(OrderID + TerminalID + Card + Amount + Currency + SecurityData) — büyük harf hex.
func (a *acct) apiHash(orderID, card, amount, currency, password string) string {
	return strings.ToUpper(vpos.SHA512Hex(orderID + a.terminalID + card + amount + currency + a.securityData(password)))
}

// hash3D: SHA512(terminalid+orderid+amount+currency+successurl+errorurl+type+installment+storekey+securityData).
func (a *acct) hash3D(f map[string]string) string {
	return strings.ToUpper(vpos.SHA512Hex(
		f["terminalid"] + f["orderid"] + f["txnamount"] + f["txncurrencycode"] + f["successurl"] + f["errorurl"] + f["txntype"] +
			f["txninstallmentcount"] + a.storeKey + a.securityData(a.provPass)))
}

type txn struct {
	typ          string
	orderID      string
	amount       int64 // kuruş; 0 → 100 sabit
	currency     vpos.Currency
	installment  int
	card         *vpos.Card
	ip, email    string
	presentCode  string
	origRetref   string
	refundUser   bool
	rewardAmount int64
	secure3D     map[string]string
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, ac *acct, t txn) (map[string]any, error) {
	api, _ := endpoints(env)
	user, pass := ac.provUser, ac.provPass
	if t.refundUser {
		user, pass = ac.refundUser, ac.refundPass
		if pass == "" {
			return nil, &vpos.ConfigError{Msg: "İptal/iade için iade şifresi (refundPassword) tanımlanmalı"}
		}
	}
	amt := t.amount
	if amt == 0 {
		amt = 100
	}
	amountStr, cur := vpos.MinorStr(amt), vpos.ISONum(t.currency)
	if t.currency == "" {
		cur = vpos.ISONum(vpos.TRY)
	}
	cardNo, cardXML := "", vpos.Fields(nil)
	if t.card != nil {
		cardNo = t.card.Number
		cardXML = vpos.Fields{vpos.F("Number", t.card.Number), vpos.F("ExpireDate", t.card.MM()+t.card.YY()), vpos.F("CVV2", t.card.CVV)}
	}
	hashCur := cur
	tx := vpos.Fields{
		vpos.F("Type", t.typ),
		vpos.F("InstallmentCnt", instStr(t.installment)),
		vpos.F("Amount", amountStr),
		vpos.F("CurrencyCode", cur),
		vpos.F("CardholderPresentCode", t.presentCode),
		vpos.F("MotoInd", "N"),
	}
	if t.origRetref != "" {
		tx = append(tx, vpos.F("OriginalRetrefNum", t.origRetref))
	}
	if t.rewardAmount > 0 {
		tx = append(tx, vpos.F("RewardList", vpos.Fields{vpos.F("Reward", vpos.Fields{vpos.F("Type", "BNS"), vpos.F("UsedAmount", vpos.MinorStr(t.rewardAmount))})}))
	}
	if t.secure3D != nil {
		tx = append(tx, vpos.F("Secure3D", vpos.Fields{
			vpos.F("AuthenticationCode", t.secure3D["cavv"]), vpos.F("SecurityLevel", t.secure3D["eci"]),
			vpos.F("TxnID", t.secure3D["xid"]), vpos.F("Md", t.secure3D["md"]),
		}))
	}
	body := vpos.Fields{
		vpos.F("Mode", mode(env)),
		vpos.F("Version", apiVersion),
		vpos.F("Terminal", vpos.Fields{
			vpos.F("ProvUserID", user), vpos.F("HashData", ac.apiHash(t.orderID, cardNo, amountStr, hashCur, pass)),
			vpos.F("UserID", user), vpos.F("ID", ac.terminalID), vpos.F("MerchantID", ac.merchantID),
		}),
		vpos.F("Customer", vpos.Fields{vpos.F("IPAddress", t.ip), vpos.F("EmailAddress", nilIfEmpty(t.email))}),
	}
	if cardXML != nil {
		body = append(body, vpos.F("Card", cardXML))
	}
	body = append(body, vpos.F("Order", vpos.Fields{vpos.F("OrderID", t.orderID), vpos.F("GroupID", "")}), vpos.F("Transaction", tx))
	xml := vpos.XML("GVPSRequest", body, `<?xml version="1.0" encoding="UTF-8"?>`)
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: api, Headers: map[string]string{"Content-Type": "application/xml; charset=UTF-8"}, Body: []byte(xml)})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("banka HTTP %d", res.Status)
	}
	m, _, err := vpos.ParseXML(res.Body)
	return m, err
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func instStr(n int) string {
	if n > 1 {
		return vpos.MinorStr(int64(n))
	}
	return ""
}

// mapResponse GVPSResponse -> TxResult.
func mapResponse(m map[string]any, installment int) *vpos.TxResult {
	resp := vpos.GetMap(m, "Transaction", "Response")
	code := vpos.Get(resp, "Code")
	tx := vpos.GetMap(m, "Transaction")
	res := vpos.TxResult{
		Code: code, Message: firstNonEmpty(vpos.Get(resp, "ErrorMsg"), vpos.Get(resp, "Message")), AuthCode: vpos.Get(tx, "AuthCode"),
		RRN: vpos.Get(tx, "RetrefNum"), OrderID: vpos.Get(m, "Order", "OrderID"), Installment: installment,
		Refs: map[string]string{"retrefNum": vpos.Get(tx, "RetrefNum"), "orderId": vpos.Get(m, "Order", "OrderID")},
		Raw:  vpos.Redact(m),
	}
	res.ProviderTxID = res.RRN
	if code == "00" {
		return vpos.Approved(res)
	}
	sys := vpos.Get(resp, "SysErrMsg")
	lower := strings.ToLower(res.Message + " " + sys)
	if code == "" || strings.Contains(lower, "timeout") || strings.Contains(lower, "sistem hatas") {
		return vpos.Failure(vpos.ErrTechnical, firstNonEmpty(res.Message, sys, "Banka sistem hatası"), code, res)
	}
	if looksLikeConfigError(lower) {
		return vpos.Failure(vpos.ErrConfig, res.Message, code, res)
	}
	return vpos.Declined(firstNonEmpty(res.Message, "İşlem reddedildi"), code, res)
}

// looksLikeConfigError GVP'nin terminal/kullanıcı/hash gibi üye işyeri yapılandırma hatalarını ayırt eder.
func looksLikeConfigError(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "hash") || strings.Contains(m, "terminal") || strings.Contains(m, "kullanici") || strings.Contains(m, "kullanıcı") ||
		strings.Contains(m, "sifre") || strings.Contains(m, "şifre") || strings.Contains(m, "yetki")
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
		return "preauth"
	}
	return "sales"
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	ac, err := loadAcct(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	t := txn{typ: txType(req.IsPreauth()), orderID: req.OrderID, amount: req.Amount, currency: req.Currency, installment: req.Installment,
		card: &req.Card, ip: req.Customer.IP, email: req.Customer.Email, presentCode: "0"}
	if req.Points != nil {
		t.rewardAmount = req.Points.Amount
	}
	m, err := a.call(ctx, env, ac, t)
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResponse(m, req.Installment)
	if req.Points != nil && res.Approved() {
		res.PointsUsed = req.Points.Amount
	}
	return res
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	ac, err := loadAcct(env, true)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	model := "3D_PAY"
	if env.Creds.Opt("threeDModel", "3D_PAY") == "3D" {
		model = "3D"
	}
	_, gate := endpoints(env)
	f := map[string]string{
		"secure3dsecuritylevel": model,
		"mode":                  mode(env),
		"apiversion":            apiVersion,
		"terminalprovuserid":    ac.provUser,
		"terminaluserid":        ac.provUser,
		"terminalmerchantid":    ac.merchantID,
		"terminalid":            ac.terminalID,
		"txntype":               txType(req.IsPreauth()),
		"txnamount":             vpos.MinorStr(req.Amount),
		"txncurrencycode":       vpos.ISONum(req.Currency),
		"txninstallmentcount":   instStr(req.Installment),
		"orderid":               req.OrderID,
		"successurl":            req.CallbackURL,
		"errorurl":              req.CallbackURL,
		"customeripaddress":     req.Customer.IP,
		"cardnumber":            req.Card.Number,
		"cardexpiredatemonth":   req.Card.MM(),
		"cardexpiredateyear":    req.Card.YY(),
		"cardcvv2":              req.Card.CVV,
		"lang":                  langOf(req.Lang),
	}
	if req.Points != nil {
		// Puanlı 3D satış: banka puan tutarını "rewardamount" alanından okur
		f["bnsuseflag"] = "Y"
		f["bnsuseamount"] = vpos.MinorStr(req.Points.Amount)
	}
	f["secure3dhash"] = ac.hash3D(f)
	return &vpos.ThreeDSBegin{
		Init:  vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: gate, Method: "POST", Fields: f},
		State: map[string]string{"model": model},
	}, nil
}

func langOf(l string) string {
	if l == "en" {
		return "en"
	}
	return "tr"
}

// verify3DHash: SHA512(hashparams'da sıralı değerler + storeKey) — büyük harf hex.
func verify3DHash(cb map[string]string, storeKey string) bool {
	params := cb["hashparams"]
	got := firstNonEmpty(cb["hash"], cb["HASH"])
	if params == "" || got == "" {
		return false
	}
	lower := map[string]string{}
	for k, v := range cb {
		lower[strings.ToLower(k)] = v
	}
	var b strings.Builder
	for _, name := range strings.Split(params, ":") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		b.WriteString(lower[strings.ToLower(name)])
	}
	b.WriteString(storeKey)
	return vpos.SafeEqualFold(strings.ToUpper(vpos.SHA512Hex(b.String())), got)
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	ac, err := loadAcct(env, true)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if !verify3DHash(cb, ac.storeKey) {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama imzası (hash) geçersiz", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["oid"] != "" && cb["oid"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "Sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	md := cb["mdstatus"]
	if md != "1" && md != "2" && md != "3" && md != "4" {
		return vpos.Failure(vpos.Err3DSFailed, firstNonEmpty(cb["mderrormessage"], "3D doğrulama başarısız (mdstatus="+md+")"), "MD_"+firstNonEmpty(md, "NA"), vpos.TxResult{Raw: raw})
	}
	if state["model"] != "3D" && (cb["secure3dsecuritylevel"] == "3D_PAY" || state["model"] == "3D_PAY") {
		if cb["response"] == "Approved" && cb["procreturncode"] == "00" {
			return vpos.Approved(vpos.TxResult{
				Code: "00", Message: "Approved", AuthCode: cb["authcode"], RRN: cb["hostrefnum"], ProviderTxID: cb["transid"], OrderID: cb["oid"],
				Installment: req.Installment, MaskedCard: cb["MaskedPan"], Raw: raw,
				Refs: map[string]string{"retrefNum": cb["hostrefnum"], "orderId": req.OrderID},
			})
		}
		return vpos.Declined(firstNonEmpty(cb["errmsg"], "İşlem reddedildi"), cb["procreturncode"], vpos.TxResult{Raw: raw})
	}
	t := txn{typ: txType(req.IsPreauth()), orderID: req.OrderID, amount: req.Amount, currency: req.Currency, installment: req.Installment,
		ip: req.Customer.IP, presentCode: "13",
		secure3D: map[string]string{"cavv": cb["cavv"], "eci": cb["eci"], "xid": cb["xid"], "md": cb["md"]}}
	m, err := a.call(ctx, env, ac, t)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResponse(m, req.Installment)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	ac, err := loadAcct(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, ac, txn{typ: "postauth", orderID: req.OrderID, amount: req.Amount, currency: req.Currency, ip: req.CustomerIP, origRetref: req.Refs["retrefNum"], presentCode: "0"})
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResponse(m, 0)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	ac, err := loadAcct(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	// GVP iptalde sabit 100 tutarı ister.
	m, err := a.call(ctx, env, ac, txn{typ: "void", orderID: req.OrderID, amount: 100, currency: req.Currency, ip: req.CustomerIP, origRetref: req.Refs["retrefNum"], presentCode: "0", refundUser: true})
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResponse(m, 0)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	ac, err := loadAcct(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, ac, txn{typ: "refund", orderID: req.OrderID, amount: req.Amount, currency: req.Currency, ip: req.CustomerIP, origRetref: req.Refs["retrefNum"], presentCode: "0", refundUser: true})
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResponse(m, 0)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	ac, err := loadAcct(env, false)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	m, err := a.call(ctx, env, ac, txn{typ: "orderinq", orderID: req.OrderID, amount: 100, currency: req.Currency, ip: req.CustomerIP, presentCode: "0"})
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	code := vpos.Get(m, "Transaction", "Response", "Code")
	if code != "00" {
		msg := vpos.Get(m, "Transaction", "Response", "ErrorMsg")
		if looksLikeConfigError(msg + " " + vpos.Get(m, "Transaction", "Response", "SysErrMsg")) {
			return &vpos.SearchResult{State: vpos.SearchUnknown, Code: code, Message: msg, ErrorKind: vpos.ErrConfig, Raw: vpos.Redact(m)}
		}
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: msg, Raw: vpos.Redact(m)}
	}
	inq := vpos.GetMap(m, "Order", "OrderInqResult")
	status := strings.ToUpper(vpos.Get(inq, "Status"))
	state := vpos.SearchUnknown
	switch {
	case strings.Contains(status, "PARTIAL"):
		state = vpos.SearchPartiallyRefunded
	case strings.Contains(status, "REFUND"):
		state = vpos.SearchRefunded
	case strings.Contains(status, "VOID") || strings.Contains(status, "CANCEL"):
		state = vpos.SearchCancelled
	case strings.Contains(status, "PREAUTH") || strings.Contains(status, "PRE-AUTH"):
		state = vpos.SearchPreauth
	case strings.Contains(status, "APPROV") || strings.Contains(status, "AUTH"):
		state = vpos.SearchApproved
	}
	amt := vpos.ParseMinor(vpos.Get(inq, "AuthAmount"))
	// AuthAmount/PreAuthAmount GVP'de kuruş tamsayısıdır (ParseMinor ondalık bekler): düzelt
	if v := vpos.Get(inq, "AuthAmount"); v != "" && !strings.ContainsAny(v, ".,") {
		amt = atoi(v)
	}
	return &vpos.SearchResult{Found: true, State: state, Amount: amt, Code: code, AuthCode: vpos.Get(inq, "AuthCode"), RRN: vpos.Get(inq, "RetrefNum"), Raw: vpos.Redact(m)}
}

func atoi(s string) int64 {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

// PointsInquiry: Type=rewardinq — BNS (Bonus) ve FBB (Firma Bonus) bakiyeleri.
func (a *Adapter) PointsInquiry(ctx context.Context, env *vpos.Env, req *vpos.PointsInquiryRequest) *vpos.PointsInquiryResult {
	ac, err := loadAcct(env, false)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.PointsInquiryResult{ErrorKind: r.ErrorKind, Message: r.Message}
	}
	cur := req.Currency
	if cur == "" {
		cur = vpos.TRY
	}
	m, err := a.call(ctx, env, ac, txn{typ: "rewardinq", orderID: req.OrderID, amount: 100, currency: cur, card: &req.Card, ip: req.Customer.IP, presentCode: "0"})
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.PointsInquiryResult{ErrorKind: r.ErrorKind, Message: r.Message}
	}
	code := vpos.Get(m, "Transaction", "Response", "Code")
	if code != "00" {
		return &vpos.PointsInquiryResult{Code: code, Message: vpos.Get(m, "Transaction", "Response", "ErrorMsg"), ErrorKind: vpos.ErrDeclined, Raw: vpos.Redact(m)}
	}
	out := &vpos.PointsInquiryResult{OK: true, Code: code, Raw: vpos.Redact(m)}
	var total int64
	rewards := vpos.GetMap(m, "Transaction", "RewardInqResult")
	for _, r := range asList(rewards["RewardList"]) {
		for _, rw := range asList(r["Reward"]) {
			amount := vpos.Get(rw, "TotalAmount")
			bal := vpos.PointBalance{Name: vpos.Get(rw, "Type"), Value: amount}
			bal.AmountMinor = parseRewardAmount(amount)
			total += bal.AmountMinor
			out.Balances = append(out.Balances, bal)
		}
	}
	out.TotalAmount = total
	return out
}

func parseRewardAmount(v string) int64 {
	if strings.ContainsAny(v, ".,") {
		return vpos.ParseMinor(v)
	}
	return atoi(v)
}

// asList tek eleman/liste farkını düzleştirir (XML tekrar eden etiket).
func asList(v any) []map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return []map[string]any{t}
	case []any:
		out := make([]map[string]any, 0, len(t))
		for _, e := range t {
			if mm, ok := e.(map[string]any); ok {
				out = append(out, mm)
			}
		}
		return out
	}
	return nil
}
