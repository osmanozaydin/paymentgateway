// Package halkode, HalkÖde (Halkbank) Sanal POS bağdaştırıcısıdır (RoofVPos API).
//
// Her istekte başlıklar: x_client_token, x_nonce (UUID), x_timestamp (UTC yyyyMMddHHmmss) ve
// x_signature = Base64(SHA256( Base64(SHA256(clientToken)) + secretKey + nonce + timestamp + gövde )).
// Yanıtlar da aynı formülle (ham yanıt gövdesiyle) imzalanır; imza varsa doğrulanır, uyuşmazsa yanıt işlenmez.
// Tutarlar kuruş (×100), para birimi ISO sayısal, son kullanma YYMM.
// Ödeme: /api/Payment/Sale|PreSale (3D'siz), /api/ThreeD/Sale|PreSale (requestType 3DS-MODEL → base64 htmlContent),
// doğrulama sonrası /api/ThreeD/Complete3DSPayment ile provizyon alınır. Diğer: /api/Payment/PostSale|Void|Refund, /api/Check/ByOrderId.
//
// Kaynak: https://docs-vpos.halkode.com.tr/
package halkode

import (
	"context"
	"crypto/rand"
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
		Code: "halkode", Name: "HalkÖde", Group: vpos.GroupPSP, Family: "roofvpos",
		Description: "HalkÖde (Halkbank) sanal POS",
		CredentialFields: []vpos.CredentialField{
			{Key: "clientToken", Label: "API Client Token", Required: true},
			{Key: "secretKey", Label: "API Secret Key", Secret: true, Required: true, Type: "password"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"Client Token ve Secret Key, HalkÖde tarafından e-posta ile iletilir; test ve canlı bilgiler farklıdır.",
			"3D'siz (Non-3DS) işlem için terminalinizde bu yetkinin açık olması gerekir.",
			"3D doğrulamada yalnızca tam doğrulanmış (txnStatus=Y) işlemlerde provizyon alınır; yarı güvenli işlemler reddedilir.",
		},
		DocsURL: "https://docs-vpos.halkode.com.tr/", ThreeDModels: []string{"3d"}, MaxInstallment: 12,
		Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#005a9c",
	}
}

func baseURL(env *vpos.Env) string {
	if env.Environment == vpos.EnvTest {
		return "https://vpospayment-preprod.halkode.com.tr"
	}
	return "https://halkode-vpospayment.halkbank.com.tr"
}

func (a *Adapter) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// Signature HalkÖde imzası: Base64(SHA256(Base64(SHA256(token)) + secret + nonce + timestamp + body)).
func Signature(token, secret, nonce, ts, body string) string {
	return vpos.SHA256B64(vpos.SHA256B64(token) + secret + nonce + ts + body)
}

func uuid() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6], b[8] = (b[6]&0x0f)|0x40, (b[8]&0x3f)|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, path string, body any) (map[string]any, error) {
	token, err := env.Creds.Req("clientToken")
	if err != nil {
		return nil, err
	}
	secret, err := env.Creds.Req("secretKey")
	if err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(body)
	nonce, ts := uuid(), a.clock().UTC().Format("20060102150405")
	res, err := env.Do(ctx, vpos.HTTPRequest{URL: baseURL(env) + path, Body: payload, Headers: map[string]string{
		"Content-Type": "application/json", "Accept": "application/json", "x_client_token": token, "x_nonce": nonce, "x_timestamp": ts,
		"x_signature": Signature(token, secret, nonce, ts, string(payload)),
	}})
	if err != nil {
		return nil, err
	}
	if res.Status == 401 || res.Status == 403 {
		return nil, &vpos.ConfigError{Msg: "HalkÖde kimlik bilgileri (Client Token / Secret Key) hatalı"}
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("HalkÖde HTTP %d", res.Status)
	}
	if sig := res.Header.Get("x_signature"); sig != "" {
		raw := string(res.RawBody)
		if raw == "" {
			raw = res.Body
		}
		if !vpos.SafeEqual(Signature(token, secret, res.Header.Get("x_nonce"), res.Header.Get("x_timestamp"), raw), sig) {
			return nil, fmt.Errorf("HalkÖde yanıt imzası doğrulanamadı")
		}
	}
	return vpos.ParseJSON(res.Body)
}

func r(m map[string]any, k string) string { return vpos.JStr(m, "result", k) }

func nzs(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// approved: state=1, VPOS sonuç kodu boş ve banka kodu 00.
func approved(m map[string]any) bool {
	return vpos.JStr(m, "state") == "1" && r(m, "resultCode") == "" && r(m, "procReturnCode") == "00"
}

func errMsg(m map[string]any) string {
	return nzs(r(m, "resultMessage"), nzs(vpos.JStr(m, "message"), nzs(vpos.JStr(m, "error"), vpos.JStr(m, "title"))))
}

func classify(m map[string]any, tr vpos.TxResult) *vpos.TxResult {
	tr.Raw = vpos.Redact(m)
	tr.AuthCode, tr.RRN = r(m, "authCode"), r(m, "rrn")
	if approved(m) {
		return vpos.Approved(tr)
	}
	rc, prc, msg := r(m, "resultCode"), r(m, "procReturnCode"), strings.TrimSpace(errMsg(m))
	tr.Code, tr.Message = nzs(rc, nzs(prc, "DECLINED")), msg
	switch {
	case vpos.JStr(m, "state") == "" && msg == "":
		return vpos.Failure(vpos.ErrTechnical, "HalkÖde'den yanıt alınamadı", "NO_RESULT", tr)
	case strings.HasPrefix(rc, "VS"):
		res := vpos.Failure(vpos.ErrTechnical, nzs(msg, "HalkÖde sistem hatası"), rc, tr)
		res.Ambiguous = true
		return res
	case rc == "VB02" || rc == "VB03" || rc == "VB08" || rc == "VB29" || rc == "VB19" || vpos.LooksLikeAuthError(msg):
		return vpos.Failure(vpos.ErrConfig, nzs(msg, "HalkÖde terminal yetkisi yok"), tr.Code, tr)
	case rc == "VB06" || rc == "VB07" || rc == "VB11" || rc == "VB12" || rc == "VB30" || rc == "VB33" || rc == "VB34":
		return vpos.Failure(vpos.ErrInvalidRequest, msg, rc, tr)
	case rc == "VB04" || rc == "VB05" || rc == "VB01":
		return vpos.Failure(vpos.Err3DSFailed, nzs(msg, "3D doğrulama başarısız"), rc, tr)
	}
	return vpos.Declined(nzs(msg, "İşlem reddedildi"), tr.Code, tr)
}

func validate(req *vpos.PaymentRequest) error {
	switch {
	case req.Points != nil:
		return &vpos.ConfigError{Msg: "HalkÖde bağdaştırıcısı puanla ödemeyi henüz desteklemiyor"}
	case vpos.ISONum(req.Currency) == "":
		return &vpos.ConfigError{Msg: "Desteklenmeyen para birimi: " + string(req.Currency)}
	case req.Installment < 1 || req.Installment > 12:
		return &vpos.ConfigError{Msg: "Geçersiz taksit sayısı"}
	}
	return nil
}

func payBody(req *vpos.PaymentRequest) map[string]any {
	yy := req.Card.ExpYear
	if len(yy) == 4 {
		yy = yy[2:]
	}
	mm := req.Card.ExpMonth
	if len(mm) == 1 {
		mm = "0" + mm
	}
	exp, _ := strconv.Atoi(yy + mm)
	cur, _ := strconv.Atoi(vpos.ISONum(req.Currency))
	b := map[string]any{"orderId": req.OrderID, "cardNo": req.Card.Number, "expiry": exp, "cvv2": req.Card.CVV, "amount": req.Amount,
		"currency": cur, "installmentCount": max(req.Installment, 1), "lang": "TR"}
	if req.Customer.IP != "" {
		b["cardHolderIp"] = req.Customer.IP
	}
	return b
}

func refs(m map[string]any, req *vpos.PaymentRequest) map[string]string {
	return map[string]string{"processId": r(m, "processId"), "orderId": req.OrderID, "kind": req.Kind}
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if err := validate(req); err != nil {
		return vpos.FromError(err)
	}
	path := "/api/Payment/Sale"
	if req.IsPreauth() {
		path = "/api/Payment/PreSale"
	}
	m, err := a.call(ctx, env, path, payBody(req))
	if err != nil {
		return vpos.FromError(err)
	}
	return classify(m, vpos.TxResult{ProviderTxID: r(m, "processId"), OrderID: req.OrderID, Installment: req.Installment, Refs: refs(m, req)})
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if err := validate(&req.PaymentRequest); err != nil {
		return nil, vpos.FromError(err)
	}
	b := payBody(&req.PaymentRequest)
	b["requestType"], b["returnUrl"] = "3DS-MODEL", req.CallbackURL
	if n := vpos.ASCIIFold(req.Card.Holder); n != "" {
		b["cardholderName"] = n
	}
	if req.Customer.Email != "" {
		b["cardholderEmail"] = req.Customer.Email
	}
	path := "/api/ThreeD/Sale"
	if req.IsPreauth() {
		path = "/api/ThreeD/PreSale"
	}
	m, err := a.call(ctx, env, path, b)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	pid := r(m, "processId")
	if vpos.JStr(m, "state") != "1" || r(m, "resultCode") != "" || pid == "" {
		res := classify(m, vpos.TxResult{})
		if res.Approved() {
			res = vpos.Failure(vpos.ErrTechnical, "HalkÖde 3D oturumu açılamadı", "NO_PROCESS", *res)
		}
		return nil, res
	}
	state := map[string]string{"processId": pid}
	html := r(m, "htmlContent")
	if html == "" {
		// Sürtünmesiz akış: doğrulama sayfası yok; müşteri doğrudan dönüş adresine gönderilir, sonuç sorgu ile doğrulanır.
		return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSRedirect, URL: req.CallbackURL}, State: state}, nil
	}
	dec, err := base64.StdEncoding.DecodeString(html)
	if err != nil {
		return nil, vpos.Failure(vpos.ErrTechnical, "HalkÖde 3D içeriği çözülemedi", "BAD_3DS_HTML", vpos.TxResult{})
	}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSHTML, HTML: string(dec)}, State: state}, nil
}

// Complete3DS: dönüş parametreleri (x_body token'ı) bilgi amaçlıdır; karar imzalı ByOrderId sorgusuna göre verilir.
// Kart sahibi doğrulaması tam başarılıysa (txnStatus=Y) Complete3DSPayment ile provizyon alınır.
func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, state map[string]string) *vpos.TxResult {
	raw := vpos.RedactStrings(cb)
	pid := state["processId"]
	q, err := a.call(ctx, env, "/api/Check/ByOrderId", map[string]any{"orderId": req.OrderID, "lang": "TR"})
	if err != nil {
		return vpos.FromError(err)
	}
	fail := func(msg, code string) *vpos.TxResult {
		return vpos.Failure(vpos.Err3DSFailed, msg, code, vpos.TxResult{Raw: map[string]any{"3d": raw, "query": vpos.Redact(q)}})
	}
	switch {
	case vpos.JStr(q, "state") != "1":
		return fail(nzs(errMsg(q), "3D işlemi bulunamadı"), nzs(r(q, "resultCode"), "NOT_FOUND"))
	case pid != "" && r(q, "processId") != "" && r(q, "processId") != pid:
		return fail("3D işlem numarası eşleşmiyor", "PROCESS_MISMATCH")
	case vpos.ParseMinorInt(r(q, "amount")) != req.Amount:
		return fail("3D işlemindeki tutar ödeme tutarından farklı", "AMOUNT_MISMATCH")
	case approved(q):
		// Zaten provizyon alınmış (ör. tekrar gelen dönüş): sonucu olduğu gibi kabul et.
		res := classify(q, vpos.TxResult{ProviderTxID: nzs(pid, r(q, "processId")), OrderID: req.OrderID, Installment: req.Installment, Refs: refs(q, &req.PaymentRequest)})
		res.Raw = map[string]any{"3d": raw, "query": res.Raw}
		return res
	case r(q, "txnStatus") != "Y":
		return fail("3D doğrulama başarısız (txnStatus="+nzs(r(q, "txnStatus"), "?")+")", "3D_"+nzs(r(q, "txnStatus"), "NA"))
	}
	pid = nzs(pid, r(q, "processId"))
	m, err := a.call(ctx, env, "/api/ThreeD/Complete3DSPayment", map[string]any{"processId": pid, "orderId": req.OrderID, "lang": "TR"})
	if err != nil {
		res := vpos.FromError(err)
		if res.ErrorKind != vpos.ErrConfig {
			res.Ambiguous = true
		}
		return res
	}
	res := classify(m, vpos.TxResult{ProviderTxID: pid, OrderID: req.OrderID, Installment: req.Installment,
		Refs: map[string]string{"processId": pid, "orderId": req.OrderID, "kind": req.Kind}})
	res.Raw = map[string]any{"3d": raw, "complete": res.Raw}
	return res
}

func (a *Adapter) op(ctx context.Context, env *vpos.Env, path string, f vpos.FollowUp, extra map[string]any) *vpos.TxResult {
	pid := f.Refs["processId"]
	if pid == "" {
		return vpos.Failure(vpos.ErrInvalidRequest, "HalkÖde işlem numarası (processId) bulunamadı", "NO_PROCESS_ID", vpos.TxResult{})
	}
	b := map[string]any{"processId": pid, "orderId": nzs(f.Refs["orderId"], f.OrderID), "lang": "TR"}
	for k, v := range extra {
		b[k] = v
	}
	m, err := a.call(ctx, env, path, b)
	if err != nil {
		return vpos.FromError(err)
	}
	res := classify(m, vpos.TxResult{Refs: map[string]string{"processId": r(m, "processId")}})
	if res.ErrorKind == vpos.ErrInvalidRequest || res.ErrorKind == vpos.Err3DSFailed {
		res.Status, res.ErrorKind = vpos.StatusDeclined, vpos.ErrDeclined
	}
	return res
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	return a.op(ctx, env, "/api/Payment/PostSale", req.FollowUp, map[string]any{"amount": req.Amount})
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	return a.op(ctx, env, "/api/Payment/Void", req.FollowUp, nil)
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	if req.Points {
		return vpos.Unsupported("puan iade")
	}
	return a.op(ctx, env, "/api/Payment/Refund", req.FollowUp, map[string]any{"amount": req.Amount})
}

func (a *Adapter) Search(ctx context.Context, env *vpos.Env, req *vpos.SearchRequest) *vpos.SearchResult {
	m, err := a.call(ctx, env, "/api/Check/ByOrderId", map[string]any{"orderId": nzs(req.FollowUp.Refs["orderId"], req.FollowUp.OrderID), "lang": "TR"})
	if err != nil {
		res := vpos.FromError(err)
		return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: res.ErrorKind, Message: res.Message}
	}
	sr := &vpos.SearchResult{State: vpos.SearchUnknown, Amount: vpos.ParseMinorInt(r(m, "amount")), AuthCode: r(m, "authCode"), RRN: r(m, "rrn"),
		Code: nzs(r(m, "resultCode"), r(m, "procReturnCode")), Message: errMsg(m), Raw: vpos.Redact(m)}
	if vpos.JStr(m, "state") != "1" {
		if r(m, "resultCode") == "VB18" || r(m, "resultCode") == "VB20" {
			return sr
		}
		if vpos.LooksLikeAuthError(sr.Message) {
			sr.ErrorKind = vpos.ErrConfig
		}
		return sr
	}
	sr.Found = true
	if !approved(m) {
		if r(m, "procReturnCode") == "" && r(m, "resultCode") == "" {
			sr.State = vpos.SearchPending // 3D doğrulaması bekleniyor / provizyon alınmadı
		} else {
			sr.State = vpos.SearchDeclined
		}
		return sr
	}
	switch strings.ToLower(r(m, "txnType")) {
	case "sale", "postsale":
		sr.State = vpos.SearchApproved
	case "presale":
		sr.State = vpos.SearchPreauth
	case "void":
		sr.State = vpos.SearchCancelled
	case "refund":
		sr.State = vpos.SearchRefunded
	}
	return sr
}
