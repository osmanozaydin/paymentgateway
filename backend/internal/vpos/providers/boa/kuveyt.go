package boa

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"paymentgateway/internal/vpos"
)

// Kuveyt Türk sanal POS (TDV2.0.0): ödeme XML ile /ServiceGateWay/Home/{Non3DPayGate|ThreeDModelPayGate|ThreeDModelProvisionGate};
// iptal / iade / sorgu SOAP (BOA.Integration.VirtualPos) servisinden.
//
// 3D akışı: ThreeDModelPayGate bankanın ACS formunu (HTML) döndürür → müşteri doğrular → banka OkUrl/FailUrl'e
// "AuthenticationResponse" (URL-kodlu XML) POST eder → ThreeDModelProvisionGate ile MD kullanılarak provizyon alınır.
type Kuveyt struct{}

func init() { vpos.Register(&Kuveyt{}) }

func (a *Kuveyt) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "kuveytturk", Name: "Kuveyt Türk", Group: vpos.GroupParticipation, Family: "boa-kuveyt", IssuerKey: "kuveytturk",
		Description: "Kuveyt Türk Katılım Bankası sanal POS (TDV2.0)",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantId", Label: "Mağaza No (MerchantId)", Required: true, Placeholder: "57902"},
			{Key: "customerId", Label: "Müşteri No (CustomerId)", Required: true, Help: "Kuveyt Türk müşteri numaranız"},
			{Key: "userName", Label: "API Kullanıcı Adı", Required: true, Help: "Sanal POS panelinde tanımladığınız API rolündeki kullanıcı"},
			{Key: "password", Label: "API Kullanıcı Şifresi", Secret: true, Required: true, Type: "password"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Ön provizyon ve puan işlemleri Kuveyt Türk sanal POS API'sinde bulunmaz.",
			"3D'siz (non-secure) satış için bankanın ayrıca yetki vermesi gerekir.",
			"İptal, iade ve sorgulama BOA SOAP servisi üzerinden yapılır; iade kısmi olabilir.",
		},
		DocsURL: "https://www.kuveytturk.com.tr/ticari/nakit-yonetimi/sanal-pos", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR}, Color: "#00854a",
	}
}

func (a *Kuveyt) gatewayURL(env *vpos.Env, action string) string {
	if env.Environment == vpos.EnvTest {
		return "https://boatest.kuveytturk.com.tr/boa.virtualpos.services/Home/" + action
	}
	return "https://sanalpos.kuveytturk.com.tr/ServiceGateWay/Home/" + action
}

func (a *Kuveyt) soapURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://boatest.kuveytturk.com.tr/BOA.Integration.WCFService/BOA.Integration.VirtualPos/VirtualPosService.svc/Basic"
	}
	return "https://boa.kuveytturk.com.tr/BOA.Integration.WCFService/BOA.Integration.VirtualPos/VirtualPosService.svc/Basic"
}

type kCreds struct{ merchantID, customerID, userName, password string }

func kuveytCreds(env *vpos.Env) (kCreds, error) {
	var c kCreds
	var err error
	if c.merchantID, err = env.Creds.Req("merchantId"); err != nil {
		return c, err
	}
	if c.customerID, err = env.Creds.Req("customerId"); err != nil {
		return c, err
	}
	if c.userName, err = env.Creds.Req("userName"); err != nil {
		return c, err
	}
	c.password, err = env.Creds.Req("password")
	return c, err
}

func (a *Kuveyt) validate(req *vpos.PaymentRequest) error {
	switch {
	case req.IsPreauth():
		return &vpos.ConfigError{Msg: "Kuveyt Türk ön provizyonu desteklemiyor"}
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Kuveyt Türk puanla ödemeyi desteklemiyor"}
	case req.Currency != vpos.TRY && req.Currency != vpos.USD && req.Currency != vpos.EUR:
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func (a *Kuveyt) post(ctx context.Context, env *vpos.Env, action string, body string) (*vpos.HTTPResponse, error) {
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: a.gatewayURL(env, action), Body: []byte(body), Headers: map[string]string{"Content-Type": "text/xml; charset=UTF-8"}})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("Kuveyt Türk HTTP %d", res.Status)
	}
	return res, nil
}

// paymentResult ödeme yanıtını (VPosTransactionResponseContract) standart sonuca çevirir.
func paymentResult(m map[string]any, installment int) *vpos.TxResult {
	r := vpos.TxResult{
		Code: vpos.Get(m, "ResponseCode"), Message: vpos.Get(m, "ResponseMessage"), AuthCode: vpos.Get(m, "ProvisionNumber"), RRN: vpos.Get(m, "RRN"),
		ProviderTxID: vpos.Get(m, "Stan"), OrderID: vpos.Get(m, "MerchantOrderId"), Installment: installment,
		MaskedCard: vpos.Get(m, "VPosMessage", "CardNumber"),
		Refs:       map[string]string{"orderId": vpos.Get(m, "OrderId"), "rrn": vpos.Get(m, "RRN"), "stan": vpos.Get(m, "Stan"), "provision": vpos.Get(m, "ProvisionNumber")},
		Raw:        vpos.Redact(m),
	}
	return mapCode(r.Code, r.Message, r)
}

func (a *Kuveyt) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := a.validate(req); err != nil {
		return vpos.FromError(err)
	}
	c, err := kuveytCreds(env)
	if err != nil {
		return vpos.FromError(err)
	}
	amt := vpos.MinorStr(req.Amount)
	body := vpos.XML("KuveytTurkVPosMessage", vpos.Fields{
		vpos.F("MerchantId", c.merchantID), vpos.F("CustomerId", c.customerID), vpos.F("UserName", c.userName),
		vpos.F("APIVersion", apiVersion), vpos.F("HashData", HashData(c.merchantID, req.OrderID, amt, "", "", c.userName, c.password)),
		vpos.F("TransactionType", "Sale"), vpos.F("TransactionSecurity", "1"), vpos.F("MerchantOrderId", req.OrderID),
		vpos.F("Amount", amt), vpos.F("DisplayAmount", amt), vpos.F("CurrencyCode", currencyCodes[req.Currency]), vpos.F("InstallmentCount", installment(req.Installment)),
		vpos.F("CardHolderName", holder(req.Card)), vpos.F("CardNumber", req.Card.Number), vpos.F("CardExpireDateYear", req.Card.YY()),
		vpos.F("CardExpireDateMonth", req.Card.MM()), vpos.F("CardCVV2", req.Card.CVV),
	}, xmlDecl)
	res, err := a.post(ctx, env, "Non3DPayGate", body)
	if err != nil {
		return vpos.FromError(err)
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil {
		return vpos.FromError(perr)
	}
	return paymentResult(m, req.Installment)
}

func (a *Kuveyt) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := a.validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := kuveytCreds(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	amt := vpos.MinorStr(req.Amount)
	phone := vpos.DigitsOnly(req.Customer.Phone)
	if len(phone) > 10 {
		phone = phone[len(phone)-10:]
	}
	body := vpos.XML("KuveytTurkVPosMessage", vpos.Fields{
		vpos.F("MerchantId", c.merchantID), vpos.F("CustomerId", c.customerID), vpos.F("UserName", c.userName),
		vpos.F("APIVersion", apiVersion), vpos.F("TransactionType", "Sale"), vpos.F("TransactionSecurity", "3"),
		vpos.F("InstallmentCount", installment(req.Installment)), vpos.F("Amount", amt), vpos.F("DisplayAmount", amt),
		vpos.F("CurrencyCode", currencyCodes[req.Currency]), vpos.F("MerchantOrderId", req.OrderID),
		vpos.F("OkUrl", req.CallbackURL), vpos.F("FailUrl", req.CallbackURL),
		vpos.F("DeviceData", vpos.Fields{vpos.F("ClientIP", nz(req.Customer.IP, "127.0.0.1")), vpos.F("DeviceChannel", "02")}),
		vpos.F("CardHolderData", vpos.Fields{
			vpos.F("BillAddrCity", "Istanbul"), vpos.F("BillAddrCountry", "792"), vpos.F("BillAddrLine1", "Adres belirtilmedi"),
			vpos.F("BillAddrPostCode", "34000"), vpos.F("BillAddrState", "34"), vpos.F("Email", nz(vpos.ASCIIFold(req.Customer.Email), "musteri@example.com")),
			vpos.F("MobilePhone", vpos.Fields{vpos.F("Cc", "90"), vpos.F("Subscriber", nz(phone, "5000000000"))}),
		}),
		vpos.F("CardHolderName", holder(req.Card)), vpos.F("CardType", cardType(req.Card, req.CardInfo.Brand)), vpos.F("CardNumber", req.Card.Number),
		vpos.F("CardExpireDateYear", req.Card.YY()), vpos.F("CardExpireDateMonth", req.Card.MM()), vpos.F("CardCVV2", req.Card.CVV),
		vpos.F("HashData", HashData(c.merchantID, req.OrderID, amt, req.CallbackURL, req.CallbackURL, c.userName, c.password)),
	}, xmlDecl)
	res, err := a.post(ctx, env, "ThreeDModelPayGate", body)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if looksLikeHTML(res.Body) {
		return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: res.Body}, State: map[string]string{}}, nil
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil {
		return nil, vpos.Failure(vpos.ErrTechnical, "3D formu alınamadı", "NO_3DS_FORM", vpos.TxResult{})
	}
	r := paymentResult(m, req.Installment)
	if r.Approved() { // başlatma adımında "00" gelmesi beklenmez: 3D formu yok demektir
		return nil, vpos.Failure(vpos.ErrTechnical, "3D formu alınamadı", "NO_3DS_FORM", vpos.TxResult{Raw: r.Raw})
	}
	return nil, r
}

func (a *Kuveyt) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, _ map[string]string) *vpos.TxResult {
	c, err := kuveytCreds(env)
	if err != nil {
		return vpos.FromError(err)
	}
	rawAuth, uerr := url.QueryUnescape(cb["AuthenticationResponse"])
	if uerr != nil || rawAuth == "" {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama yanıtı alınamadı", "NO_AUTH_RESPONSE", vpos.TxResult{})
	}
	auth, _, perr := vpos.ParseXML(rawAuth)
	if perr != nil {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama yanıtı çözülemedi", "BAD_AUTH_RESPONSE", vpos.TxResult{})
	}
	raw := vpos.Redact(auth)
	if code := vpos.Get(auth, "ResponseCode"); code != "00" {
		return vpos.Failure(vpos.Err3DSFailed, nz(vpos.Get(auth, "ResponseMessage"), "3D doğrulama başarısız"), "MD_"+nz(code, "NA"), vpos.TxResult{Raw: raw})
	}
	orderID := nz(vpos.Get(auth, "VPosMessage", "MerchantOrderId"), vpos.Get(auth, "MerchantOrderId"))
	amt := vpos.Get(auth, "VPosMessage", "Amount")
	if orderID != req.OrderID || vpos.ParseMinorInt(amt) != req.Amount {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki sipariş/tutar ödemeyle eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	md := vpos.Get(auth, "MD")
	if md == "" {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtında MD yok", "NO_MD", vpos.TxResult{Raw: raw})
	}
	body := vpos.XML("KuveytTurkVPosMessage", vpos.Fields{
		vpos.F("MerchantId", c.merchantID), vpos.F("CustomerId", c.customerID), vpos.F("UserName", c.userName),
		vpos.F("APIVersion", apiVersion), vpos.F("HashData", HashData(c.merchantID, req.OrderID, amt, "", "", c.userName, c.password)),
		vpos.F("CustomerIPAddress", nz(req.Customer.IP, "127.0.0.1")),
		vpos.F("KuveytTurkVPosAdditionalData", vpos.Fields{vpos.F("AdditionalData", vpos.Fields{vpos.F("Key", "MD"), vpos.F("Data", md)})}),
		vpos.F("TransactionType", "Sale"), vpos.F("InstallmentCount", nz(vpos.Get(auth, "VPosMessage", "InstallmentCount"), installment(req.Installment))),
		vpos.F("Amount", amt), vpos.F("DisplayAmount", amt), vpos.F("CurrencyCode", nz(vpos.Get(auth, "VPosMessage", "CurrencyCode"), currencyCodes[req.Currency])),
		vpos.F("MerchantOrderId", req.OrderID), vpos.F("TransactionSecurity", nz(vpos.Get(auth, "VPosMessage", "TransactionSecurity"), "3")),
	}, xmlDecl)
	res, err := a.post(ctx, env, "ThreeDModelProvisionGate", body)
	if err != nil {
		return vpos.FromError(err)
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil {
		return vpos.FromError(perr)
	}
	return paymentResult(m, req.Installment)
}

// ---- SOAP (iptal / iade / sorgu) ----

func prefixed(f vpos.Fields) vpos.Fields {
	out := make(vpos.Fields, len(f))
	for i, kv := range f {
		if sub, ok := kv.V.(vpos.Fields); ok {
			out[i] = vpos.F("ser:"+kv.K, prefixed(sub))
		} else {
			out[i] = vpos.F("ser:"+kv.K, kv.V)
		}
	}
	return out
}

func (a *Kuveyt) soap(ctx context.Context, env *vpos.Env, action string, request vpos.Fields) (map[string]any, error) {
	inner := vpos.XML("ser:"+action, vpos.Fields{vpos.F("ser:request", prefixed(request))}, "")
	body := `<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:ser="http://boa.net/BOA.Integration.VirtualPos/Service"><soapenv:Body>` +
		inner + `</soapenv:Body></soapenv:Envelope>`
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: a.soapURL(env), Body: []byte(body), Headers: map[string]string{
		"Content-Type": "text/xml; charset=UTF-8", "SOAPAction": "http://boa.net/BOA.Integration.VirtualPos/Service/IVirtualPosService/" + action,
	}})
	if err != nil {
		return nil, err
	}
	if res.Body == "" {
		return nil, fmt.Errorf("Kuveyt Türk boş yanıt (HTTP %d)", res.Status)
	}
	m, _, perr := vpos.ParseXML(res.Body)
	if perr != nil {
		return nil, perr
	}
	if f := vpos.GetMap(m, "Body", "Fault"); len(f) > 0 {
		return nil, &vpos.ConfigError{Msg: "Kuveyt Türk servis hatası: " + nz(vpos.Get(f, "faultstring"), "bilinmiyor")}
	}
	return m, nil
}

// vposMessage SOAP isteklerindeki ortak VPosMessage bloğu.
func vposMessage(c kCreds, txType, orderID string, amount, displayAmount, cancelAmount int64, currency vpos.Currency) vpos.Fields {
	amt := vpos.MinorStr(amount)
	return vpos.Fields{
		vpos.F("MerchantId", c.merchantID), vpos.F("CustomerId", c.customerID), vpos.F("UserName", c.userName),
		vpos.F("APIVersion", apiVersion), vpos.F("InstallmentMaturityCommisionFlag", "0"),
		vpos.F("HashData", HashData(c.merchantID, orderID, amt, "", "", c.userName, c.password)),
		vpos.F("SubMerchantId", "0"), vpos.F("CardType", "Visa"), vpos.F("BatchID", "0"), vpos.F("TransactionType", txType),
		vpos.F("InstallmentCount", "0"), vpos.F("Amount", amt), vpos.F("DisplayAmount", vpos.MinorStr(displayAmount)), vpos.F("CancelAmount", vpos.MinorStr(cancelAmount)),
		vpos.F("MerchantOrderId", orderID), vpos.F("FECAmount", "0"), vpos.F("CurrencyCode", currencyCodes[currency]), vpos.F("QeryId", "0"),
		vpos.F("DebtId", "0"), vpos.F("SurchargeAmount", "0"), vpos.F("SGKDebtAmount", "0"), vpos.F("TransactionSecurity", "1"),
	}
}

func (a *Kuveyt) followUp(ctx context.Context, env *vpos.Env, action string, f vpos.FollowUp, amount int64, display int64) *vpos.TxResult {
	c, err := kuveytCreds(env)
	if err != nil {
		return vpos.FromError(err)
	}
	if f.Refs["orderId"] == "" {
		return vpos.FromError(&vpos.ConfigError{Msg: "Bankanın sipariş numarası (OrderId) bulunamadı"})
	}
	req := vpos.Fields{
		vpos.F("IsFromExternalNetwork", "true"), vpos.F("BusinessKey", "0"), vpos.F("ResourceId", "0"), vpos.F("ActionId", "0"), vpos.F("LanguageId", "0"),
		vpos.F("CustomerId", c.customerID), vpos.F("MailOrTelephoneOrder", "true"), vpos.F("Amount", vpos.MinorStr(amount)), vpos.F("MerchantId", c.merchantID),
		vpos.F("OrderId", f.Refs["orderId"]), vpos.F("RRN", f.Refs["rrn"]), vpos.F("Stan", f.Refs["stan"]), vpos.F("ProvisionNumber", f.Refs["provision"]),
		vpos.F("VPosMessage", vposMessage(c, action, f.OrderID, amount, display, amount, f.Currency)),
	}
	m, err := a.soap(ctx, env, action, req)
	if err != nil {
		return vpos.FromError(err)
	}
	result := vpos.GetMap(m, "Body", action+"Response", action+"Result")
	value := vpos.GetMap(result, "Value")
	r := vpos.TxResult{Code: vpos.Get(value, "ResponseCode"), Message: vpos.Get(value, "ResponseMessage"), RRN: vpos.Get(value, "RRN"),
		AuthCode: vpos.Get(value, "ProvisionNumber"), ProviderTxID: vpos.Get(value, "Stan"), Raw: vpos.Redact(m)}
	if r.Code == "" {
		r.Code = nz(vpos.Get(result, "Results", "Result", "ErrorCode"), "NO_RESPONSE")
	}
	if r.Code != "00" && r.Message == "" {
		r.Message = vpos.Get(result, "Results", "Result", "ErrorMessage")
	}
	return mapCode(r.Code, r.Message, r)
}

func (a *Kuveyt) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.followUp(ctx, env, "SaleReversal", req.FollowUp, req.OriginalAmount, req.OriginalAmount)
}

func (a *Kuveyt) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	action := "DrawBack"
	if req.Amount < req.OriginalAmount {
		action = "PartialDrawback"
	}
	return a.followUp(ctx, env, action, req.FollowUp, req.Amount, 0)
}

func (a *Kuveyt) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	c, err := kuveytCreds(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	start := req.TransactionDate
	if start.IsZero() {
		start = time.Now().AddDate(0, 0, -30)
	}
	start, end := start.AddDate(0, 0, -1), time.Now().AddDate(0, 0, 1)
	orderRef := nz(req.Refs["orderId"], "0")
	m, err := a.soap(ctx, env, "GetMerchantOrderDetail", vpos.Fields{
		vpos.F("IsFromExternalNetwork", "true"), vpos.F("BusinessKey", "0"), vpos.F("ResourceId", "0"), vpos.F("ActionId", "0"), vpos.F("LanguageId", "0"),
		vpos.F("CustomerId", c.customerID), vpos.F("MailOrTelephoneOrder", "true"), vpos.F("Amount", "0"), vpos.F("MerchantId", c.merchantID),
		vpos.F("MerchantOrderId", req.OrderID), vpos.F("OrderId", orderRef),
		vpos.F("StartDate", start.Format("2006-01-02T15:04:05")), vpos.F("EndDate", end.Format("2006-01-02T15:04:05")), vpos.F("TransactionType", "0"),
		vpos.F("VPosMessage", vposMessage(c, "GetMerchantOrderDetail", req.OrderID, 0, 0, 0, nzCur(req.Currency))),
	})
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	result := vpos.GetMap(m, "Body", "GetMerchantOrderDetailResponse", "GetMerchantOrderDetailResult")
	oc := firstMap(vpos.GetMap(result, "Value")["OrderContract"])
	if oc == nil {
		sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: vpos.Get(result, "Results", "Result", "ErrorCode"),
			Message: vpos.Get(result, "Results", "Result", "ErrorMessage"), Raw: vpos.Redact(m)}
		if vpos.LooksLikeAuthError(sr.Code, sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	return orderContractResult(oc, m)
}

func nzCur(c vpos.Currency) vpos.Currency {
	if c == "" {
		return vpos.TRY
	}
	return c
}

// firstMap XML'de tekil ya da tekrarlı gelen bir düğümün ilk elemanını verir.
func firstMap(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return t
	case []any:
		if len(t) > 0 {
			if m, ok := t[0].(map[string]any); ok {
				return m
			}
		}
	}
	return nil
}

// orderContractResult BOA sipariş kaydını (OrderContract) sorgu sonucuna çevirir.
// Durum kodları: 1 tamamlandı, 4 iade, 5 kısmi iade, 6 iptal.
func orderContractResult(oc map[string]any, raw map[string]any) *vpos.SearchResult {
	sr := &vpos.SearchResult{Found: true, Code: vpos.Get(oc, "ResponseCode"), Message: nz(vpos.Get(oc, "ResponseExplain"), vpos.Get(oc, "ResponseMessage")),
		AuthCode: vpos.Get(oc, "ProvNumber"), RRN: vpos.Get(oc, "RRN"), Amount: vpos.ParseMinor(vpos.Get(oc, "FirstAmount")), Raw: vpos.Redact(raw)}
	if sr.Code != "" && sr.Code != "00" {
		sr.State = vpos.SearchDeclined
		return sr
	}
	status := nz(vpos.Get(oc, "LastOrderStatus"), vpos.Get(oc, "OrderStatus"))
	switch status {
	case "1":
		sr.State = vpos.SearchApproved
	case "4":
		sr.State = vpos.SearchRefunded
	case "5":
		sr.State = vpos.SearchPartiallyRefunded
	case "6":
		sr.State = vpos.SearchCancelled
	default:
		sr.State = vpos.SearchUnknown
	}
	return sr
}
