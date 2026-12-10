// Package iyzico, iyzico ödeme kuruluşu bağdaştırıcısıdır (REST/JSON, IYZWSv2 imzalı).
//
// Auth: "IYZWSv2 " + base64("apiKey:<key>&randomKey:<rnd>&signature:<hex HMAC-SHA256(secretKey, rnd + uriPath + body)>").
// 3D: /payment/3dsecure/initialize → base64 HTML (threeDSHtmlContent); dönüşte imzalı callback (conversationData:conversationId:mdStatus:paymentId:status),
// ardından /payment/v2/3dsecure/auth ile tamamlanır.
package iyzico

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "iyzico", Name: "iyzico", Group: vpos.GroupPSP, Family: "iyzico", Description: "iyzico ödeme kuruluşu (REST API)",
		CredentialFields: []vpos.CredentialField{
			{Key: "apiKey", Label: "API Key", Required: true, Help: "iyzico panel → Ayarlar → API anahtarları"},
			{Key: "secretKey", Label: "Secret Key", Secret: true, Required: true, Type: "password"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Puanla ödeme ve puan sorgulama iyzico API'sinde bulunmaz.",
			"iyzico alıcı/adres/sepet bilgisini zorunlu tutar; eksik bilgiler için genel varsayılanlar gönderilir.",
			"Taksit: iyzico 1, 2, 3, 6, 9 ve 12 taksiti destekler.",
		},
		DocsURL: "https://docs.iyzico.com", ThreeDModels: []string{"3dsecure"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#1e64ff",
	}
}

func baseURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://sandbox-api.iyzipay.com"
	}
	return "https://api.iyzipay.com"
}

// AuthHeader IYZWSv2 Authorization başlığını üretir (test edilebilirlik için dışa açık).
func AuthHeader(apiKey, secret, rnd, uriPath, body string) string {
	sig := vpos.HMACSHA256Hex(secret, rnd+uriPath+body)
	return "IYZWSv2 " + base64.StdEncoding.EncodeToString([]byte("apiKey:"+apiKey+"&randomKey:"+rnd+"&signature:"+sig))
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, path string, body map[string]any) (map[string]any, error) {
	key, err := env.Creds.Req("apiKey")
	if err != nil {
		return nil, err
	}
	secret, err := env.Creds.Req("secretKey")
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(body)
	rnd := vpos.RandomAlnum(8) + fmt.Sprint(env.NowUnixNano())
	res, err := env.Do(ctx, vpos.HTTPRequest{
		URL: baseURL(env) + path, Body: raw,
		Headers: map[string]string{"Content-Type": "application/json", "Accept": "application/json", "Authorization": AuthHeader(key, secret, rnd, path, string(raw)), "x-iyzi-rnd": rnd},
	})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("iyzico HTTP %d", res.Status)
	}
	return vpos.ParseJSON(res.Body)
}

var configCodes = map[string]bool{"1000": true, "1001": true, "1002": true, "1003": true, "1004": true, "1005": true, "1006": true, "1007": true, "1008": true}

func mapResult(m map[string]any, installment int) *vpos.TxResult {
	res := vpos.TxResult{
		Code: vpos.JStr(m, "errorCode"), Message: vpos.JStr(m, "errorMessage"), AuthCode: vpos.JStr(m, "authCode"), RRN: vpos.JStr(m, "hostReference"),
		ProviderTxID: vpos.JStr(m, "paymentId"), OrderID: vpos.JStr(m, "conversationId"), Installment: installment,
		Refs: map[string]string{"paymentId": vpos.JStr(m, "paymentId"), "conversationId": vpos.JStr(m, "conversationId")},
		Raw:  vpos.Redact(m),
	}
	if txs := vpos.JList(m, "itemTransactions"); len(txs) > 0 {
		var ids []string
		for _, t := range txs {
			ids = append(ids, vpos.JStr(t, "paymentTransactionId"))
		}
		res.Refs["paymentTransactionIds"] = strings.Join(ids, ",")
	}
	if vpos.JStr(m, "status") == "success" {
		return vpos.Approved(res)
	}
	if configCodes[res.Code] {
		return vpos.Failure(vpos.ErrConfig, res.Message, res.Code, res)
	}
	if res.Message == "" {
		res.Message = "İşlem reddedildi"
	}
	return vpos.Declined(res.Message, res.Code, res)
}

// ---- İstek gövdesi ----

func splitName(full, fallback string) (string, string) {
	full = strings.TrimSpace(full)
	if full == "" {
		full = fallback
	}
	parts := strings.Fields(full)
	switch len(parts) {
	case 0:
		return "Musteri", "Musteri"
	case 1:
		return parts[0], parts[0]
	}
	return strings.Join(parts[:len(parts)-1], " "), parts[len(parts)-1]
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func paymentBody(req *vpos.PaymentRequest, callback string) map[string]any {
	name, surname := splitName(req.Customer.Name, req.Card.Holder)
	price := vpos.Decimal(req.Amount)
	addr := map[string]any{"contactName": name + " " + surname, "city": "Istanbul", "country": "Turkey", "address": "Adres bilgisi belirtilmedi", "zipCode": "34000"}
	item := map[string]any{"id": "B1", "name": nz(req.Description, "Odeme"), "category1": "Genel", "itemType": "VIRTUAL", "price": price}
	b := map[string]any{
		"locale": "tr", "conversationId": req.OrderID, "basketId": req.OrderID, "price": price, "paidPrice": price, "currency": string(req.Currency),
		"installment": req.Installment, "paymentChannel": "WEB", "paymentGroup": "PRODUCT",
		"paymentCard": map[string]any{
			"cardHolderName": nz(req.Card.Holder, name+" "+surname), "cardNumber": req.Card.Number, "expireMonth": req.Card.MM(), "expireYear": req.Card.ExpYear,
			"cvc": req.Card.CVV, "registerCard": 0,
		},
		"buyer": map[string]any{
			"id": "B" + req.OrderID, "name": name, "surname": surname, "identityNumber": "11111111111", "email": nz(req.Customer.Email, "musteri@example.com"),
			"gsmNumber": nz(req.Customer.Phone, "+905000000000"), "registrationAddress": "Adres bilgisi belirtilmedi", "ip": nz(req.Customer.IP, "127.0.0.1"),
			"city": "Istanbul", "country": "Turkey", "zipCode": "34000",
		},
		"shippingAddress": addr, "billingAddress": addr, "basketItems": []any{item},
	}
	if callback != "" {
		b["callbackUrl"] = callback
	}
	return b
}

func validate(def vpos.Definition, req *vpos.PaymentRequest) error {
	if req.Amount <= 0 {
		return &vpos.ConfigError{Msg: "Geçersiz tutar"}
	}
	if req.Installment < 1 || req.Installment > 12 {
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	if req.Points != nil {
		return &vpos.ConfigError{Msg: "iyzico puanla ödemeyi desteklemiyor"}
	}
	return nil
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(a.Definition(), req); err != nil {
		return vpos.FromError(err)
	}
	path := "/payment/auth"
	if req.IsPreauth() {
		path = "/payment/preauth"
	}
	m, err := a.call(ctx, env, path, paymentBody(req, ""))
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResult(m, req.Installment)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(a.Definition(), &req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	path := "/payment/3dsecure/initialize"
	if req.IsPreauth() {
		path = "/payment/3dsecure/initialize/preauth"
	}
	m, err := a.call(ctx, env, path, paymentBody(&req.PaymentRequest, req.CallbackURL))
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if vpos.JStr(m, "status") != "success" {
		return nil, mapResult(m, req.Installment)
	}
	htmlRaw, derr := base64.StdEncoding.DecodeString(vpos.JStr(m, "threeDSHtmlContent"))
	if derr != nil || len(htmlRaw) == 0 {
		return nil, vpos.Failure(vpos.ErrTechnical, "3D sayfası alınamadı", "NO_3DS_HTML", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: string(htmlRaw)}, State: map[string]string{}}, nil
}

// SignedFields callback imza metni: conversationData:conversationId:mdStatus:paymentId:status
func signaturePayload(cb map[string]string) string {
	return strings.Join([]string{cb["conversationData"], cb["conversationId"], cb["mdStatus"], cb["paymentId"], cb["status"]}, ":")
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, _ map[string]string) *vpos.TxResult {
	secret, err := env.Creds.Req("secretKey")
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if sig := cb["signature"]; sig != "" {
		if !vpos.SafeEqualFold(vpos.HMACSHA256Hex(secret, signaturePayload(cb)), sig) {
			return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama imzası geçersiz", "SIGNATURE_MISMATCH", vpos.TxResult{Raw: raw})
		}
	}
	if cid := cb["conversationId"]; cid != "" && cid != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "Sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["status"] != "success" || cb["mdStatus"] != "1" {
		msg := "3D doğrulama başarısız"
		if cb["mdStatus"] != "" && cb["mdStatus"] != "1" {
			msg += " (mdStatus=" + cb["mdStatus"] + ")"
		}
		return vpos.Failure(vpos.Err3DSFailed, msg, "MD_"+nz(cb["mdStatus"], "NA"), vpos.TxResult{Raw: raw})
	}
	m, err := a.call(ctx, env, "/payment/v2/3dsecure/auth", map[string]any{
		"locale": "tr", "conversationId": req.OrderID, "paymentId": cb["paymentId"], "paidPrice": vpos.Decimal(req.Amount), "basketId": req.OrderID, "currency": string(req.Currency),
	})
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResult(m, req.Installment)
}

func followBody(f vpos.FollowUp, extra map[string]any) map[string]any {
	b := map[string]any{"locale": "tr", "conversationId": f.OrderID, "paymentId": f.Refs["paymentId"], "ip": nz(f.CustomerIP, "127.0.0.1")}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	m, err := a.call(ctx, env, "/payment/postauth", followBody(req.FollowUp, map[string]any{"paidPrice": vpos.Decimal(req.Amount), "currency": string(req.Currency)}))
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResult(m, 0)
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	m, err := a.call(ctx, env, "/payment/cancel", followBody(req.FollowUp, nil))
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResult(m, 0)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	m, err := a.call(ctx, env, "/v2/payment/refund", followBody(req.FollowUp, map[string]any{"price": vpos.Decimal(req.Amount), "currency": string(req.Currency)}))
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResult(m, 0)
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	body := map[string]any{"locale": "tr", "conversationId": req.OrderID, "paymentConversationId": req.OrderID}
	if id := req.Refs["paymentId"]; id != "" {
		body["paymentId"] = id
	}
	m, err := a.call(ctx, env, "/payment/detail", body)
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	if vpos.JStr(m, "status") != "success" {
		code := vpos.JStr(m, "errorCode")
		if configCodes[code] {
			return &vpos.SearchResult{State: vpos.SearchUnknown, Code: code, Message: vpos.JStr(m, "errorMessage"), ErrorKind: vpos.ErrConfig, Raw: vpos.Redact(m)}
		}
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: vpos.JStr(m, "errorMessage"), Raw: vpos.Redact(m)}
	}
	payments := vpos.JList(m, "payments")
	if len(payments) == 0 {
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Raw: vpos.Redact(m)}
	}
	p := payments[0]
	state := vpos.SearchUnknown
	refund := strings.ToUpper(vpos.JStr(p, "paymentRefundStatus"))
	switch {
	case len(vpos.JList(p, "cancels")) > 0:
		state = vpos.SearchCancelled
	case strings.Contains(refund, "PARTIAL"):
		state = vpos.SearchPartiallyRefunded
	case refund != "" && refund != "NOT_REFUNDED" && strings.Contains(refund, "REFUND"):
		state = vpos.SearchRefunded
	case strings.EqualFold(vpos.JStr(p, "paymentStatus"), "SUCCESS") && strings.EqualFold(vpos.JStr(p, "phase"), "PREAUTH"):
		state = vpos.SearchPreauth
	case strings.EqualFold(vpos.JStr(p, "paymentStatus"), "SUCCESS"):
		state = vpos.SearchApproved
	case strings.EqualFold(vpos.JStr(p, "paymentStatus"), "FAILURE"):
		state = vpos.SearchDeclined
	}
	return &vpos.SearchResult{
		Found: true, State: state, Amount: vpos.ParseMinor(vpos.JStr(p, "paidPrice")), AuthCode: vpos.JStr(p, "authCode"), RRN: vpos.JStr(p, "hostReference"), Raw: vpos.Redact(m),
	}
}
