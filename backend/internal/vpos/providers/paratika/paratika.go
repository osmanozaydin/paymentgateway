// Package paratika, Paratika (Asseco SEE / Payten) ödeme geçidi bağdaştırıcısıdır.
//
// Tüm istekler form-encoded POST'tur; kimlik bilgileri (MERCHANT, MERCHANTUSER, MERCHANTPASSWORD) her istekte gönderilir,
// yanıt JSON'dur. responseCode "00" onay, "99" red, "98" genel hata.
// 3D (3D Pay): ACTION=SESSIONTOKEN ile ödeme oturumu açılır → kart bilgisi müşterinin tarayıcısından
// .../post/sale3d/{sessionToken} adresine POST edilir → Paratika 3D'yi ve tahsilatı tamamlayıp RETURNURL'e döner.
// Dönüş imzası: sdSha512 = hex(SHA512(merchantPaymentId|customerId|sessionToken|responseCode|random|secretKey)).
//
// Aynı Payten "API v2" altyapısını VakıfPayS ve ZiraatPay de kullanır; yalnızca adresler ve marka farklıdır.
//
// Kaynak: https://vpos.paratika.com.tr/paratika/api/v2/doc, https://pos.vakifpays.com.tr/vakifpays/api/v2/doc,
// https://vpos.ziraatpay.com.tr/ziraatpay/api/v2/doc
package paratika

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"paymentgateway/internal/vpos"
)

// Brand, Payten API v2 altyapısını kullanan bir ödeme kuruluşudur.
type Brand struct {
	Code, Name, Description, Color string
	Live, Test                     string // API v2 taban adresleri
	Notes                          []string
}

var brands = []Brand{
	{Code: "paratika", Name: "Paratika", Description: "Paratika (Asseco SEE) ödeme geçidi", Color: "#f39200",
		Live: "https://vpos.paratika.com.tr/paratika/api/v2", Test: "https://test.paratika.com.tr/paratika/api/v2"},
	{Code: "vakifpays", Name: "VakıfPayS", Description: "VakıfPayS ödeme kuruluşu (Payten API v2)", Color: "#f6a800",
		Live: "https://pos.vakifpays.com.tr/vakifpays/api/v2", Test: "https://testpos.vakifpays.com.tr/vakifpays/api/v2",
		Notes: []string{"API kullanıcısı ve gizli anahtar VakıfPayS üye işyeri panelinden oluşturulur."}},
	{Code: "ziraatpay", Name: "ZiraatPay", Description: "ZiraatPay ödeme kuruluşu (Payten API v2)", Color: "#e30a17",
		Live: "https://vpos.ziraatpay.com.tr/ziraatpay/api/v2", Test: "https://test.ziraatpay.com.tr/ziraatpay/api/v2",
		Notes: []string{"API kullanıcısı ve gizli anahtar ZiraatPay üye işyeri panelinden oluşturulur."}},
}

type Adapter struct{ b Brand }

func init() {
	for _, b := range brands {
		vpos.Register(&Adapter{b: b})
	}
}

func (a *Adapter) brand() Brand {
	if a.b.Code == "" {
		return brands[0]
	}
	return a.b
}

func (a *Adapter) Definition() vpos.Definition {
	b := a.brand()
	return vpos.Definition{
		Code: b.Code, Name: b.Name, Group: vpos.GroupPSP, Family: "payten-v2", Description: b.Description,
		CredentialFields: []vpos.CredentialField{
			{Key: "merchant", Label: "Üye işyeri no (MERCHANT)", Required: true, Placeholder: "10000000"},
			{Key: "merchantUser", Label: "API kullanıcısı (MERCHANTUSER)", Required: true, Placeholder: "api@magazam.com"},
			{Key: "merchantPassword", Label: "API şifresi (MERCHANTPASSWORD)", Secret: true, Required: true, Type: "password"},
			{Key: "secretKey", Label: "Gizli anahtar (secret key)", Secret: true, Required: true, Type: "password", Help: "3D dönüş imzasını (sdSha512) doğrulamak için. Üye işyeri paneli → Üye işyeri ayarları."},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: append([]string{
			"Ön provizyon yalnızca 3D'siz yapılabilir.",
			"Gün sonu kapanmadan iade yapılamaz; aynı gün için iptal kullanılır.",
			"Puan işlemleri desteklenmez.",
		}, b.Notes...),
		DocsURL: b.Live + "/doc", ThreeDModels: []string{"3d_pay"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: b.Color,
	}
}

// ConfirmsAsync: 3D ile tahsilat Paratika'da tamamlanır.
func (a *Adapter) ConfirmsAsync() bool { return true }

func (a *Adapter) baseURL(env *vpos.Env) string {
	b := a.brand()
	if env.Environment == vpos.EnvTest {
		return b.Test
	}
	return b.Live
}

type creds struct{ merchant, user, pass, secret string }

func credsOf(env *vpos.Env) (creds, error) {
	var c creds
	var err error
	if c.merchant, err = env.Creds.Req("merchant"); err != nil {
		return c, err
	}
	if c.user, err = env.Creds.Req("merchantUser"); err != nil {
		return c, err
	}
	if c.pass, err = env.Creds.Req("merchantPassword"); err != nil {
		return c, err
	}
	c.secret = env.Creds.Opt("secretKey", "")
	return c, nil
}

// CallbackHash 3D dönüşündeki sdSha512'nin beklenen değeri.
func CallbackHash(secret string, cb map[string]string) string {
	return vpos.SHA512Hex(strings.Join([]string{cb["merchantPaymentId"], cb["customerId"], cb["sessionToken"], cb["responseCode"], cb["random"], secret}, "|"))
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

var supported = map[vpos.Currency]bool{vpos.TRY: true, vpos.USD: true, vpos.EUR: true, vpos.GBP: true}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, c creds, action string, f map[string]string) (map[string]any, error) {
	form := map[string]string{"ACTION": action, "MERCHANT": c.merchant, "MERCHANTUSER": c.user, "MERCHANTPASSWORD": c.pass}
	for k, v := range f {
		if v != "" {
			form[k] = v
		}
	}
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: a.baseURL(env), Body: []byte(vpos.FormEncode(form)), Headers: map[string]string{
		"Content-Type": "application/x-www-form-urlencoded; charset=UTF-8", "Accept": "application/json",
	}})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("%s HTTP %d", a.brand().Name, res.Status)
	}
	return vpos.ParseJSON(res.Body)
}

// Hata kodları: ERR100xx istek/yapılandırma, ERR200xx banka (ISO-8583), ERR300xx 3D.
func classify(m map[string]any, r vpos.TxResult) *vpos.TxResult {
	rc, ec := vpos.JStr(m, "responseCode"), vpos.JStr(m, "errorCode")
	msg := nz(vpos.JStr(m, "errorMsg"), nz(vpos.JStr(m, "responseMsg"), vpos.JStr(m, "pgTranErrorText")))
	r.Code, r.Message = nz(ec, rc), msg
	switch {
	case rc == "00":
		return vpos.Approved(r)
	case strings.HasPrefix(ec, "ERR300"):
		return vpos.Failure(vpos.Err3DSFailed, nz(msg, "3D doğrulama başarısız"), ec, r)
	case strings.HasPrefix(ec, "ERR100") && vpos.LooksLikeAuthError(msg):
		return vpos.Failure(vpos.ErrConfig, nz(msg, "Paratika kimlik bilgileri hatalı"), ec, r)
	case strings.HasPrefix(ec, "ERR100"):
		return vpos.Failure(vpos.ErrInvalidRequest, nz(msg, "Paratika isteği reddetti"), ec, r)
	}
	return vpos.Declined(nz(msg, "İşlem reddedildi"), nz(r.Code, "DECLINED"), r)
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Paratika puanla ödemeyi desteklemiyor"}
	case !supported[req.Currency]:
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func customer(req *vpos.PaymentRequest) map[string]string {
	id := req.Customer.Email
	if id == "" {
		id = "guest-" + req.OrderID
	}
	return map[string]string{
		"CUSTOMER": id, "CUSTOMERNAME": nz(vpos.ASCIIFold(req.Customer.Name), nz(vpos.ASCIIFold(req.Card.Holder), "Musteri")),
		"CUSTOMEREMAIL": req.Customer.Email, "CUSTOMERIP": req.Customer.IP, "CUSTOMERPHONE": req.Customer.Phone, "CUSTOMERUSERAGENT": req.Customer.UserAgent,
	}
}

func txResult(m map[string]any, kind string, installment int) vpos.TxResult {
	return vpos.TxResult{AuthCode: vpos.JStr(m, "pgTranApprCode"), RRN: vpos.JStr(m, "pgTranRefId"), ProviderTxID: vpos.JStr(m, "pgTranId"),
		OrderID: vpos.JStr(m, "merchantPaymentId"), Installment: installment,
		Refs: map[string]string{"kind": kind, "pgTranId": vpos.JStr(m, "pgTranId")}, Raw: vpos.Redact(m)}
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	action := "SALE"
	if req.IsPreauth() {
		action = "PREAUTH"
	}
	f := customer(req)
	for k, v := range map[string]string{
		"MERCHANTPAYMENTID": req.OrderID, "AMOUNT": vpos.Decimal(req.Amount), "CURRENCY": string(req.Currency), "INSTALLMENTS": strconv.Itoa(max(req.Installment, 1)),
		"CARDPAN": req.Card.Number, "CARDEXPIRY": req.Card.MM() + "." + req.Card.ExpYear, "CARDCVV": req.Card.CVV,
		"NAMEONCARD": nz(vpos.ASCIIFold(req.Card.Holder), "KART SAHIBI"),
	} {
		f[k] = v
	}
	m, err := a.call(ctx, env, c, action, f)
	if err != nil {
		return vpos.FromError(err)
	}
	return classify(m, txResult(m, req.Kind, req.Installment))
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if req.IsPreauth() {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "Paratika'da 3D ön provizyon desteklenmiyor"})
	}
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if c.secret == "" {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "Paratika 3D için gizli anahtar (secretKey) gerekli"})
	}
	f := customer(&req.PaymentRequest)
	for k, v := range map[string]string{
		"SESSIONTYPE": "PAYMENTSESSION", "RETURNURL": req.CallbackURL, "MERCHANTPAYMENTID": req.OrderID,
		"AMOUNT": vpos.Decimal(req.Amount), "CURRENCY": string(req.Currency),
	} {
		f[k] = v
	}
	m, err := a.call(ctx, env, c, "SESSIONTOKEN", f)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	token := vpos.JStr(m, "sessionToken")
	if vpos.JStr(m, "responseCode") != "00" || token == "" {
		r := classify(m, vpos.TxResult{Raw: vpos.Redact(m)})
		if r.Approved() {
			r = vpos.Failure(vpos.ErrConfig, "Paratika ödeme oturumu açılamadı", "NO_SESSION", *r)
		}
		return nil, r
	}
	return &vpos.ThreeDSBegin{
		Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Method: "POST", Action: a.baseURL(env) + "/post/sale3d/" + token, Fields: map[string]string{
			"cardOwner": nz(vpos.ASCIIFold(req.Card.Holder), "KART SAHIBI"), "pan": req.Card.Number, "expiryMonth": req.Card.MM(),
			"expiryYear": req.Card.ExpYear, "cvv": req.Card.CVV, "installmentCount": strconv.Itoa(max(req.Installment, 1)),
		}},
		State: map[string]string{"session": token, "customer": f["CUSTOMER"]},
	}, nil
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if cb["merchantPaymentId"] != req.OrderID || (cb["sessionToken"] != "" && cb["sessionToken"] != state["session"]) {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtı bu ödemeye ait değil", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	r := vpos.TxResult{AuthCode: cb["pgTranApprCode"], RRN: cb["pgTranRefId"], ProviderTxID: cb["pgTranId"], OrderID: req.OrderID,
		Installment: req.Installment, Refs: map[string]string{"kind": req.Kind, "pgTranId": cb["pgTranId"]}, Raw: raw}
	signed := c.secret != "" && cb["sdSha512"] != "" && vpos.SafeEqualFold(CallbackHash(c.secret, cb), cb["sdSha512"])
	if !signed {
		// İmza doğrulanamadı: sonuca güvenmek yerine Paratika'da sorgula.
		sr := a.Search(ctx, env, &vpos.SearchRequest{FollowUp: vpos.FollowUp{OrderID: req.OrderID, Currency: req.Currency, OriginalAmount: req.Amount}})
		if sr.Found && sr.State == vpos.SearchApproved && sr.Amount == req.Amount {
			r.Message = "Paratika sorgusu ile doğrulandı"
			return vpos.Approved(r)
		}
		return vpos.Failure(vpos.Err3DSFailed, "3D dönüş imzası geçersiz", "HASH_MISMATCH", r)
	}
	cbm := map[string]any{}
	for k, v := range cb {
		cbm[k] = v
	}
	return classify(cbm, r)
}

func follow(f vpos.FollowUp) map[string]string {
	if id := f.Refs["pgTranId"]; id != "" {
		return map[string]string{"PGTRANID": id}
	}
	return map[string]string{"MERCHANTPAYMENTID": f.OrderID}
}

func (a *Adapter) op(ctx context.Context, env *vpos.Env, action string, f map[string]string, okMsg string) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, c, action, f)
	if err != nil {
		return vpos.FromError(err)
	}
	r := classify(m, vpos.TxResult{ProviderTxID: vpos.JStr(m, "pgTranId"), Refs: map[string]string{}, Raw: vpos.Redact(m)})
	if r.Approved() && r.Message == "" {
		r.Message = okMsg
	}
	if r.ErrorKind == vpos.ErrInvalidRequest {
		r.Status, r.ErrorKind = vpos.StatusDeclined, vpos.ErrDeclined
	}
	return r
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	f := follow(req.FollowUp)
	f["AMOUNT"] = vpos.Decimal(req.Amount)
	return a.op(ctx, env, "POSTAUTH", f, "Ön provizyon kapatıldı")
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.op(ctx, env, "VOID", follow(req.FollowUp), "İşlem iptal edildi")
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	f := follow(req.FollowUp)
	f["AMOUNT"], f["CURRENCY"] = vpos.Decimal(req.Amount), string(req.Currency)
	return a.op(ctx, env, "REFUND", f, "İade edildi")
}

// Search QUERYTRANSACTION ile işlemi sorgular. Yanıt biçimi tam belgelenmediği için tanınmayan yanıtlar
// "bilinmiyor" sayılır; bu durumda ödeme durumu değiştirilmez.
func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	c, err := credsOf(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	m, err := a.call(ctx, env, c, "QUERYTRANSACTION", follow(req.FollowUp))
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	if vpos.JStr(m, "responseCode") != "00" {
		sr := &vpos.SearchResult{State: vpos.SearchUnknown, Code: vpos.JStr(m, "errorCode"), Message: nz(vpos.JStr(m, "errorMsg"), vpos.JStr(m, "responseMsg")), Raw: vpos.Redact(m)}
		if vpos.LooksLikeAuthError(sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	list := vpos.JList(m, "transactionList")
	if len(list) == 0 {
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Raw: vpos.Redact(m)}
	}
	sr := &vpos.SearchResult{Found: true, State: vpos.SearchUnknown, Raw: vpos.Redact(m)}
	voided := false
	for _, t := range list {
		typ, st := strings.ToUpper(vpos.JStr(t, "transactionType")), strings.ToUpper(vpos.JStr(t, "transactionStatus"))
		amt := vpos.ParseMinor(vpos.JStr(t, "amount"))
		if st != "AP" {
			if (typ == "SALE" || typ == "PREAUTH") && sr.State == vpos.SearchUnknown && (st == "FA" || st == "DE") {
				sr.State = vpos.SearchDeclined
			}
			continue
		}
		switch typ {
		case "SALE", "POSTAUTH":
			sr.State, sr.Amount = vpos.SearchApproved, amt
			sr.AuthCode = vpos.JStr(t, "pgTranApprCode")
		case "PREAUTH":
			if sr.State == vpos.SearchUnknown || sr.State == vpos.SearchDeclined {
				sr.State, sr.Amount = vpos.SearchPreauth, amt
			}
		case "VOID":
			voided = true
		case "REFUND", "PTREFUND":
			sr.Refunded += amt
		}
	}
	if voided {
		sr.State = vpos.SearchCancelled
		return sr
	}
	if sr.State == vpos.SearchApproved && sr.Refunded > 0 {
		sr.State = vpos.SearchPartiallyRefunded
		if sr.Refunded >= sr.Amount {
			sr.State = vpos.SearchRefunded
		}
	}
	return sr
}
