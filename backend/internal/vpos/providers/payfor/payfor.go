// Package payfor, PayFor (Cordis/Fintech) altyapısını kullanan bankaların bağdaştırıcısıdır:
// QNB Finansbank, Enpara, Ziraat Katılım. API: XML "PayforRequest"; 3D hash: base64(SHA1(...)).
package payfor

import (
	"context"
	"fmt"
	"strings"

	"paymentgateway/internal/vpos"
)

type Bank struct {
	Code, Name, IssuerKey, Color string
	Live, Test                   Endpoints
	// SkipHashCheck: banka 3D dönüş imzasını doğrulanamaz biçimde üretiyorsa (referans kütüphanede Ziraat Katılım) kapatılır.
	SkipHashCheck bool
	// ParaPuan: QNB'nin ParaPuanInquiry / ParaPuanAuth işlemleri (API dokümanı §5.11–5.15) bu bankada açıktır.
	ParaPuan bool
	Notes    []string
}

type Endpoints struct{ API, Gate string }

var banks = []Bank{
	{Code: "qnb", Name: "QNB (Finansbank)", IssuerKey: "qnb", Color: "#7a1f8a", ParaPuan: true,
		Live: Endpoints{"https://vpos.qnb.com.tr/Gateway/XMLGate.aspx", "https://vpos.qnb.com.tr/Gateway/Default.aspx"},
		Test: Endpoints{"https://vpostest.qnb.com.tr/Gateway/XMLGate.aspx", "https://vpostest.qnb.com.tr/Gateway/Default.aspx"}},
	{Code: "enpara", Name: "Enpara", IssuerKey: "qnb", Color: "#7b2ff7",
		Live:  Endpoints{"https://vpos.qnb.com.tr/Gateway/XMLGate.aspx", "https://vpos.qnb.com.tr/Gateway/Default.aspx"},
		Test:  Endpoints{"https://vpostest.qnb.com.tr/Gateway/XMLGate.aspx", "https://vpostest.qnb.com.tr/Gateway/Default.aspx"},
		Notes: []string{"Enpara sanal POS'u QNB PayFor altyapısını kullanır; adresler bankanızın verdiğiyle farklıysa 'Özel URL' alanlarını doldurun."}},
	{Code: "ziraatkatilim", Name: "Ziraat Katılım", IssuerKey: "ziraatkatilim", Color: "#0a7a3d", SkipHashCheck: true,
		Live:  Endpoints{"https://vpos.ziraatkatilim.com.tr/Mpi/XMLGate.aspx", "https://vpos.ziraatkatilim.com.tr/Mpi/Default.aspx"},
		Test:  Endpoints{"https://payfortestziraatkatilim.cordisnetwork.com/Mpi/XMLGate.aspx", "https://payfortestziraatkatilim.cordisnetwork.com/Mpi/Default.aspx"},
		Notes: []string{"Ziraat Katılım 3D dönüş imzası doğrulanamadığından (banka kaynaklı) bu banka için imza kontrolü yapılmaz; ödeme sonucu bankaya yeniden sorgulanarak teyit edilir."}},
}

type Adapter struct{ bank Bank }

func init() {
	for _, b := range banks {
		vpos.Register(&Adapter{bank: b})
	}
}

func (a *Adapter) Definition() vpos.Definition {
	caps := []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch}
	pointsNote := "PayFor API'sinde puan işlemleri için standart bir alan yoktur; puan işlemleri desteklenmez."
	if a.bank.ParaPuan {
		caps = append(caps, vpos.CapPointsSale, vpos.CapPointsRefund, vpos.CapPointsInquiry)
		pointsNote = "ParaPuan ile ödemede tutarın tamamı puanla, tek çekim ve 3D'siz ödenir (kısmi puan kullanımı desteklenmez). Puanlı satışın iadesi farklı gün sonunda yapılabilir."
	}
	return vpos.Definition{
		Code: a.bank.Code, Name: a.bank.Name, Group: vpos.GroupBank, Family: "payfor", IssuerKey: a.bank.IssuerKey,
		Description: a.bank.Name + " Sanal POS (PayFor)",
		CredentialFields: []vpos.CredentialField{
			{Key: "mbrId", Label: "Üye Kodu (MbrId)", Required: true, Placeholder: "5"},
			{Key: "merchantId", Label: "Üye İşyeri No (MerchantId)", Required: true},
			{Key: "userCode", Label: "Kullanıcı Kodu (UserCode)", Required: true},
			{Key: "userPass", Label: "Kullanıcı Şifresi (UserPass)", Secret: true, Required: true, Type: "password"},
			{Key: "merchantPass", Label: "3D Anahtarı (MerchantPass)", Secret: true, Required: true, Type: "password"},
			{Key: "threeDModel", Label: "3D Modeli", Type: "select", Default: "3DPay", Options: []vpos.FieldOption{
				{Value: "3DPay", Label: "3D Pay (banka tahsilatı tamamlar)"}, {Value: "3DModel", Label: "3D Model (sonrasında provizyon çağrısı)"},
			}},
			{Key: "apiUrl", Label: "Özel API URL (opsiyonel)"},
			{Key: "gateUrl", Label: "Özel 3D Gate URL (opsiyonel)"},
		},
		Capabilities: caps,
		Notes:        append([]string{pointsNote}, a.bank.Notes...),
		ThreeDModels: []string{"3DPay", "3DModel"}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: a.bank.Color,
	}
}

func (a *Adapter) urls(env *vpos.Env) Endpoints {
	e := a.bank.Live
	if env.Environment == vpos.EnvTest {
		e = a.bank.Test
	}
	return Endpoints{API: env.Creds.Opt("apiUrl", e.API), Gate: env.Creds.Opt("gateUrl", e.Gate)}
}

type acct struct{ mbrID, merchantID, user, pass, merchantPass string }

func load(env *vpos.Env, needKey bool) (*acct, error) {
	var a acct
	var err error
	if a.mbrID, err = env.Creds.Req("mbrId"); err != nil {
		return nil, err
	}
	if a.merchantID, err = env.Creds.Req("merchantId"); err != nil {
		return nil, err
	}
	if a.user, err = env.Creds.Req("userCode"); err != nil {
		return nil, err
	}
	if a.pass, err = env.Creds.Req("userPass"); err != nil {
		return nil, err
	}
	if needKey {
		if a.merchantPass, err = env.Creds.Req("merchantPass"); err != nil {
			return nil, err
		}
	}
	return &a, nil
}

func (a *acct) base() vpos.Fields {
	return vpos.Fields{vpos.F("MerchantId", a.merchantID), vpos.F("UserCode", a.user), vpos.F("UserPass", a.pass), vpos.F("MbrId", a.mbrID)}
}

func inst(n int) string {
	if n > 1 {
		return vpos.MinorStr(int64(n))
	}
	return "0"
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, body vpos.Fields) (map[string]any, error) {
	xml := vpos.XML("PayforRequest", body, `<?xml version="1.0" encoding="UTF-8"?>`)
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: a.urls(env).API, Headers: map[string]string{"Content-Type": "text/xml; charset=UTF-8"}, Body: []byte(xml)})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("banka HTTP %d", res.Status)
	}
	m, _, err := vpos.ParseXML(res.Body)
	return m, err
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func mapResp(m map[string]any, installment int) *vpos.TxResult {
	code := vpos.Get(m, "ProcReturnCode")
	msg := first(vpos.Get(m, "ErrMsg"), vpos.Get(m, "ErrorMessage"), vpos.Get(m, "TxnResult"))
	res := vpos.TxResult{Code: code, Message: msg, AuthCode: vpos.Get(m, "AuthCode"), RRN: vpos.Get(m, "HostRefNum"), ProviderTxID: vpos.Get(m, "TransId"),
		OrderID: vpos.Get(m, "OrderId"), Installment: installment, Raw: vpos.Redact(m),
		Refs: map[string]string{"orderId": vpos.Get(m, "OrderId"), "transId": vpos.Get(m, "TransId"), "hostRefNum": vpos.Get(m, "HostRefNum")}}
	if code == "00" {
		return vpos.Approved(res)
	}
	if code == "" {
		return vpos.Failure(vpos.ErrTechnical, first(msg, "Bankadan yanıt alınamadı"), "", res)
	}
	// "V0xx" gibi harfle başlayan kodlar doğrulama/yapılandırma hatalarıdır; bankanın reddi sayısal ISO koddur.
	if c := code[0]; (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
		return vpos.Failure(vpos.ErrConfig, first(msg, "İstek doğrulama hatası"), code, res)
	}
	return vpos.Declined(first(msg, "İşlem reddedildi"), code, res)
}

func txType(preauth bool) string {
	if preauth {
		return "PreAuth"
	}
	return "Auth"
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if req.Points != nil {
		return a.paraPuanSale(ctx, env, req)
	}
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	body := append(ac.base(),
		vpos.F("MOTO", "0"), vpos.F("OrderId", req.OrderID), vpos.F("SecureType", "NonSecure"), vpos.F("TxnType", txType(req.IsPreauth())),
		vpos.F("PurchAmount", vpos.Decimal(req.Amount)), vpos.F("Currency", vpos.ISONum(req.Currency)), vpos.F("InstallmentCount", inst(req.Installment)),
		vpos.F("Lang", "TR"), vpos.F("CardHolderName", vpos.ASCIIFold(req.Card.Holder)), vpos.F("Pan", req.Card.Number),
		vpos.F("Expiry", req.Card.MM()+req.Card.YY()), vpos.F("Cvv2", req.Card.CVV))
	m, err := a.call(ctx, env, body)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, req.Installment)
}

// hash3D: base64(SHA1(MbrId+OrderId+PurchAmount+OkUrl+FailUrl+TxnType+InstallmentCount+Rnd+MerchantPass)).
func hash3D(f map[string]string, merchantPass string) string {
	return vpos.SHA1B64(f["MbrId"] + f["OrderId"] + f["PurchAmount"] + f["OkUrl"] + f["FailUrl"] + f["TxnType"] + f["InstallmentCount"] + f["Rnd"] + merchantPass)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if req.Points != nil {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "Puanla ödeme 3D'siz yapılır (secure: false)"})
	}
	ac, err := load(env, true)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	model := env.Creds.Opt("threeDModel", "3DPay")
	if model != "3DModel" {
		model = "3DPay"
	}
	lang := "TR"
	if req.Lang == "en" {
		lang = "EN"
	}
	f := map[string]string{
		"MbrId": ac.mbrID, "MerchantID": ac.merchantID, "UserCode": ac.user, "OrderId": req.OrderID, "Lang": lang, "SecureType": model,
		"TxnType": txType(req.IsPreauth()), "PurchAmount": vpos.Decimal(req.Amount), "InstallmentCount": inst(req.Installment),
		"Currency": vpos.ISONum(req.Currency), "OkUrl": req.CallbackURL, "FailUrl": req.CallbackURL, "Rnd": vpos.RandomAlnum(20),
		"CardHolderName": vpos.ASCIIFold(req.Card.Holder), "Pan": req.Card.Number, "Expiry": req.Card.MM() + req.Card.YY(), "Cvv2": req.Card.CVV,
	}
	f["Hash"] = hash3D(f, ac.merchantPass)
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: a.urls(env).Gate, Method: "POST", Fields: f}, State: map[string]string{"model": model}}, nil
}

// checkHash: base64(SHA1(MbrId... → MerchantId + MerchantPass + OrderId + AuthCode + ProcReturnCode + 3DStatus + ResponseRnd + UserCode)).
func checkHash(cb map[string]string, ac *acct) bool {
	want := vpos.SHA1B64(ac.merchantID + ac.merchantPass + cb["OrderId"] + cb["AuthCode"] + cb["ProcReturnCode"] + cb["3DStatus"] + cb["ResponseRnd"] + ac.user)
	return cb["ResponseHash"] != "" && vpos.SafeEqual(want, cb["ResponseHash"])
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	ac, err := load(env, true)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if !a.bank.SkipHashCheck && !checkHash(cb, ac) {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama imzası (hash) geçersiz", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["OrderId"] != "" && cb["OrderId"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "Sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["3DStatus"] != "1" {
		return vpos.Failure(vpos.Err3DSFailed, first(cb["ErrMsg"], cb["ErrorMessage"], "3D doğrulama başarısız (3DStatus="+cb["3DStatus"]+")"), "3D_"+first(cb["3DStatus"], "NA"), vpos.TxResult{Raw: raw})
	}
	if state["model"] == "3DModel" {
		m, err := a.call(ctx, env, vpos.Fields{vpos.F("RequestGuid", cb["RequestGuid"]), vpos.F("UserCode", ac.user), vpos.F("UserPass", ac.pass), vpos.F("OrderId", req.OrderID), vpos.F("SecureType", "3DModelPayment")})
		if err != nil {
			return vpos.FromError(err)
		}
		return mapResp(m, req.Installment)
	}
	// 3DPay: banka tahsilatı tamamladı
	if a.bank.SkipHashCheck {
		// İmza doğrulanamıyor: sonucu bankaya yeniden sorgulayarak teyit et.
		m, err := a.call(ctx, env, append(ac.base(), vpos.F("OrgOrderId", req.OrderID), vpos.F("SecureType", "Inquiry"), vpos.F("Lang", "TR"), vpos.F("TxnType", "OrderInquiry")))
		if err != nil {
			return vpos.FromError(err)
		}
		return mapResp(m, req.Installment)
	}
	res := vpos.TxResult{Code: cb["ProcReturnCode"], Message: first(cb["ErrMsg"], cb["ErrorMessage"]), AuthCode: cb["AuthCode"], RRN: cb["HostRefNum"], ProviderTxID: cb["TransId"], OrderID: cb["OrderId"],
		Installment: req.Installment, Raw: raw, Refs: map[string]string{"orderId": req.OrderID, "transId": cb["TransId"], "hostRefNum": cb["HostRefNum"]}}
	if cb["ProcReturnCode"] == "00" {
		return vpos.Approved(res)
	}
	return vpos.Declined(first(res.Message, "İşlem reddedildi"), cb["ProcReturnCode"], res)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, append(ac.base(), vpos.F("OrgOrderId", req.OrderID), vpos.F("SecureType", "NonSecure"), vpos.F("TxnType", "PostAuth"),
		vpos.F("PurchAmount", vpos.Decimal(req.Amount)), vpos.F("Currency", vpos.ISONum(req.Currency)), vpos.F("Lang", "TR")))
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, 0)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, append(ac.base(), vpos.F("OrgOrderId", req.OrderID), vpos.F("SecureType", "NonSecure"), vpos.F("TxnType", "Void"),
		vpos.F("Currency", vpos.ISONum(req.Currency)), vpos.F("Lang", "TR")))
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, 0)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, append(ac.base(), vpos.F("SecureType", "NonSecure"), vpos.F("Lang", "TR"), vpos.F("OrgOrderId", req.OrderID), vpos.F("TxnType", "Refund"),
		vpos.F("PurchAmount", vpos.Decimal(req.Amount)), vpos.F("Currency", vpos.ISONum(req.Currency))))
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, 0)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	ac, err := load(env, false)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	m, err := a.call(ctx, env, append(ac.base(), vpos.F("OrgOrderId", req.OrderID), vpos.F("SecureType", "Inquiry"), vpos.F("Lang", "TR"), vpos.F("TxnType", "OrderInquiry")))
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	code := vpos.Get(m, "ProcReturnCode")
	msg := first(vpos.Get(m, "ErrMsg"), vpos.Get(m, "ErrorMessage"))
	if code != "00" {
		if code != "" && ((code[0] >= 'A' && code[0] <= 'Z') || (code[0] >= 'a' && code[0] <= 'z')) && !strings.Contains(strings.ToLower(msg), "bulunamad") && !strings.Contains(strings.ToLower(msg), "not found") {
			return &vpos.SearchResult{State: vpos.SearchUnknown, Code: code, Message: msg, ErrorKind: vpos.ErrConfig, Raw: vpos.Redact(m)}
		}
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: msg, Raw: vpos.Redact(m)}
	}
	state := vpos.SearchApproved
	switch strings.ToLower(first(vpos.Get(m, "TxnStatus"), vpos.Get(m, "OrderStatus"), vpos.Get(m, "TxnType"))) {
	case "void", "voided", "iptal":
		state = vpos.SearchCancelled
	case "refund", "refunded", "iade":
		state = vpos.SearchRefunded
	case "preauth":
		state = vpos.SearchPreauth
	}
	return &vpos.SearchResult{Found: true, State: state, Code: code, AuthCode: vpos.Get(m, "AuthCode"), RRN: vpos.Get(m, "HostRefNum"), Raw: vpos.Redact(m)}
}

// paraPuanSale tutarın tamamını ParaPuan ile tahsil eder (TxnType=ParaPuanAuth, §5.12). PurchAmount ve BonusAmount eşit olmalıdır.
func (a *Adapter) paraPuanSale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	switch {
	case !a.bank.ParaPuan:
		return vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	case req.Points.Amount != req.Amount:
		return vpos.FromError(&vpos.ConfigError{Msg: "ParaPuan ile ödemede tutarın tamamı puanla ödenmelidir (points.amount = amount)"})
	case req.Currency != vpos.TRY || req.Installment > 1 || req.IsPreauth():
		return vpos.FromError(&vpos.ConfigError{Msg: "ParaPuan ile ödeme yalnızca TL, tek çekim satış olarak yapılır"})
	}
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	amt := vpos.Decimal(req.Amount)
	body := append(ac.base(),
		vpos.F("MOTO", "0"), vpos.F("OrderId", req.OrderID), vpos.F("SecureType", "NonSecure"), vpos.F("TxnType", "ParaPuanAuth"),
		vpos.F("PurchAmount", amt), vpos.F("BonusAmount", amt), vpos.F("Currency", "949"), vpos.F("Lang", "TR"),
		vpos.F("CardHolderName", vpos.ASCIIFold(req.Card.Holder)), vpos.F("Pan", req.Card.Number),
		vpos.F("Expiry", req.Card.MM()+req.Card.YY()), vpos.F("Cvv2", req.Card.CVV))
	m, err := a.call(ctx, env, body)
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResp(m, 1)
	if res.Approved() {
		res.PointsUsed = req.Points.Amount
		if res.Refs["orderId"] == "" {
			res.Refs["orderId"] = req.OrderID
		}
	}
	return res
}

// PointsInquiry kartın kullanılabilir ParaPuan bakiyesini sorgular (TxnType=ParaPuanInquiry, §5.11).
// Kullanılabilir tutar AvailablePoint (HSBC kökenli kartlarda KullanilabilirNakitPuanTutari) alanındadır.
func (a *Adapter) PointsInquiry(ctx context.Context, env *vpos.Env, req *vpos.PointsInquiryRequest) *vpos.PointsInquiryResult {
	fail := func(r *vpos.TxResult) *vpos.PointsInquiryResult {
		return &vpos.PointsInquiryResult{Code: r.Code, Message: r.Message, ErrorKind: r.ErrorKind, Raw: r.Raw}
	}
	if !a.bank.ParaPuan {
		return fail(vpos.Failure(vpos.ErrUnsupported, "Bu sağlayıcıda puan sorgulama yok", "UNSUPPORTED", vpos.TxResult{}))
	}
	ac, err := load(env, false)
	if err != nil {
		return fail(vpos.FromError(err))
	}
	m, err := a.call(ctx, env, append(ac.base(),
		vpos.F("OrderId", req.OrderID), vpos.F("SecureType", "Inquiry"), vpos.F("TxnType", "ParaPuanInquiry"), vpos.F("Currency", "949"), vpos.F("Lang", "TR"),
		vpos.F("CardHolderName", vpos.ASCIIFold(req.Card.Holder)), vpos.F("Pan", req.Card.Number),
		vpos.F("Expiry", req.Card.MM()+req.Card.YY()), vpos.F("Cvv2", req.Card.CVV)))
	if err != nil {
		return fail(vpos.FromError(err))
	}
	if r := mapResp(m, 0); !r.Approved() {
		return fail(r)
	}
	out := &vpos.PointsInquiryResult{OK: true, Code: "00", Raw: vpos.Redact(m)}
	for _, k := range []struct{ key, name string }{
		{"AvailablePoint", "ParaPuan"}, {"KullanilabilirNakitPuanTutari", "Nakit puan"}, {"KullanilabilirMilPuanTutari", "Mil puan"},
	} {
		if v := vpos.Get(m, k.key); v != "" {
			b := vpos.PointBalance{Name: k.name, Value: v, AmountMinor: vpos.ParseMinor(v)}
			out.Balances = append(out.Balances, b)
			if k.key != "KullanilabilirMilPuanTutari" && out.TotalAmount == 0 {
				out.TotalAmount = b.AmountMinor
			}
		}
	}
	return out
}
