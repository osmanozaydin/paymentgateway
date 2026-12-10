package vakifbank

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

// jsonFake yanıtları URL sonekine göre döndürür.
type jsonFake struct {
	resp map[string]string
	urls []string
	body []string
}

func (f *jsonFake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.urls, f.body = append(f.urls, r.URL.String()), append(f.body, string(b))
	out := `{"ErrorCode":"9999"}`
	for suf, v := range f.resp {
		if strings.HasSuffix(r.URL.Path, suf) {
			out = v
		}
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(out))}, nil
}

// Rehber §2.3 test üye işyeri.
func cpEnv(d vpos.HTTPDoer, extra ...string) *vpos.Env {
	c := vpos.Credentials{"merchantId": "000000000007955", "terminalId": "VP000123", "password": "123Ab456"}
	for i := 0; i+1 < len(extra); i += 2 {
		c[extra[i]] = extra[i+1]
	}
	return &vpos.Env{ProviderCode: "vakifbank-ortak", Environment: vpos.EnvTest, HTTP: d, Creds: c}
}

func cpReq() *vpos.ThreeDSRequest {
	return &vpos.ThreeDSRequest{
		PaymentRequest: vpos.PaymentRequest{OrderID: "PGC1", Amount: 1011, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card,
			Customer: vpos.Customer{IP: "85.1.1.1", Email: "a@b.com", Phone: "5305434343"}},
		CallbackURL: "https://api.example.com/v1/3ds/callback/pay_1/tok",
	}
}

const tokenOK = `{"CommonPaymentUrl":"https://guvenliodeme-test.vakifbank.com.tr/CommonPayment/SecurePayment","PaymentToken":"8bc4365e-bfee-490f-941c-94d448a51eea","ResponseMessage":"İŞLEM BAŞARILI","ErrorCode":"0000"}`

func TestCommonPaymentBegin(t *testing.T) {
	f := &jsonFake{resp: map[string]string{"/CreateTokenCPY": tokenOK}}
	begin, r := (&CommonAdapter{}).Begin3DS(context.Background(), cpEnv(f), cpReq())
	if r != nil {
		t.Fatalf("hata: %+v", r)
	}
	if begin.Init.Kind != vpos.ThreeDSRedirect || begin.Init.URL != "https://guvenliodeme-test.vakifbank.com.tr/CommonPayment/SecurePayment?PTKN=8bc4365e-bfee-490f-941c-94d448a51eea" {
		t.Fatalf("yönlendirme: %+v", begin.Init)
	}
	if begin.State["paymentToken"] != "8bc4365e-bfee-490f-941c-94d448a51eea" || begin.NeedsCard {
		t.Fatalf("durum: %+v", begin)
	}
	if !strings.HasSuffix(f.urls[0], "/commonPayment/CreateTokenCPY") {
		t.Fatalf("adres: %s", f.urls[0])
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(f.body[0]), &body)
	for k, want := range map[string]any{"MerchantNumber": "000000000007955", "TerminalNumber": "VP000123", "TransactionType": "Sale", "OrderId": "PGC1",
		"TransactionId": "PGC1", "Amount": 10.11, "CurrencyCode": 949.0, "SecureType": 1.0, "Pan": card.Number, "ExpireMonth": "12", "ExpireYear": "2029",
		"SuccessUrl": cpReq().CallbackURL, "FailUrl": cpReq().CallbackURL, "CHPhoneNumber": "905305434343", "ClientIp": "85.1.1.1"} {
		if body[k] != want {
			t.Fatalf("%s = %v, beklenen %v", k, body[k], want)
		}
	}

	// Kart banka sayfasında girilecekse kart alanları gönderilmez.
	f2 := &jsonFake{resp: map[string]string{"/CreateTokenCPY": tokenOK}}
	if _, r := (&CommonAdapter{}).Begin3DS(context.Background(), cpEnv(f2, "cardOnBankPage", "1"), cpReq()); r != nil {
		t.Fatal(r)
	}
	if strings.Contains(f2.body[0], card.Number) || strings.Contains(f2.body[0], "Cvv") {
		t.Fatalf("kart gönderilmemeli: %s", f2.body[0])
	}

	// Yetki hatası yapılandırma hatasıdır (failover yok, kart reddi değil).
	f3 := &jsonFake{resp: map[string]string{"/CreateTokenCPY": `{"ResponseMessage":"Kimlik doğrulama başarısız","ErrorCode":"2005"}`}}
	if _, r := (&CommonAdapter{}).Begin3DS(context.Background(), cpEnv(f3), cpReq()); r == nil || r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("yapılandırma hatası bekleniyordu: %+v", r)
	}
}

func TestCommonPaymentComplete(t *testing.T) {
	st := map[string]string{"paymentToken": "31677982-1a1c-4595-a012-ce93c6b4db7a"}
	ok := `{"Rc":"0000","AuthCode":"518974","Rrn":"618134932606","Message":"İŞLEM BAŞARILI","TransactionId":"eae6c7e3","PaymentToken":"31677982-1a1c-4595-a012-ce93c6b4db7a",
		"MaskedPan":"55210101****9928","Amount":"10.11","Status":3,"StatusDetail":"Is Used"}`
	f := &jsonFake{resp: map[string]string{"/GetVposTransaction": ok}}
	// Dönüş formundaki sahte "başarılı" alanlar dikkate alınmaz; sonuç sorgudan gelir.
	res := (&CommonAdapter{}).Complete3DS(context.Background(), cpEnv(f), cpReq(), map[string]string{"Rc": "0000"}, st)
	if !res.Approved() || res.AuthCode != "518974" || res.Refs["transactionId"] != "eae6c7e3" || res.MaskedCard == "" {
		t.Fatalf("onay: %+v", res)
	}
	if !strings.Contains(f.body[0], `"PaymentToken":"31677982-1a1c-4595-a012-ce93c6b4db7a"`) {
		t.Fatalf("sorgu gövdesi: %s", f.body[0])
	}

	cases := map[string]struct {
		resp string
		kind vpos.ErrorKind
	}{
		"tutar":        {strings.Replace(ok, `"10.11"`, `"1.00"`, 1), vpos.Err3DSFailed},
		"token":        {strings.Replace(ok, `"PaymentToken":"31677982-1a1c-4595-a012-ce93c6b4db7a"`, `"PaymentToken":"baska"`, 1), vpos.Err3DSFailed},
		"red":          {`{"Rc":"051","Message":"Limit yetersiz","PaymentToken":"31677982-1a1c-4595-a012-ce93c6b4db7a"}`, vpos.ErrDeclined},
		"tamamlanmadı": {`{"Rc":"","Status":1,"StatusDetail":"Not Used","PaymentToken":"31677982-1a1c-4595-a012-ce93c6b4db7a"}`, vpos.Err3DSFailed},
	}
	for name, c := range cases {
		f := &jsonFake{resp: map[string]string{"/GetVposTransaction": c.resp}}
		r := (&CommonAdapter{}).Complete3DS(context.Background(), cpEnv(f), cpReq(), nil, st)
		if r.Approved() || r.ErrorKind != c.kind {
			t.Fatalf("%s: %+v", name, r)
		}
	}
}

func TestCommonPaymentRejectsUnsupported(t *testing.T) {
	f := &jsonFake{}
	pre := cpReq()
	pre.Kind = "preauth"
	if _, r := (&CommonAdapter{}).Begin3DS(context.Background(), cpEnv(f), pre); r == nil || r.ErrorKind != vpos.ErrConfig {
		t.Fatalf("ön provizyon reddedilmeli: %+v", r)
	}
	if len(f.body) != 0 {
		t.Fatal("bankaya istek gitmemeli")
	}
}
