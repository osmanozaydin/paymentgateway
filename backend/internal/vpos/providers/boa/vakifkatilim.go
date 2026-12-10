package boa

import (
	"context"
	"fmt"
	"strings"

	"paymentgateway/internal/vpos"
)

// VakifKatilim Vakıf Katılım sanal POS (BOA VirtualPOS.Gateway, XML kök: VPosMessageContract).
//
// 3D akışı: ThreeDModelPayGate ACS formunu (HTML) döndürür → banka OkUrl/FailUrl'e form alanlarıyla (ResponseCode, MD,
// MerchantOrderId ...) döner → ThreeDModelProvisionGate ile MD kullanılarak provizyon alınır.
type VakifKatilim struct{}

func init() { vpos.Register(&VakifKatilim{}) }

func (a *VakifKatilim) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "vakifkatilim", Name: "Vakıf Katılım", Group: vpos.GroupParticipation, Family: "boa-vakifkatilim", IssuerKey: "vakifkatilim",
		Description: "Vakıf Katılım Bankası sanal POS",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantId", Label: "Mağaza No (MerchantId)", Required: true},
			{Key: "customerId", Label: "Müşteri No (CustomerId)", Required: true},
			{Key: "userName", Label: "API Kullanıcı Adı", Required: true},
			{Key: "password", Label: "API Kullanıcı Şifresi", Secret: true, Required: true, Type: "password"},
			{Key: "subMerchantId", Label: "Alt Üye İşyeri No", Help: "Yoksa boş bırakın (0 gönderilir)"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Ön provizyon yalnızca 3D'siz yapılabilir; kapama tam tutar üzerinden yapılır.",
			"Test ve canlı ortam aynı adresi kullanır; hangi ortamda çalışılacağını banka tarafından verilen üye işyeri bilgileri belirler.",
			"Puan işlemleri desteklenmez.",
		},
		DocsURL: "https://www.vakifkatilim.com.tr", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#c8a45a",
	}
}

const vkBase = "https://boa.vakifkatilim.com.tr/VirtualPOS.Gateway/Home/"

type vkCreds struct {
	kCreds
	sub string
}

func vkCredsOf(env *vpos.Env) (vkCreds, error) {
	c, err := kuveytCreds(env)
	return vkCreds{kCreds: c, sub: env.Creds.Opt("subMerchantId", "0")}, err
}

func (c vkCreds) account() vpos.Fields {
	return vpos.Fields{vpos.F("MerchantId", c.merchantID), vpos.F("CustomerId", c.customerID), vpos.F("UserName", c.userName), vpos.F("SubMerchantId", c.sub)}
}

func (c vkCreds) hash(orderID, amount, okURL, failURL string) string {
	return HashData(c.merchantID, orderID, amount, okURL, failURL, c.userName, c.password)
}

func (a *VakifKatilim) validate(req *vpos.PaymentRequest, secure bool) error {
	switch {
	case secure && req.IsPreauth():
		return &vpos.ConfigError{Msg: "Vakıf Katılım 3D ön provizyonu desteklemiyor"}
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Vakıf Katılım puanla ödemeyi desteklemiyor"}
	case currencyCodes[req.Currency] == "":
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func (a *VakifKatilim) call(ctx context.Context, env *vpos.Env, action string, f vpos.Fields) (map[string]any, string, error) {
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: vkBase + action, Body: []byte(vpos.XML("VPosMessageContract", f, xmlDecl)),
		Headers: map[string]string{"Content-Type": "text/xml; charset=UTF-8"}})
	if err != nil {
		return nil, "", err
	}
	if res.Status >= 500 {
		return nil, "", fmt.Errorf("Vakıf Katılım HTTP %d", res.Status)
	}
	// Bankanın belgelediği sorunlar: yanıt UTF-8 olduğu halde "utf-16" bildirimi taşır (bu yüzden bildirimdeki
	// karakter kümesine göre çözülmüş gövde değil ham baytlar kullanılır) ve NUL karakter referansı içerebilir.
	raw := string(res.RawBody)
	if looksLikeHTML(raw) {
		return nil, raw, nil
	}
	body := strings.ReplaceAll(raw, "&#x0;", "")
	body = strings.Replace(body, ` encoding="utf-16"`, "", 1)
	m, _, perr := vpos.ParseXML(body)
	return m, "", perr
}

func vkPaymentResult(m map[string]any, installment int, kind string) *vpos.TxResult {
	r := paymentResult(m, installment)
	r.Refs["kind"] = kind
	return r
}

func (a *VakifKatilim) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := a.validate(req, false); err != nil {
		return vpos.FromError(err)
	}
	c, err := vkCredsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	amt := vpos.MinorStr(req.Amount)
	f := append(c.account(),
		vpos.F("APIVersion", apiVersion), vpos.F("HashPassword", HashedPassword(c.password)), vpos.F("MerchantOrderId", req.OrderID),
		vpos.F("InstallmentCount", installment(req.Installment)), vpos.F("Amount", amt), vpos.F("FECCurrencyCode", currencyCodes[req.Currency]),
		vpos.F("CurrencyCode", currencyCodes[req.Currency]), vpos.F("TransactionSecurity", "5"),
		vpos.F("CardNumber", req.Card.Number), vpos.F("CardExpireDateYear", req.Card.YY()), vpos.F("CardExpireDateMonth", req.Card.MM()),
		vpos.F("CardCVV2", req.Card.CVV), vpos.F("CardHolderName", holder(req.Card)),
		vpos.F("HashData", c.hash(req.OrderID, amt, "", "")),
	)
	action, kind := "Non3DPayGate", "sale"
	if req.IsPreauth() {
		action, kind = "PreAuthorizaten", "preauth"
	}
	m, _, err := a.call(ctx, env, action, f)
	if err != nil {
		return vpos.FromError(err)
	}
	if m == nil {
		return vpos.FromError(fmt.Errorf("Vakıf Katılım beklenmeyen HTML yanıt"))
	}
	return vkPaymentResult(m, req.Installment, kind)
}

func (a *VakifKatilim) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := a.validate(&req.PaymentRequest, true); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := vkCredsOf(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	amt := vpos.MinorStr(req.Amount)
	f := append(c.account(),
		vpos.F("APIVersion", apiVersion), vpos.F("HashPassword", HashedPassword(c.password)), vpos.F("TransactionSecurity", "3"),
		vpos.F("InstallmentCount", installment(req.Installment)), vpos.F("Amount", amt), vpos.F("DisplayAmount", amt),
		vpos.F("FECCurrencyCode", currencyCodes[req.Currency]), vpos.F("MerchantOrderId", req.OrderID),
		vpos.F("OkUrl", req.CallbackURL), vpos.F("FailUrl", req.CallbackURL),
		vpos.F("CardHolderName", holder(req.Card)), vpos.F("CardNumber", req.Card.Number), vpos.F("CardExpireDateYear", req.Card.YY()),
		vpos.F("CardExpireDateMonth", req.Card.MM()), vpos.F("CardCVV2", req.Card.CVV),
		vpos.F("HashData", c.hash(req.OrderID, amt, req.CallbackURL, req.CallbackURL)),
	)
	m, html, err := a.call(ctx, env, "ThreeDModelPayGate", f)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if html != "" {
		// Provizyon adımında aynı OkUrl/FailUrl imzaya girer: dönüş adresi durumda saklanır.
		return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: html}, State: map[string]string{"cb": req.CallbackURL}}, nil
	}
	r := vkPaymentResult(m, req.Installment, "sale")
	if r.Approved() {
		return nil, vpos.Failure(vpos.ErrTechnical, "3D formu alınamadı", "NO_3DS_FORM", vpos.TxResult{Raw: r.Raw})
	}
	return nil, r
}

func (a *VakifKatilim) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	c, err := vkCredsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if cb["ResponseCode"] != "00" {
		return vpos.Failure(vpos.Err3DSFailed, nz(cb["ResponseMessage"], "3D doğrulama başarısız"), "MD_"+nz(cb["ResponseCode"], "NA"), vpos.TxResult{Raw: raw})
	}
	if cb["MerchantOrderId"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["MD"] == "" {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtında MD yok", "NO_MD", vpos.TxResult{Raw: raw})
	}
	cbURL := state["cb"]
	amt := vpos.MinorStr(req.Amount)
	f := append(c.account(),
		vpos.F("OkUrl", cbURL), vpos.F("FailUrl", cbURL), vpos.F("HashData", c.hash(req.OrderID, amt, cbURL, cbURL)), vpos.F("APIVersion", apiVersion),
		vpos.F("AdditionalData", vpos.Fields{vpos.F("AdditionalDataList", vpos.Fields{vpos.F("VPosAdditionalData", vpos.Fields{vpos.F("Key", "MD"), vpos.F("Data", cb["MD"])})})}),
		vpos.F("InstallmentCount", installment(req.Installment)), vpos.F("Amount", amt), vpos.F("MerchantOrderId", req.OrderID), vpos.F("TransactionSecurity", "3"),
	)
	m, _, err := a.call(ctx, env, "ThreeDModelProvisionGate", f)
	if err != nil {
		return vpos.FromError(err)
	}
	if m == nil {
		return vpos.FromError(fmt.Errorf("Vakıf Katılım beklenmeyen HTML yanıt"))
	}
	return vkPaymentResult(m, req.Installment, "sale")
}

// followUp iptal / iade / kapama istekleri.
func (a *VakifKatilim) followUp(ctx context.Context, env *vpos.Env, action string, fu vpos.FollowUp, amount int64, withAmount bool) *vpos.TxResult {
	c, err := vkCredsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	if fu.Refs["orderId"] == "" {
		return vpos.FromError(&vpos.ConfigError{Msg: "Bankanın sipariş numarası (OrderId) bulunamadı"})
	}
	f := append(c.account(), vpos.F("HashPassword", HashedPassword(c.password)), vpos.F("MerchantOrderId", fu.OrderID), vpos.F("OrderId", fu.Refs["orderId"]))
	amt := ""
	switch action {
	case "PreAuthorizatenClose":
		f = append(f, vpos.F("CustomerIPAddress", nz(fu.CustomerIP, "127.0.0.1")))
	case "SaleReversal", "PreAuthorizationReversal":
		f = append(f, vpos.F("PaymentType", "1"))
	}
	if withAmount {
		amt = vpos.MinorStr(amount)
		f = append(f, vpos.F("Amount", amt))
	}
	f = append(f, vpos.F("HashData", c.hash(fu.OrderID, amt, "", "")))
	m, _, err := a.call(ctx, env, action, f)
	if err != nil {
		return vpos.FromError(err)
	}
	if m == nil {
		return vpos.FromError(fmt.Errorf("Vakıf Katılım beklenmeyen HTML yanıt"))
	}
	r := vpos.TxResult{Code: vpos.Get(m, "ResponseCode"), Message: vpos.Get(m, "ResponseMessage"), RRN: vpos.Get(m, "RRN"), ProviderTxID: vpos.Get(m, "Stan"),
		AuthCode: vpos.Get(m, "ProvisionNumber"), Raw: vpos.Redact(m)}
	return mapCode(r.Code, r.Message, r)
}

func (a *VakifKatilim) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	if req.Amount != req.OriginalAmount {
		return vpos.Failure(vpos.ErrUnsupported, "Vakıf Katılım kısmi ön provizyon kapamayı desteklemiyor; tam tutar kapatılabilir", "UNSUPPORTED", vpos.TxResult{})
	}
	return a.followUp(ctx, env, "PreAuthorizatenClose", req.FollowUp, 0, false)
}

func (a *VakifKatilim) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	if req.Refs["kind"] == "preauth" {
		return a.followUp(ctx, env, "PreAuthorizationReversal", req.FollowUp, 0, false)
	}
	return a.followUp(ctx, env, "SaleReversal", req.FollowUp, req.OriginalAmount, true)
}

func (a *VakifKatilim) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	partial := req.Amount < req.OriginalAmount
	if req.Refs["kind"] == "preauth" {
		if partial {
			return vpos.Failure(vpos.ErrUnsupported, "Ön provizyon işlemlerinde kısmi iade desteklenmiyor", "UNSUPPORTED", vpos.TxResult{})
		}
		return a.followUp(ctx, env, "PreAuthorizationDrawBack", req.FollowUp, 0, false)
	}
	if partial {
		return a.followUp(ctx, env, "PartialDrawBack", req.FollowUp, req.Amount, true)
	}
	return a.followUp(ctx, env, "DrawBack", req.FollowUp, 0, false)
}

func (a *VakifKatilim) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	c, err := vkCredsOf(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	f := append(c.account(), vpos.F("MerchantOrderId", req.OrderID), vpos.F("HashData", c.hash(req.OrderID, "", "", "")))
	m, _, err := a.call(ctx, env, "SelectOrderByMerchantOrderId", f)
	if err != nil || m == nil {
		if err == nil {
			err = fmt.Errorf("Vakıf Katılım beklenmeyen HTML yanıt")
		}
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	oc := firstMap(vpos.GetMap(m, "VPosOrderData")["OrderContract"])
	if vpos.Get(m, "ResponseCode") != "00" || oc == nil {
		sr := &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: vpos.Get(m, "ResponseCode"), Message: vpos.Get(m, "ResponseMessage"), Raw: vpos.Redact(m)}
		if vpos.LooksLikeAuthError(sr.Code, sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	sr := orderContractResult(oc, m)
	if sr.State == vpos.SearchApproved && req.Refs["kind"] == "preauth" {
		sr.State = vpos.SearchPreauth
	}
	return sr
}
