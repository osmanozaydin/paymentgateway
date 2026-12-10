// Package posnet, Yapı Kredi POSNET bağdaştırıcısıdır.
// API: XML "posnetRequest"; tutar kuruş (tamsayı), para birimi "TL/US/EU/GB", son kullanma YYAA, taksit "00"/"03".
// 3D (OOS): oosRequestData → tarayıcı formu → oosResolveMerchantData (mdStatus/mac doğrulama) → oosTranData (tahsilat).
// MAC = base64(SHA256(...)); güvenlik verisi = base64(SHA256(encKey;terminalId)).
package posnet

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"paymentgateway/internal/vpos"
)

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "yapikredi", Name: "Yapı Kredi", Group: vpos.GroupBank, Family: "posnet", IssuerKey: "yapikredi",
		Description: "Yapı Kredi Sanal POS (POSNET)",
		CredentialFields: []vpos.CredentialField{
			{Key: "merchantId", Label: "Üye İşyeri No (MID)", Required: true},
			{Key: "terminalId", Label: "Terminal No (TID)", Required: true},
			{Key: "posnetId", Label: "POSNET ID", Required: true, Help: "3D Secure için"},
			{Key: "encKey", Label: "Şifreleme Anahtarı (ENCKEY)", Secret: true, Required: true, Type: "password", Help: "3D dönüş ve MAC doğrulaması için"},
			{Key: "apiUrl", Label: "Özel API URL (opsiyonel)"},
			{Key: "gateUrl", Label: "Özel 3D Gate URL (opsiyonel)"},
		},
		Capabilities: []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapPreauth, vpos.CapPreauth3D, vpos.CapPostauth, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Notes: []string{
			"World Puan işlemleri (pointUsage/pointInquiry) POSNET'te ayrı yetki gerektirir; bu sürümde desteklenmez.",
			"Sipariş numarası POSNET kısıtı nedeniyle 20 karaktere sıfır doldurularak gönderilir.",
		},
		ThreeDModels: []string{"oos"}, MaxInstallment: 12, Currencies: []vpos.Currency{vpos.TRY, vpos.USD, vpos.EUR, vpos.GBP}, Color: "#004990",
	}
}

func endpoints(env *vpos.Env) (api, gate string) {
	api, gate = "https://posnet.yapikredi.com.tr/PosnetWebService/XML", "https://posnet.yapikredi.com.tr/3DSWebService/YKBPaymentService"
	if env.Environment == vpos.EnvTest {
		api, gate = "https://setmpos.ykb.com/PosnetWebService/XML", "https://setmpos.ykb.com/3DSWebService/YKBPaymentService"
	}
	return env.Creds.Opt("apiUrl", api), env.Creds.Opt("gateUrl", gate)
}

type acct struct{ mid, tid, posnetID, encKey string }

func load(env *vpos.Env, need3D bool) (*acct, error) {
	var a acct
	var err error
	if a.mid, err = env.Creds.Req("merchantId"); err != nil {
		return nil, err
	}
	if a.tid, err = env.Creds.Req("terminalId"); err != nil {
		return nil, err
	}
	if need3D {
		if a.posnetID, err = env.Creds.Req("posnetId"); err != nil {
			return nil, err
		}
		if a.encKey, err = env.Creds.Req("encKey"); err != nil {
			return nil, err
		}
	}
	return &a, nil
}

var currencyCode = map[vpos.Currency]string{vpos.TRY: "TL", vpos.USD: "US", vpos.EUR: "EU", vpos.GBP: "GB"}

func inst(n int) string {
	if n > 1 {
		return fmt.Sprintf("%02d", n)
	}
	return "00"
}

// orderID POSNET sipariş numarası: 20 karakter, soldan sıfırla doldurulur (sorgu için 3D'de "TDSC" öneki + 20).
func orderID(id string, prefix string) string {
	n := 20
	if prefix != "" {
		n = 24 - len(prefix)
	}
	if len(id) > n {
		id = id[len(id)-n:]
	}
	return prefix + strings.Repeat("0", n-len(id)) + id
}

func secData(encKey, tid string) string { return vpos.SHA256B64(encKey + ";" + tid) }

// mac: base64(SHA256(orderId;amount;currency;mid;securityData)).
func (a *acct) mac(oid string, amount int64, cur string) string {
	return vpos.SHA256B64(oid + ";" + vpos.MinorStr(amount) + ";" + cur + ";" + a.mid + ";" + secData(a.encKey, a.tid))
}

func (a *Adapter) call(ctx context.Context, env *vpos.Env, ac *acct, tx vpos.Fields) (map[string]any, error) {
	api, _ := endpoints(env)
	body := append(vpos.Fields{vpos.F("mid", ac.mid), vpos.F("tid", ac.tid)}, tx...)
	xml := vpos.XML("posnetRequest", body, `<?xml version="1.0" encoding="ISO-8859-9"?>`)
	res, err := env.Do(ctx, vpos.HTTPRequest{
		URL: api, Headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded; charset=ISO-8859-9"}, Body: []byte("xmldata=" + urlEscape(xml)),
	})
	if err != nil {
		return nil, err
	}
	if res.Status >= 500 {
		return nil, fmt.Errorf("banka HTTP %d", res.Status)
	}
	m, _, err := vpos.ParseXML(res.Body)
	return m, err
}

func urlEscape(s string) string { return url.QueryEscape(s) }

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// mapResp: approved=1 ve respCode boş → onay. approved=0/2 → red.
func mapResp(m map[string]any, installment int) *vpos.TxResult {
	approved, code, txt := vpos.Get(m, "approved"), vpos.Get(m, "respCode"), vpos.Get(m, "respText")
	res := vpos.TxResult{Code: code, Message: txt, AuthCode: vpos.Get(m, "authCode"), RRN: vpos.Get(m, "hostlogkey"), OrderID: vpos.Get(m, "orderId"), Installment: installment,
		Raw: vpos.Redact(m), Refs: map[string]string{"hostLogKey": vpos.Get(m, "hostlogkey"), "authCode": vpos.Get(m, "authCode")}}
	res.ProviderTxID = res.RRN
	if approved == "1" && code == "" {
		return vpos.Approved(res)
	}
	if approved == "" && code == "" {
		return vpos.Failure(vpos.ErrTechnical, first(txt, "Bankadan yanıt alınamadı"), "", res)
	}
	if isConfigText(txt) {
		return vpos.Failure(vpos.ErrConfig, first(txt, "POSNET yapılandırma hatası"), code, res)
	}
	return vpos.Declined(first(txt, "İşlem reddedildi"), code, res)
}

// isConfigText, yanıt metni işyeri/terminal/imza gibi kimlik bilgisi hatasına işaret ediyorsa true döner
// (kart red nedenlerinden ayırmak için; kod aralıklarına güvenilmez).
func isConfigText(txt string) bool {
	u := strings.ToUpper(vpos.ASCIIFold(txt))
	for _, k := range []string{"TERMINAL", "MERCHANT", "ISYERI", "IMZA", "MAC HATA", "YETKISIZ ISYERI"} {
		if strings.Contains(u, k) {
			return true
		}
	}
	return false
}

func txnTag(preauth bool) string {
	if preauth {
		return "auth"
	}
	return "sale"
}

func (a *Adapter) Sale(ctx context.Context, env *vpos.Env, req *vpos.PaymentRequest) *vpos.TxResult {
	if req.Points != nil {
		return vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	}
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	tx := vpos.Fields{vpos.F("tranDateRequired", "1"), vpos.F(txnTag(req.IsPreauth()), vpos.Fields{
		vpos.F("orderID", orderID(req.OrderID, "")), vpos.F("installment", inst(req.Installment)), vpos.F("amount", vpos.MinorStr(req.Amount)),
		vpos.F("currencyCode", currencyCode[req.Currency]), vpos.F("ccno", req.Card.Number), vpos.F("expDate", req.Card.YY()+req.Card.MM()), vpos.F("cvc", req.Card.CVV),
	})}
	m, err := a.call(ctx, env, ac, tx)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, req.Installment)
}

func (a *Adapter) Begin3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest) (*vpos.ThreeDSBegin, *vpos.TxResult) {
	if req.Points != nil {
		return nil, vpos.FromError(&vpos.ConfigError{Msg: "Bu sağlayıcı puanla ödemeyi desteklemiyor"})
	}
	ac, err := load(env, true)
	if err != nil {
		return nil, vpos.FromError(err)
	}
	tranType := "Sale"
	if req.IsPreauth() {
		tranType = "Auth"
	}
	m, err := a.call(ctx, env, ac, vpos.Fields{vpos.F("oosRequestData", vpos.Fields{
		vpos.F("posnetid", ac.posnetID), vpos.F("ccno", req.Card.Number), vpos.F("expDate", req.Card.YY()+req.Card.MM()), vpos.F("cvc", req.Card.CVV),
		vpos.F("amount", vpos.MinorStr(req.Amount)), vpos.F("currencyCode", currencyCode[req.Currency]), vpos.F("installment", inst(req.Installment)),
		vpos.F("XID", orderID(req.OrderID, "")), vpos.F("cardHolderName", vpos.ASCIIFold(req.Card.Holder)), vpos.F("tranType", tranType),
	})})
	if err != nil {
		return nil, vpos.FromError(err)
	}
	if vpos.Get(m, "approved") != "1" {
		return nil, mapResp(m, req.Installment)
	}
	d := vpos.GetMap(m, "oosRequestDataResponse")
	data1, data2, sign := vpos.Get(d, "data1"), vpos.Get(d, "data2"), vpos.Get(d, "sign")
	if data1 == "" || sign == "" {
		return nil, vpos.Failure(vpos.ErrTechnical, "POSNET 3D verisi alınamadı", "NO_OOS_DATA", vpos.TxResult{Raw: vpos.Redact(m)})
	}
	_, gate := endpoints(env)
	lang := "tr"
	if req.Lang == "en" {
		lang = "en"
	}
	fields := map[string]string{"mid": ac.mid, "posnetID": ac.posnetID, "posnetData": data1, "posnetData2": data2, "digest": sign, "merchantReturnURL": req.CallbackURL, "url": "", "lang": lang}
	return &vpos.ThreeDSBegin{Init: vpos.ThreeDSInit{Kind: vpos.ThreeDSForm, Action: gate, Method: "POST", Fields: fields}, State: map[string]string{}}, nil
}

func (a *Adapter) Complete3DS(ctx context.Context, env *vpos.Env, req *vpos.ThreeDSRequest, cb map[string]string, _ map[string]string) *vpos.TxResult {
	ac, err := load(env, true)
	if err != nil {
		return vpos.FromError(err)
	}
	raw := vpos.RedactStrings(cb)
	cur := currencyCode[req.Currency]
	oid := orderID(req.OrderID, "")
	// 1) 3D sonucunu çöz + MAC doğrula
	resolve := vpos.Fields{vpos.F("oosResolveMerchantData", vpos.Fields{
		vpos.F("bankData", cb["BankPacket"]), vpos.F("merchantData", cb["MerchantPacket"]), vpos.F("sign", cb["Sign"]), vpos.F("mac", ac.mac(oid, req.Amount, cur)),
	})}
	m, err := a.call(ctx, env, ac, resolve)
	if err != nil {
		return vpos.FromError(err)
	}
	r := vpos.GetMap(m, "oosResolveMerchantDataResponse")
	if vpos.Get(m, "approved") != "1" || len(r) == 0 {
		return vpos.Failure(vpos.Err3DSFailed, first(vpos.Get(m, "respText"), "3D sonucu çözülemedi"), first(vpos.Get(m, "respCode"), "RESOLVE"), vpos.TxResult{Raw: raw})
	}
	md := vpos.Get(r, "mdStatus")
	if md != "1" && md != "2" && md != "3" && md != "4" {
		return vpos.Failure(vpos.Err3DSFailed, first(vpos.Get(r, "mdErrorMessage"), "3D doğrulama başarısız (mdStatus="+md+")"), "MD_"+first(md, "NA"), vpos.TxResult{Raw: raw})
	}
	// MAC: mdStatus;xid;amount;currency;mid;securityData
	want := vpos.SHA256B64(md + ";" + vpos.Get(r, "xid") + ";" + vpos.Get(r, "amount") + ";" + vpos.Get(r, "currency") + ";" + ac.mid + ";" + secData(ac.encKey, ac.tid))
	if got := vpos.Get(r, "mac"); got == "" || !vpos.SafeEqual(want, got) {
		return vpos.Failure(vpos.Err3DSFailed, "3D doğrulama imzası (MAC) geçersiz", "MAC_MISMATCH", vpos.TxResult{Raw: raw})
	}
	if x := vpos.Get(r, "xid"); x != "" && x != oid {
		return vpos.Failure(vpos.Err3DSFailed, "Sipariş numarası eşleşmiyor", "ORDER_MISMATCH", vpos.TxResult{Raw: raw})
	}
	// 2) Tahsilat
	tran := vpos.Fields{vpos.F("oosTranData", vpos.Fields{
		vpos.F("bankData", cb["BankPacket"]), vpos.F("merchantData", cb["MerchantPacket"]), vpos.F("sign", cb["Sign"]), vpos.F("wpAmount", "0"), vpos.F("mac", ac.mac(oid, req.Amount, cur)),
	})}
	m, err = a.call(ctx, env, ac, tran)
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, req.Installment)
}

func (a *Adapter) PostAuth(ctx context.Context, env *vpos.Env, req *vpos.PostAuthRequest) *vpos.TxResult {
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, ac, vpos.Fields{vpos.F("tranDateRequired", "1"), vpos.F("capt", vpos.Fields{
		vpos.F("hostLogKey", req.Refs["hostLogKey"]), vpos.F("amount", vpos.MinorStr(req.Amount)), vpos.F("currencyCode", currencyCode[req.Currency]), vpos.F("installment", inst(req.Installment)),
	})})
	if err != nil {
		return vpos.FromError(err)
	}
	res := mapResp(m, 0)
	if res.Approved() {
		res.Refs["phase"] = "capt" // sonraki iptal, kapama işlemini (capt) geri almalı
	}
	return res
}

func (a *Adapter) Cancel(ctx context.Context, env *vpos.Env, req *vpos.CancelRequest) *vpos.TxResult {
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	// İptal edilecek işlem türü: ön provizyon kapandıysa "capt", değilse "sale".
	txn := "sale"
	if req.Refs["phase"] == "capt" {
		txn = "capt"
	}
	m, err := a.call(ctx, env, ac, vpos.Fields{vpos.F("tranDateRequired", "1"), vpos.F("reverse", vpos.Fields{
		vpos.F("transaction", txn), vpos.F("authCode", nilIfEmpty(req.Refs["authCode"])), vpos.F("hostLogKey", req.Refs["hostLogKey"]),
	})})
	if err != nil {
		return vpos.FromError(err)
	}
	return mapResp(m, 0)
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (a *Adapter) Refund(ctx context.Context, env *vpos.Env, req *vpos.RefundRequest) *vpos.TxResult {
	ac, err := load(env, false)
	if err != nil {
		return vpos.FromError(err)
	}
	m, err := a.call(ctx, env, ac, vpos.Fields{vpos.F("tranDateRequired", "1"), vpos.F("return", vpos.Fields{
		vpos.F("amount", vpos.MinorStr(req.Amount)), vpos.F("currencyCode", currencyCode[req.Currency]), vpos.F("hostLogKey", req.Refs["hostLogKey"]),
	})})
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
	// 3D'siz siparişlerde önek yok; 3D siparişlerde "TDSC" öneki. İkisi de denenir.
	var last map[string]any
	for _, prefix := range []string{"", "TDSC"} {
		m, err := a.call(ctx, env, ac, vpos.Fields{vpos.F("agreement", vpos.Fields{vpos.F("orderID", orderID(req.OrderID, prefix))})})
		if err != nil {
			r := vpos.FromError(err)
			return &vpos.SearchResult{State: vpos.SearchUnknown, ErrorKind: r.ErrorKind, Message: r.Message}
		}
		last = m
		if vpos.Get(m, "approved") == "1" && vpos.Get(m, "respCode") == "" {
			tx := vpos.GetMap(m, "transactions", "transaction")
			state := vpos.SearchApproved
			switch strings.ToLower(vpos.Get(tx, "state")) {
			case "reverse":
				state = vpos.SearchCancelled
			case "return":
				state = vpos.SearchRefunded
			case "auth":
				state = vpos.SearchPreauth
			}
			return &vpos.SearchResult{Found: true, State: state, Amount: vpos.ParseMinorInt(vpos.Get(tx, "amount")), AuthCode: vpos.Get(tx, "authCode"), RRN: vpos.Get(tx, "hostlogkey"), Raw: vpos.Redact(m)}
		}
	}
	code := vpos.Get(last, "respCode")
	if isConfigText(vpos.Get(last, "respText")) {
		return &vpos.SearchResult{State: vpos.SearchUnknown, Code: code, Message: vpos.Get(last, "respText"), ErrorKind: vpos.ErrConfig, Raw: vpos.Redact(last)}
	}
	return &vpos.SearchResult{Found: false, State: vpos.SearchUnknown, Code: code, Message: vpos.Get(last, "respText"), Raw: vpos.Redact(last)}
}
