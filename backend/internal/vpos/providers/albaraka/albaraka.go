// Package albaraka, Albaraka Türk sanal POS bağdaştırıcısıdır (PosNet V1 JSON API, "MerchantJSONAPI.svc").
//
// İmza (MAC): base64(SHA256(MACParams'ta sayılan alanların değerleri art arda + şifreleme anahtarı)).
// 3D: kart bilgisi müşterinin tarayıcısından bankanın SecureVerification sayfasına POST edilir; banka MerchantReturnURL'e
// MdStatus/MD/CAVV/ECI ve MAC ile döner; MAC doğrulanıp ThreeDSecureData ile /Sale (ya da /Auth) çağrılır.
package albaraka

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "albaraka", Name: "Albaraka Türk", Group: vpos.GroupParticipation, Family: "posnet-v1", IssuerKey: "albaraka",
		Description: "Albaraka Türk Katılım Bankası sanal POS (PosNet JSON API)",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantNo", Label: "Üye İşyeri No (MerchantNo)", Required: true, Placeholder: "6700950031"},
			{Key: "terminalNo", Label: "Terminal No", Required: true, Placeholder: "67540050"},
			{Key: "posnetId", Label: "PosNet ID", Required: true},
			{Key: "encKey", Label: "Şifreleme Anahtarı (ENCKEY)", Secret: true, Required: true, Type: "password", Placeholder: "10,10,10,10,10,10,10,10"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"3D ile alınan ödemelerin iadesi tam tutar üzerinden yapılır; kısmi iade yalnızca 3D'siz ödemelerde mümkündür.",
			"Puan işlemleri desteklenmez.",
		},
		DocsURL: "https://www.albaraka.com.tr", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#8a1538",
	}
}

func apiURL(env *vpos.Env, op string) string {
	if env.Environment == vpos.EnvTest {
		return "https://epostest.albarakaturk.com.tr/ALBMerchantService/MerchantJSONAPI.svc/" + op
	}
	return "https://epos.albarakaturk.com.tr/ALBMerchantService/MerchantJSONAPI.svc/" + op
}

func gateURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://epostest.albarakaturk.com.tr/ALBSecurePaymentUI/SecureProcess/SecureVerification.aspx"
	}
	return "https://epos.albarakaturk.com.tr/ALBSecurePaymentUI/SecureProcess/SecureVerification.aspx"
}

// MAC değerleri + anahtar üzerinden imza.
func MAC(key string, values ...string) string {
	return vpos.SHA256B64(strings.Join(values, "") + key)
}

var currencies = map[vpos.Currency]string{vpos.TRY: "TL", vpos.USD: "US", vpos.EUR: "EU", vpos.GBP: "GB"}

type creds struct{ merchantNo, terminalNo, posnetID, key string }

func credsOf(env *vpos.Env) (creds, error) {
	var c creds
	var err error
	if c.merchantNo, err = env.Creds.Req("merchantNo"); err != nil {
		return c, err
	}
	if c.terminalNo, err = env.Creds.Req("terminalNo"); err != nil {
		return c, err
	}
	if c.posnetID, err = env.Creds.Req("posnetId"); err != nil {
		return c, err
	}
	c.key, err = env.Creds.Req("encKey")
	return c, err
}

// OrderID bankanın beklediği biçim: 20 karaktere sola sıfırla tamamlanır; 3D işlemlerin sonraki işlemlerinde "TDS_" öneki (toplam 24).
func OrderID(id string, followUp, secure bool) string {
	if !followUp {
		return leftPad(id, 20)
	}
	if secure {
		return "TDS_" + leftPad(id, 20)
	}
	return leftPad(id, 24)
}

func leftPad(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return strings.Repeat("0", n-len(s)) + s
}

func installment(n int) (string, string) {
	if n > 1 {
		return vpos.MinorStr(int64(n)), "Y"
	}
	return "0", "N"
}

func txType(preauth bool) string {
	if preauth {
		return "Auth"
	}
	return "Sale"
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Albaraka puanla ödemeyi desteklemiyor"}
	case currencies[req.Currency] == "":
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	case len(req.OrderID) > 20:
		return &vpos.ConfigError{Msg: "Sipariş numarası 20 karakteri aşamaz"}
	}
	return nil
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, op string, body map[string]any) (map[string]any, error) {
	raw, _ := json.Marshal(body)
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: apiURL(env, op), Body: raw, Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json"}})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("Albaraka HTTP %d", res.Status)
	}
	return vpos.ParseJSON(res.Body)
}

func base(c creds, macParams string) map[string]any {
	return map[string]any{"ApiType": "JSON", "ApiVersion": "V100", "MerchantNo": c.merchantNo, "TerminalNo": c.terminalNo, "MACParams": macParams}
}

func respCode(m map[string]any) string { return vpos.JStr(m, "ServiceResponseData", "ResponseCode") }
func respMsg(m map[string]any) string  { return vpos.JStr(m, "ServiceResponseData", "ResponseDescription") }

func result(m map[string]any, installment int, refs map[string]string) *vpos.TxResult {
	r := vpos.TxResult{Code: respCode(m), Message: respMsg(m), AuthCode: vpos.JStr(m, "AuthCode"), RRN: vpos.JStr(m, "ReferenceCode"), Installment: installment,
		Refs: refs, Raw: vpos.Redact(m)}
	if ref := vpos.JStr(m, "ReferenceCode"); ref != "" {
		r.Refs["referenceCode"] = ref
	}
	if r.Code == "00" {
		return vpos.Approved(r)
	}
	if r.Message == "" {
		r.Message = "İşlem reddedildi"
	}
	if r.Code == "" {
		return vpos.Failure(vpos.ErrTechnical, "Albaraka yanıtı çözülemedi", "NO_RESPONSE_CODE", r)
	}
	return vpos.Declined(r.Message, r.Code, r)
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	amt := vpos.MinorStr(req.Amount)
	exp := req.Card.YY() + req.Card.MM()
	inst, instType := installment(req.Installment)
	b := base(c, "MerchantNo:TerminalNo:CardNo:Cvc2:ExpireDate:Amount")
	b["CardInformationData"] = map[string]any{"CardNo": req.Card.Number, "ExpireDate": exp, "Cvc2": req.Card.CVV, "CardHolderName": vpos.ASCIIFold(req.Card.Holder)}
	for k, v := range map[string]any{
		"CipheredData": nil, "DealerData": nil, "IsEncrypted": nil, "PaymentFacilitatorData": nil, "AdditionalInfoData": nil, "IsMailOrder": "N",
		"IsRecurring": nil, "IsTDSecureMerchant": nil, "PaymentInstrumentType": "CARD", "ThreeDSecureData": nil, "Amount": req.Amount,
		"CurrencyCode": currencies[req.Currency], "OrderId": OrderID(req.OrderID, false, false), "InstallmentCount": inst, "InstallmentType": instType,
		"KOICode": nil, "MerchantMessageData": nil, "PointAmount": nil,
	} {
		b[k] = v
	}
	b["MAC"] = MAC(c.key, c.merchantNo, c.terminalNo, req.Card.Number, req.Card.CVV, exp, amt)
	tt := txType(req.IsPreauth())
	m, err := a.call(ctx, env, tt, b)
	if err != nil {
		return vpos.FromError(err)
	}
	return result(m, req.Installment, map[string]string{"secure": "0", "txType": tt})
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	amt := vpos.MinorStr(req.Amount)
	exp := req.Card.YY() + req.Card.MM()
	inst, _ := installment(req.Installment)
	tt := txType(req.IsPreauth())
	fields := map[string]string{
		"MerchantNo": c.merchantNo, "TerminalNo": c.terminalNo, "PosnetID": c.posnetID, "TransactionType": tt,
		"OrderId": OrderID(req.OrderID, false, false), "Amount": amt, "CurrencyCode": currencies[req.Currency], "MerchantReturnURL": req.CallbackURL,
		"InstallmentCount": inst, "Language": "tr", "TxnState": "INITIAL", "OpenNewWindow": "0",
		// Banka alan adı tutarsızlığı: imza parametrelerinde "ExpireDate", formda "ExpiredDate".
		"CardNo": req.Card.Number, "ExpiredDate": exp, "Cvv": req.Card.CVV, "CardHolderName": vpos.ASCIIFold(req.Card.Holder),
		"MacParams": "MerchantNo:TerminalNo:CardNo:Cvc2:ExpireDate:Amount", "UseOOS": "0",
	}
	fields["Mac"] = MAC(c.key, c.merchantNo, c.terminalNo, req.Card.Number, req.Card.CVV, exp, amt)
	return &vpos.ThreeDSBegin{
		Init:  vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: gateURL(env), Method: "POST", Fields: fields},
		State: map[string]string{"txType": tt},
	}, nil
}

// VerifyCallbackMAC 3D dönüşündeki MAC'i, MacParams'ta sayılan alanlarla doğrular.
func VerifyCallbackMAC(key string, cb map[string]string) bool {
	params := cb["MacParams"]
	if params == "" || cb["Mac"] == "" {
		return false
	}
	var vals []string
	for _, p := range strings.Split(params, ":") {
		vals = append(vals, cb[p])
	}
	return vpos.SafeEqual(MAC(key, vals...), cb["Mac"])
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if cb["MdStatus"] != "1" {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama başarısız: "+cb["MdErrorMessage"], "MD_"+nz(cb["MdStatus"], "NA"), vpos.TxResult{Raw: raw})
	}
	if !VerifyCallbackMAC(c.key, cb) {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama imzası geçersiz", "MAC_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if oid := cb["OrderId"]; oid != "" && strings.TrimLeft(oid, "0") != strings.TrimLeft(req.OrderID, "0") {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if amt := cb["Amount"]; amt != "" && vpos.ParseMinorInt(amt) != req.Amount {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki tutar eşleşmiyor", "AMOUNT_MISMATCH", vpos.TxResult{Raw: raw})
	}
	tt := nz(state["txType"], txType(req.IsPreauth()))
	inst, instType := installment(req.Installment)
	b := base(c, "MerchantNo:TerminalNo:SecureTransactionId:CavvData:Eci:MdStatus")
	for k, v := range map[string]any{
		"PaymentInstrumentType": "CARD", "IsEncrypted": "N", "IsTDSecureMerchant": "Y", "IsMailOrder": "N",
		"ThreeDSecureData": map[string]any{"SecureTransactionId": cb["SecureTransactionId"], "CavvData": cb["CAVV"], "Eci": cb["ECI"], "MdStatus": 1, "MD": cb["MD"]},
		"Amount": req.Amount, "CurrencyCode": currencies[req.Currency], "PointAmount": 0, "OrderId": OrderID(req.OrderID, false, false),
		"InstallmentCount": inst, "InstallmentType": instType,
	} {
		b[k] = v
	}
	b["MAC"] = MAC(c.key, c.merchantNo, c.terminalNo, cb["SecureTransactionId"], cb["CAVV"], cb["ECI"], "1")
	m, err := a.call(ctx, env, tt, b)
	if err != nil {
		return vpos.FromError(err)
	}
	return result(m, req.Installment, map[string]string{"secure": "1", "txType": tt})
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	if req.Refs["referenceCode"] == "" {
		return vpos.FromError(&vpos.ConfigError{Msg: "Ön provizyonun banka referans numarası bulunamadı"})
	}
	inst, instType := installment(req.Installment)
	b := base(c, "MerchantNo:TerminalNo")
	for k, v := range map[string]any{
		"CipheredData": nil, "DealerData": nil, "IsEncrypted": nil, "PaymentFacilitatorData": nil, "Amount": req.Amount,
		"CurrencyCode": currencies[nzCur(req.Currency)], "ReferenceCode": req.Refs["referenceCode"], "InstallmentCount": inst, "InstallmentType": instType,
	} {
		b[k] = v
	}
	b["MAC"] = MAC(c.key, c.merchantNo, c.terminalNo)
	m, err := a.call(ctx, env, "Capture", b)
	if err != nil {
		return vpos.FromError(err)
	}
	return result(m, 0, map[string]string{"txType": "Capture"})
}

// reverseOrReturn iptal (Reverse) ve iade (Return) istekleri: referans no varsa onunla, yoksa sipariş no ile.
func (a *Adapter) reverseOrReturn(ctx context.Context, env *vpos.Env, op string, fu vpos.FollowUp, amount int64, withAmount bool) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	b := base(c, "MerchantNo:TerminalNo:ReferenceCode:OrderId")
	for k, v := range map[string]any{"CipheredData": nil, "DealerData": nil, "IsEncrypted": nil, "PaymentFacilitatorData": nil, "TransactionType": nz(fu.Refs["txType"], "Sale")} {
		b[k] = v
	}
	ref, oid := fu.Refs["referenceCode"], ""
	if ref != "" {
		b["ReferenceCode"], b["OrderId"] = ref, nil
	} else {
		oid = OrderID(fu.OrderID, true, fu.Refs["secure"] == "1")
		b["ReferenceCode"], b["OrderId"] = nil, oid
	}
	if withAmount {
		b["Amount"], b["CurrencyCode"] = amount, currencies[nzCur(fu.Currency)]
	}
	b["MAC"] = MAC(c.key, c.merchantNo, c.terminalNo, ref, oid)
	m, err := a.call(ctx, env, op, b)
	if err != nil {
		return vpos.FromError(err)
	}
	return result(m, 0, map[string]string{})
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.reverseOrReturn(ctx, env, "Reverse", req.FollowUp, 0, false)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Refs["secure"] == "1" {
		if req.Amount < req.OriginalAmount {
			return vpos.Failure(vpos.ErrUnsupported, "Albaraka'da 3D ile alınan ödemeler yalnızca tam tutar iade edilebilir", "UNSUPPORTED", vpos.TxResult{})
		}
		return a.reverseOrReturn(ctx, env, "Return", req.FollowUp, 0, false)
	}
	return a.reverseOrReturn(ctx, env, "Return", req.FollowUp, req.Amount, true)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	// Sorgu sipariş no'su 3D ve 3D'siz işlemlerde farklı biçimdedir; sonucu belirsiz kalmış işlemde hangisi olduğu
	// bilinmeyebilir: önce bilinen/olası biçim, bulunamazsa diğeri denenir.
	variants := []bool{true, false}
	switch req.Refs["secure"] {
	case "1":
		variants = []bool{true}
	case "0":
		variants = []bool{false}
	}
	var sr *vpos.SearchResult
	for _, secure := range variants {
		sr = a.search(ctx, env, req.OrderID, secure)
		if sr.Found || sr.ErrorKind != "" {
			return sr
		}
	}
	return sr
}

func (a *Adapter) search(ctx context.Context, env *vpos.Env, orderID string, secure bool) *vpos.SearchResult {
	c, err := credsOf(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	b := base(c, "MerchantNo:TerminalNo")
	for k, v := range map[string]any{"CipheredData": nil, "DealerData": nil, "IsEncrypted": "N", "PaymentFacilitatorData": nil,
		"OrderId": OrderID(orderID, true, secure)} {
		b[k] = v
	}
	b["MAC"] = MAC(c.key, c.merchantNo, c.terminalNo)
	m, err := a.call(ctx, env, "TransactionInquiry", b)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	code := respCode(m)
	if code != "0000" && code != "00" {
		sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: respMsg(m), Raw: vpos.Redact(m)}
		if vpos.LooksLikeAuthError(sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	txs := vpos.JList(m, "TransactionData")
	sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Raw: vpos.Redact(m)}
	has := map[string]bool{}
	for _, t := range txs {
		// "1": finansallaşmış / iptal edilmiş işlemler; diğerleri "0".
		if vpos.JStr(t, "TransactionStatus") != "1" {
			continue
		}
		tt := vpos.JStr(t, "TransactionType")
		has[tt] = true
		if tt == "Sale" || tt == "Auth" || tt == "Capture" {
			sr.Found = true
			if sr.Amount == 0 {
				sr.Amount = vpos.ParseMinorInt(vpos.JStr(t, "Amount"))
			}
			sr.AuthCode = nz(sr.AuthCode, vpos.JStr(t, "AuthCode"))
			sr.RRN = nz(sr.RRN, vpos.JStr(t, "ReferenceCode"))
		}
	}
	switch {
	case has["Reverse"]:
		sr.Found, sr.State = true, vpos.SearchCancelled
	case has["Return"]:
		sr.Found, sr.State = true, vpos.SearchRefunded
	case has["Sale"] || has["Capture"]:
		sr.State = vpos.SearchApproved
	case has["Auth"]:
		sr.State = vpos.SearchPreauth
	}
	return sr
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func nzCur(c vpos.Currency) vpos.Currency {
	if c == "" {
		return vpos.TRY
	}
	return c
}
