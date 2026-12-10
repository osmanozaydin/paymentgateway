// Package tami, Tami (Garanti BBVA) çoklu banka sanal POS bağdaştırıcısıdır.
//
// İstek: JSON gövde "tami:body" talebi olarak HS512 ile imzalanır (JWS), ardından dir + A256GCM ile şifrelenir (JWE);
// API'ye {"signedRequest": "<JWE>"} gönderilir. Başlıklar: PG-Auth-Token = merchant:terminal:base64(SHA256(merchant+terminal+secretKey)),
// PG-Api-Version = v4, correlationId = her istekte benzersiz.
// Yanıt: başarıda {"signedResponse": "<JWS HS512>"} (aud = merchant:terminal); hatada düz {success:false, errorCode, errorMessage}.
// 3D: /payment/auth (callbackUrl ile) → threeDSHtmlContent (base64 HTML) → callback'te hashedData = base64(HMAC-SHA256(hashParams sırasıyla değerler, secretKey))
// doğrulanır → /payment/complete-3ds ile tahsilat tamamlanır.
//
// Kaynak: https://dev.tami.com.tr/en/api-catalog (Request/Response Guide, Sale, 3D Sale, Refund, Reverse, Order Query)
package tami

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"paymentgateway/internal/vpos"
)

type Adapter struct {
	now func() time.Time
}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "tami", Name: "Tami", Group: vpos.GroupPSP, Family: "tami", Description: "Tami (Garanti BBVA) çoklu banka sanal POS",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantNumber", Label: "Üye işyeri no", Required: true, Placeholder: "77006950"},
			{Key: "terminalNumber", Label: "Terminal no", Required: true, Placeholder: "84006953"},
			{Key: "secretKey", Label: "Gizli anahtar (Secret Key)", Secret: true, Required: true, Type: "password",
				Help: "PG-Auth-Token ve 3D dönüş imzası (hashedData) için."},
			{Key: "kid", Label: "JWK kid", Required: true, Help: "Üye işyeri portalı → Üye İşyeri Ayarları → POS Yönetimi."},
			{Key: "k", Label: "JWK k (anahtar)", Secret: true, Required: true, Type: "password", Help: "Base64URL anahtar; istekleri imzalamak ve şifrelemek için."},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"İstekler JWS + JWE ile imzalanıp şifrelenir; kid ve k değerleri Tami üye işyeri portalında bulunur.",
			"3D doğrulamada mdStatus 1 dışındaki (yarı güvenli 2-4 dahil) dönüşler reddedilir.",
			"Puan kullanımı bankaya göre farklı puan türü gerektirdiğinden bu sürümde desteklenmez.",
		},
		DocsURL: "https://dev.tami.com.tr/en/api-catalog", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#00a6a6",
	}
}

func baseURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://sandbox-paymentapi.tami.com.tr/api/v0"
	}
	return "https://paymentapi.tami.com.tr/api/v0"
}

type creds struct{ merchant, terminal, secret, kid, k string }

func credsOf(env *vpos.Env) (creds, error) {
	var c creds
	var err error
	for _, f := range []struct {
		key string
		dst *string
	}{{"merchantNumber", &c.merchant}, {"terminalNumber", &c.terminal}, {"secretKey", &c.secret}, {"kid", &c.kid}, {"k", &c.k}} {
		if *f.dst, err = env.Creds.Req(f.key); err != nil {
			return c, err
		}
	}
	return c, nil
}

func (c creds) iss() string { return c.merchant + ":" + c.terminal }

func b64u(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (a *Adapter) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6], b[8] = (b[6]&0x0f)|0x40, (b[8]&0x3f)|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// SignedRequest gövdeyi HS512 ile imzalar (JWS) ve dir + A256GCM ile şifreler (JWE compact).
func SignedRequest(c creds, body any, now time.Time) (string, error) {
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(c.k, "="))
	if err != nil || len(key) == 0 {
		return "", &vpos.ConfigError{Msg: "Tami JWK k değeri Base64URL olmalı"}
	}
	t := now.Unix()
	claims, _ := json.Marshal(map[string]any{"iss": c.iss(), "aud": "tami", "jti": uuid(), "iat": t, "nbf": t, "exp": t + 600,
		"tami:body": body, "tami:apiVersion": "v4"})
	hdr, _ := json.Marshal(map[string]string{"alg": "HS512", "kid": c.kid, "typ": "JWT"})
	signing := b64u(hdr) + "." + b64u(claims)
	mac := hmac.New(sha512.New, key)
	mac.Write([]byte(signing))
	jws := signing + "." + b64u(mac.Sum(nil))

	encKey := sha256.Sum256(key)
	block, _ := aes.NewCipher(encKey[:])
	gcm, _ := cipher.NewGCM(block)
	iv := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	jweHdr := b64u([]byte(`{"alg":"dir","enc":"A256GCM","cty":"JWT"}`))
	sealed := gcm.Seal(nil, iv, []byte(jws), []byte(jweHdr))
	ct, tag := sealed[:len(sealed)-gcm.Overhead()], sealed[len(sealed)-gcm.Overhead():]
	return jweHdr + ".." + b64u(iv) + "." + b64u(ct) + "." + b64u(tag), nil
}

// DecodeResponse signedResponse JWS'inin imzasını, aud ve süresini doğrular; tami:body'yi döndürür.
func DecodeResponse(c creds, token string, now time.Time) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("Tami yanıtı geçerli bir JWT değil")
	}
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(c.k, "="))
	if err != nil {
		return nil, &vpos.ConfigError{Msg: "Tami JWK k değeri Base64URL olmalı"}
	}
	var hdr struct{ Alg string }
	if hb, err := base64.RawURLEncoding.DecodeString(parts[0]); err != nil || json.Unmarshal(hb, &hdr) != nil || hdr.Alg != "HS512" {
		return nil, fmt.Errorf("Tami yanıt başlığı geçersiz")
	}
	mac := hmac.New(sha512.New, key)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if !vpos.SafeEqual(b64u(mac.Sum(nil)), parts[2]) {
		return nil, fmt.Errorf("Tami yanıt imzası doğrulanamadı")
	}
	pb, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	var claims map[string]any
	if err := json.Unmarshal(pb, &claims); err != nil {
		return nil, err
	}
	if aud, _ := claims["aud"].(string); aud != c.iss() {
		return nil, fmt.Errorf("Tami yanıtı bu terminale ait değil (aud)")
	}
	if exp, ok := claims["exp"].(float64); ok && int64(exp)+60 < now.Unix() {
		return nil, fmt.Errorf("Tami yanıtının süresi dolmuş")
	}
	body, _ := claims["tami:body"].(map[string]any)
	if body == nil {
		return nil, fmt.Errorf("Tami yanıtında tami:body yok")
	}
	return body, nil
}

// HashedData 3D dönüş imzası: hashParams'taki sırayla değerler birleştirilir, HMAC-SHA256(secretKey) → Base64.
func HashedData(cb map[string]string, secret string) string {
	var sb strings.Builder
	for _, p := range strings.Split(cb["hashParams"], "+") {
		sb.WriteString(cb[p])
	}
	return vpos.HMACSHA256B64(secret, sb.String())
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, c creds, path string, body any) (map[string]any, error) {
	tok, err := SignedRequest(c, body, a.clock())
	if err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(map[string]string{"signedRequest": tok})
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: baseURL(env) + path, Body: payload, Headers: map[string]string{
		"Content-Type": "application/json", "Accept": "application/json", "Accept-Language": "tr", "PG-Api-Version": "v4",
		"PG-Auth-Token": c.iss() + ":" + vpos.SHA256B64(c.merchant+c.terminal+c.secret), "correlationId": uuid(),
	}})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("Tami HTTP %d", res.Status)
	}
	m, err := vpos.ParseJSON(res.Body)
	if err != nil {
		return nil, err
	}
	if sr := vpos.JStr(m, "signedResponse"); sr != "" {
		return DecodeResponse(c, sr, a.clock())
	}
	return m, nil
}

// Hata grupları (errorGroup) arasında kart/banka reddi dışında kalanlar yapılandırma ya da istek hatasıdır.
func classify(m map[string]any, r vpos.TxResult) *vpos.TxResult {
	r.Raw = vpos.Redact(m)
	if vpos.JStr(m, "success") == "true" {
		return vpos.Approved(r)
	}
	code, msg, group := vpos.JStr(m, "errorCode"), vpos.JStr(m, "errorMessage"), strings.ToUpper(vpos.JStr(m, "errorGroup"))
	r.Code, r.Message = code, msg
	switch {
	case code == "" && msg == "":
		return vpos.Failure(vpos.ErrTechnical, "Tami'den yanıt alınamadı", "NO_RESULT", r)
	case vpos.LooksLikeAuthError(msg) || strings.Contains(group, "AUTH") || strings.Contains(group, "MERCHANT"):
		return vpos.Failure(vpos.ErrConfig, nzs(msg, "Tami kimlik bilgileri hatalı"), code, r)
	case strings.Contains(group, "VALIDATION") || strings.Contains(group, "REQUEST"):
		return vpos.Failure(vpos.ErrInvalidRequest, nzs(msg, "Tami isteği reddetti"), code, r)
	}
	return vpos.Declined(nzs(msg, "İşlem reddedildi"), nzs(code, "DECLINED"), r)
}

func nzs(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func dec(minor int64) json.Number { return json.Number(vpos.Decimal(minor)) }

func paymentBody(req *vpos.PaymentRequest, callback string) map[string]any {
	name, surname := splitName(nzs(req.Customer.Name, req.Card.Holder))
	y, _ := strconv.Atoi(req.Card.ExpYear)
	if y < 100 {
		y += 2000
	}
	mm, _ := strconv.Atoi(req.Card.ExpMonth)
	buyer := map[string]any{"ipAddress": nzs(req.Customer.IP, "127.0.0.1"), "buyerId": nzs(req.Customer.Email, "guest-"+req.OrderID),
		"name": name, "surName": surname, "emailAddress": nzs(req.Customer.Email, "noreply@paymentgateway.com.tr"), "phoneNumber": nzs(req.Customer.Phone, "05000000000")}
	b := map[string]any{
		"orderId": req.OrderID, "amount": dec(req.Amount), "currency": string(req.Currency), "installmentCount": max(req.Installment, 1),
		"paymentGroup": "PRODUCT", "paymentChannel": "WEB",
		"card":  map[string]any{"holderName": truncate(nzs(req.Card.Holder, "KART SAHIBI"), 30), "number": req.Card.Number, "expireMonth": mm, "expireYear": y, "cvv": req.Card.CVV},
		"buyer": buyer,
	}
	if callback != "" {
		b["callbackUrl"] = callback
	}
	return b
}

func splitName(full string) (string, string) {
	f := strings.Fields(full)
	switch len(f) {
	case 0:
		return "Musteri", "Musteri"
	case 1:
		return truncate(f[0], 30), truncate(f[0], 30)
	}
	return truncate(strings.Join(f[:len(f)-1], " "), 30), truncate(f[len(f)-1], 30)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func txResult(m map[string]any, req *vpos.PaymentRequest) vpos.TxResult {
	return vpos.TxResult{AuthCode: vpos.JStr(m, "bankAuthCode"), RRN: vpos.JStr(m, "bankReferenceNumber"), ProviderTxID: vpos.JStr(m, "correlationId"),
		OrderID: req.OrderID, Installment: req.Installment, Refs: map[string]string{"orderId": req.OrderID, "kind": req.Kind}}
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "Tami bağdaştırıcısı puanla ödemeyi desteklemiyor"}
	case req.Currency != vpos.TRY && req.Currency != vpos.USD && req.Currency != vpos.EUR && req.Currency != vpos.GBP:
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func path(req *vpos.PaymentRequest) string {
	if req.IsPreauth() {
		return "/payment/pre-auth"
	}
	return "/payment/auth"
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, c, path(req), paymentBody(req, ""))
	if err != nil {
		return vpos.FromError(err)
	}
	return classify(m, txResult(m, req))
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	c, err := credsOf(env)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	m, err := a.call(ctx, env, c, path(&req.PaymentRequest), paymentBody(&req.PaymentRequest, req.CallbackURL))
	if err != nil {
		return nil, vpos.FromError(err)
	}
	html64 := vpos.JStr(m, "threeDSHtmlContent")
	if vpos.JStr(m, "success") != "true" || html64 == "" {
		r := classify(m, vpos.TxResult{})
		if r.Approved() {
			r = vpos.Failure(vpos.ErrTechnical, "Tami 3D sayfası alınamadı", "NO_3DS_HTML", *r)
		}
		return nil, r
	}
	html, err := base64.StdEncoding.DecodeString(html64)
	if err != nil {
		return nil, vpos.Failure(vpos.ErrTechnical, "Tami 3D içeriği çözülemedi", "BAD_3DS_HTML", vpos.TxResult{})
	}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: string(html)}, State: map[string]string{}}, nil
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	if cb["hashParams"] == "" || !vpos.SafeEqual(HashedData(cb, c.secret), cb["hashedData"]) {
		return vpos.Failure(vpos.Err3DSFailed, "3D dönüş imzası (hashedData) geçersiz", "HASH_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["orderId"] != req.OrderID {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtı bu ödemeye ait değil", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if amt := cb["txnAmount"]; amt != "" && vpos.ParseMinor(amt) != req.Amount {
		return vpos.Failure(vpos.Err3DSFailed, "3D yanıtındaki tutar ödeme tutarından farklı", "AMOUNT_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if cb["success"] != "true" || cb["mdStatus"] != "1" {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama başarısız (mdStatus="+nzs(cb["mdStatus"], "?")+")", "3D_"+nzs(cb["mdStatus"], "NA"), vpos.TxResult{Raw: raw})
	}
	m, err := a.call(ctx, env, c, "/payment/complete-3ds", map[string]any{"orderId": req.OrderID})
	if err != nil {
		return vpos.FromError(err)
	}
	r := classify(m, txResult(m, &req.PaymentRequest))
	r.Raw = map[string]any{"3d": raw, "complete": r.Raw}
	return r
}

func (a *Adapter) op(ctx context.Context, env *vpos.Env, p string, body map[string]any) *vpos.TxResult {
	c, err := credsOf(env)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, c, p, body)
	if err != nil {
		return vpos.FromError(err)
	}
	r := classify(m, vpos.TxResult{AuthCode: vpos.JStr(m, "bankAuthCode"), RRN: vpos.JStr(m, "bankReferenceNumber"), Refs: map[string]string{}})
	if r.ErrorKind == vpos.ErrInvalidRequest {
		r.Status, r.ErrorKind = vpos.StatusDeclined, vpos.ErrDeclined
	}
	return r
}

func orderOf(f vpos.FollowUp) string { return nzs(f.Refs["orderId"], f.OrderID) }

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	return a.op(ctx, env, "/payment/post-auth", map[string]any{"orderId": orderOf(req.FollowUp), "amount": dec(req.Amount)})
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.op(ctx, env, "/payment/void", map[string]any{"orderId": orderOf(req.FollowUp)})
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	return a.op(ctx, env, "/payment/refund", map[string]any{"orderId": orderOf(req.FollowUp), "amount": dec(req.Amount)})
}

// Search orderQuery: orderStatus (AUTH, REVERSE, REFUND, PARTIAL_REFUND, PRE_AUTH, POST_AUTH) ve paymentStatus (SUCCESS, FAIL, NOT_COMPLETED, TIME_OUT).
func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	c, err := credsOf(env)
	if err != nil {
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: vpos.ErrConfig, Message: err.Error()}
	}
	m, err := a.call(ctx, env, c, "/payment/orderQuery", map[string]any{"orderId": orderOf(req.FollowUp)})
	if err != nil {
		r := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
	}
	if vpos.JStr(m, "success") != "true" {
		sr := &vpos.SearchResult{State: vpos.SearchUnknown, Code: vpos.JStr(m, "errorCode"), Message: vpos.JStr(m, "errorMessage"), Raw: vpos.Redact(m)}
		if vpos.LooksLikeAuthError(sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	list := vpos.JList(m, "content")
	if len(list) == 0 {
		return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Raw: vpos.Redact(m)}
	}
	o := list[0]
	sr := &vpos.SearchResult{Found: true, State: vpos.SearchUnknown, Amount: vpos.ParseMinor(vpos.JStr(o, "amount")), Raw: vpos.Redact(m)}
	switch strings.ToUpper(vpos.JStr(o, "paymentStatus")) {
	case "FAIL":
		sr.State = vpos.SearchDeclined
		return sr
	case "SUCCESS":
	default:
		return sr // NOT_COMPLETED / TIME_OUT: belirsiz
	}
	switch strings.ToUpper(vpos.JStr(o, "orderStatus")) {
	case "AUTH", "POST_AUTH":
		sr.State = vpos.SearchApproved
	case "PRE_AUTH":
		sr.State = vpos.SearchPreauth
	case "REVERSE":
		sr.State = vpos.SearchCancelled
	case "REFUND":
		sr.State = vpos.SearchRefunded
	case "PARTIAL_REFUND":
		sr.State = vpos.SearchPartiallyRefunded
	}
	return sr
}
