// Package lidio, Lidio (eski Mobilexpress) ödeme altyapısı bağdaştırıcısıdır.
//
// Kimlik: her istekte "Authorization: MxS2S <API anahtarı>" ve "MerchantCode: <üye işyeri kodu>" başlıkları.
// Ödeme: POST /ProcessPayment (paymentInstrument = NewCard). 3D'de sonuç "RedirectFormCreated" olur ve redirectForm HTML'i
// Lidio'nun barındırılan 3D sayfasına götürür; tarayıcı returnUrl'e OrderId, SystemTransId, Result (3DSuccess/3DFailed),
// TotalAmount, InstallmentCount, MDStatus sorgu parametreleriyle döner. Bu dönüş imzasız olduğundan sipariş, işlem no ve
// tutar karşılaştırılır; tahsilat ancak /FinishPaymentProcess çağrısıyla (bankaya giden asıl provizyon) gerçekleşir.
// Diğer: /Postauth, /Cancel, /Refund, /PaymentInquiry.
//
// Kaynak: https://developer.lidio.com/docs/api-documentation
package lidio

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
		Code: "lidio", Name: "Lidio", Group: vpos.GroupPSP, Family: "lidio", Description: "Lidio (Mobilexpress) ödeme altyapısı",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantCode", Label: "Üye işyeri kodu (MerchantCode)", Required: true},
			{Key: "apiKey", Label: "API anahtarı (MxS2S)", Secret: true, Required: true, Type: "password", Help: "Lidio'nun ürettiği sunucudan sunucuya API anahtarı."},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Canlı ortamda API çağrıları Lidio'da tanımlı IP adreslerinden gelmelidir; sunucu IP'nizi Lidio'ya bildirin.",
			"3D doğrulama Lidio'nun barındırılan sayfasında yapılır; tahsilat dönüşte FinishPaymentProcess ile tamamlanır.",
			"Hangi banka POS'unun kullanılacağı Lidio panelindeki yönlendirme ayarlarına göre belirlenir.",
		},
		DocsURL: "https://developer.lidio.com/docs/api-documentation", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#3c87ff",
	}
}

func baseURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://test.lidio.com/api"
	}
	return "https://api.lidio.com"
}

func call(ctx context.Context, env *vpos.Env, path string, body any) (map[string]any, error) {
	code, err := env.Creds.Req("merchantCode")
	if err != nil {
		return nil, err
	}
	key, err := env.Creds.Req("apiKey")
	if err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(body)
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: baseURL(env) + path, Body: payload, Headers: map[string]string{
		"Content-Type": "application/json", "Accept": "application/json", "Authorization": "MxS2S " + key, "MerchantCode": code}})
	if err != nil {
		return nil, err
	}
	if res.Status == 401 || res.Status == 403 {
		return nil, &vpos.ConfigError{Msg: "Lidio API anahtarı veya MerchantCode hatalı"}
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("Lidio HTTP %d", res.Status)
	}
	return vpos.ParseJSON(res.Body)
}

func nzs(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func dec(minor int64) json.Number { return json.Number(vpos.Decimal(minor)) }

func pos(m map[string]any, k string) string {
	return vpos.JStr(m, "paymentInfo", "acquirerResultDetail", "pos", k)
}

func classify(m map[string]any, r vpos.TxResult) *vpos.TxResult {
	r.Raw = vpos.Redact(m)
	if r.AuthCode == "" {
		r.AuthCode, r.RRN = pos(m, "authCode"), pos(m, "rrn")
	}
	result, detail := vpos.JStr(m, "result"), vpos.JStr(m, "resultDetail")
	msg := nzs(vpos.JStr(m, "paymentInfo", "resultCategory", "recommendedUIMessageTR"), nzs(pos(m, "message"), nzs(vpos.JStr(m, "resultMessage"), detail)))
	r.Code, r.Message = nzs(vpos.JStr(m, "paymentInfo", "resultCategory", "categoryCode"), nzs(detail, result)), msg
	switch result {
	case "Success":
		r.Code, r.Message = "", ""
		return vpos.Approved(r)
	case "InvalidCredential":
		return vpos.Failure(vpos.ErrConfig, nzs(msg, "Lidio kimlik bilgileri hatalı"), r.Code, r)
	case "InvalidParameter":
		return vpos.Failure(vpos.ErrInvalidRequest, nzs(msg, "Lidio isteği reddetti"), r.Code, r)
	case "SystemError", "Pending", "Waiting":
		res := vpos.Failure(vpos.ErrTechnical, nzs(msg, "Lidio sonucu belirsiz"), r.Code, r)
		res.Ambiguous = true
		return res
	case "":
		return vpos.Failure(vpos.ErrTechnical, "Lidio'dan yanıt alınamadı", "NO_RESULT", r)
	}
	if detail == "InvalidAmount" || detail == "InvalidInstallment" || detail == "InvalidOrderId" || detail == "DuplicateOrderId" || detail == "InvalidReturnURL" {
		return vpos.Failure(vpos.ErrInvalidRequest, msg, r.Code, r)
	}
	return vpos.Declined(nzs(msg, "İşlem reddedildi"), r.Code, r)
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Lidio bağdaştırıcısı puanla ödemeyi desteklemiyor"}
	case req.Currency != vpos.TRY && req.Currency != vpos.USD && req.Currency != vpos.EUR && req.Currency != vpos.GBP:
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	case len(req.OrderID) > 36:
		return &vpos.ConfigError{Msg: "Lidio sipariş numarası en fazla 36 karakter olabilir"}
	}
	return nil
}

func processType(req *vpos.PaymentRequest) string {
	if req.IsPreauth() {
		return "preauth"
	}
	return "sales"
}

func payBody(req *vpos.PaymentRequest, callback string) map[string]any {
	inst := req.Installment
	if inst <= 1 {
		inst = 0 // Lidio: taksitsiz işlemde 0 gönderilir
	}
	var mm, yy int
	fmt.Sscan(req.Card.ExpMonth, &mm)
	fmt.Sscan(req.Card.ExpYear, &yy)
	if yy < 100 {
		yy += 2000
	}
	cust := map[string]string{"email": req.Customer.Email, "name": req.Customer.Name}
	if p := vpos.DigitsOnly(req.Customer.Phone); p != "" {
		cust["phone"] = p
	}
	b := map[string]any{
		"orderId": req.OrderID, "totalAmount": dec(req.Amount), "currency": string(req.Currency), "customerInfo": cust,
		"paymentInstrument": "NewCard",
		"paymentInstrumentInfo": map[string]any{"newCard": map[string]any{
			"processType": processType(req), "cardInfo": map[string]any{"cardHolderName": req.Card.Holder, "cardNumber": req.Card.Number, "lastMonth": mm, "lastYear": yy},
			"cvv": req.Card.CVV, "use3DSecure": callback != "", "installmentCount": inst, "loyaltyPointUsage": "None",
			"termsConditionsApproved": true, "merchantDataShareApproved": true,
		}},
	}
	if callback != "" {
		b["returnUrl"] = callback
	}
	if req.Customer.IP != "" {
		b["clientIp"] = req.Customer.IP
	}
	return b
}

func refs(m map[string]any, req *vpos.PaymentRequest) map[string]string {
	return map[string]string{"orderId": req.OrderID, "systemTransId": vpos.JStr(m, "paymentInfo", "systemTransId"), "processType": processType(req)}
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	m, err := call(ctx, env, "/ProcessPayment", payBody(req, ""))
	if err != nil {
		return vpos.FromError(err)
	}
	if vpos.JStr(m, "result") == "RedirectFormCreated" {
		return vpos.Declined("Lidio bu işlem için 3D Secure istiyor", "3D_REQUIRED", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	return classify(m, vpos.TxResult{ProviderTxID: vpos.JStr(m, "paymentInfo", "systemTransId"), OrderID: req.OrderID, Installment: req.Installment, Refs: refs(m, req)})
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	m, err := call(ctx, env, "/ProcessPayment", payBody(&req.PaymentRequest, req.CallbackURL))
	if err != nil {
		return nil, vpos.FromError(err)
	}
	form := vpos.JStr(m, "redirectForm")
	if vpos.JStr(m, "result") != "RedirectFormCreated" || form == "" {
		r := classify(m, vpos.TxResult{})
		if r.Approved() {
			r = vpos.Failure(vpos.ErrTechnical, "Lidio 3D sayfası oluşturmadı", "NO_REDIRECT_FORM", *r)
		}
		return nil, r
	}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: form},
		State: map[string]string{"systemTransId": vpos.JStr(m, "paymentInfo", "systemTransId")}}, nil
}

func get(cb map[string]string, k string) string {
	if v, ok := cb[k]; ok {
		return v
	}
	for kk, v := range cb {
		if strings.EqualFold(kk, k) {
			return v
		}
	}
	return ""
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	raw := vpos.RedactStrings(cb)
	fail := func(msg, code string) *vpos.TxResult {
		return vpos.Failure(vpos.Err3DSFailed, msg, code, vpos.TxResult{Raw: raw})
	}
	stid := get(cb, "SystemTransId")
	switch {
	case get(cb, "OrderId") != req.OrderID:
		return fail("3D yanıtı bu ödemeye ait değil", "ORDER_MISMATCH")
	case state["systemTransId"] != "" && stid != state["systemTransId"]:
		return fail("3D yanıtındaki işlem numarası eşleşmiyor", "TRANS_MISMATCH")
	case vpos.ParseMinor(get(cb, "TotalAmount")) != req.Amount:
		return fail("3D yanıtındaki tutar ödeme tutarından farklı", "AMOUNT_MISMATCH")
	case get(cb, "Result") != "3DSuccess":
		return fail("3D doğrulama başarısız (MDStatus="+nzs(get(cb, "MDStatus"), "?")+")", "3D_"+nzs(get(cb, "MDStatus"), "FAILED"))
	}
	m, err := call(ctx, env, "/FinishPaymentProcess", map[string]any{
		"orderId": req.OrderID, "totalAmount": dec(req.Amount), "currency": string(req.Currency), "systemTransId": stid,
		"paymentInstrument": "NewCard", "paymentInstrumentInfo": map[string]any{"newCard": map[string]any{}},
	})
	if err != nil {
		r := vpos.FromError(err)
		if r.ErrorKind != vpos.ErrConfig {
			r.Ambiguous = true
		}
		return r
	}
	r := classify(m, vpos.TxResult{ProviderTxID: stid, OrderID: req.OrderID, Installment: req.Installment,
		Refs: map[string]string{"orderId": req.OrderID, "systemTransId": stid, "processType": processType(&req.PaymentRequest)}})
	r.Raw = map[string]any{"3d": raw, "finish": r.Raw}
	return r
}

func (a *Adapter) op(ctx context.Context, env *vpos.Env, path string, b map[string]any) *vpos.TxResult {
	m, err := call(ctx, env, path, b)
	if err != nil {
		return vpos.FromError(err)
	}
	r := classify(m, vpos.TxResult{Refs: map[string]string{}})
	if r.ErrorKind == vpos.ErrInvalidRequest {
		r.Status, r.ErrorKind = vpos.StatusDeclined, vpos.ErrDeclined
	}
	return r
}

func orderOf(f vpos.FollowUp) string { return nzs(f.Refs["orderId"], f.OrderID) }

func cur(f vpos.FollowUp) string { return string(nzc(f.Currency)) }

func nzc(c vpos.Currency) vpos.Currency {
	if c == "" {
		return vpos.TRY
	}
	return c
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	return a.op(ctx, env, "/Postauth", map[string]any{"orderId": orderOf(req.FollowUp), "totalAmount": dec(req.Amount), "currency": cur(req.FollowUp), "paymentInstrument": "NewCard"})
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.op(ctx, env, "/Cancel", map[string]any{"orderId": orderOf(req.FollowUp), "paymentInstrument": "NewCard"})
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	return a.op(ctx, env, "/Refund", map[string]any{"orderId": orderOf(req.FollowUp), "totalAmount": dec(req.Amount), "currency": cur(req.FollowUp),
		"paymentInstrument": "NewCard", "refundTransId": orderOf(req.FollowUp) + "-R" + vpos.RandomAlnum(8)})
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	pt := nzs(req.FollowUp.Refs["processType"], "sales")
	m, err := call(ctx, env, "/PaymentInquiry", map[string]any{"orderId": orderOf(req.FollowUp), "paymentInstrument": "NewCard",
		"paymentInquiryInstrumentInfo": map[string]any{"card": map[string]any{"processType": pt}}})
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	sr := &vpos.SearchResult{State: vpos.SearchUnknown, AuthCode: pos(m, "authCode"), RRN: pos(m, "rrn"), Code: vpos.JStr(m, "resultDetail"),
		Message: vpos.JStr(m, "resultMessage"), Raw: vpos.Redact(m)}
	amount := vpos.ParseMinor(nzs(vpos.JStr(m, "paymentInfo", "amountProcessed"), vpos.JStr(m, "paymentInfo", "amountRequested")))
	refunded := vpos.ParseMinor(vpos.JStr(m, "totalRefund"))
	sr.Amount, sr.Refunded = amount, refunded
	switch vpos.JStr(m, "result") {
	case "Success":
		sr.Found = true
		switch {
		case vpos.JStr(m, "paymentInfo", "isCancelled") == "true":
			sr.State = vpos.SearchCancelled
		case refunded > 0 && refunded >= amount:
			sr.State = vpos.SearchRefunded
		case refunded > 0:
			sr.State = vpos.SearchPartiallyRefunded
		case pt == "preauth":
			sr.State = vpos.SearchPreauth
		default:
			sr.State = vpos.SearchApproved
		}
	case "Refused":
		sr.Found, sr.State = true, vpos.SearchDeclined
	case "Waiting", "Pending":
		sr.Found, sr.State = true, vpos.SearchPending
	case "InvalidCredential":
		sr.ErrorKind = vpos.ErrConfig
	}
	if sr.Code == "RefTransactionNotFound" {
		sr.Found, sr.State = false, vpos.SearchUnknown
	}
	return sr
}
