package param

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

type fake struct {
	actions, bodies []string
	resp            map[string]string // SOAP metodu -> <metod>Result içeriği
}

func (f *fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	action := strings.Trim(r.Header.Get("SOAPAction"), `"`)
	method := action[strings.LastIndex(action, "/")+1:]
	f.actions, f.bodies = append(f.actions, method), append(f.bodies, string(b))
	body := `<?xml version="1.0" encoding="utf-8"?><soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><` + method +
		`Response xmlns="https://turkpos.com.tr/"><` + method + `Result>` + f.resp[method] + `</` + method + `Result></` + method + `Response></soap:Body></soap:Envelope>`
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/xml; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

const guid = "0c13d406-873b-403b-9c09-a5766840d98c"

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "param", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{"clientCode": "10738", "clientUsername": "Test", "clientPassword": "Test", "guid": guid}}
}

// Referans kütüphanenin birim testlerindeki bilinen imza değerleri.
func TestHashGoldenVectors(t *testing.T) {
	if got := Hash("10738", guid, "3", "1.000,01", "1.000,01", "202412293F4E"); got != "jsLYSB3lJ81leFgDLw4D8PbXURs=" {
		t.Fatalf("Islem_Hash: %s", got)
	}
	cb := map[string]string{"md": "581877:A65A349B0BAE27FC6567294215158DD8AE223843B5C96462F04A750CA7E8B165:3680:##500100000", "mdStatus": "1", "orderId": "2025011749D1",
		"islemGUID": "35513153-9902-4a4c-a256-af6ed9cadc52"}
	if got := CallbackHash(guid, cb); got != "b1D7+nI3j4k3WGJuhW5IuPOFpEE=" {
		t.Fatalf("3D dönüş imzası: %s", got)
	}
}

var card = vpos.Card{Number: "4446763125813623", ExpMonth: "12", ExpYear: "2026", CVV: "000", Holder: "John Doe"}

func TestThreeDSFlow(t *testing.T) {
	f := &fake{resp: map[string]string{
		"TP_WMD_UCD": `<Islem_ID>0</Islem_ID><Islem_GUID>g-1</Islem_GUID><UCD_HTML>&lt;html&gt;&lt;form action="https://acs"&gt;&lt;/form&gt;&lt;/html&gt;</UCD_HTML><Sonuc>1</Sonuc><Sonuc_Str>Başarılı</Sonuc_Str>`,
		"TP_WMD_Pay": `<Sonuc>1</Sonuc><Sonuc_Ack>Odeme Islemi Basarili</Sonuc_Ack><Dekont_ID>3007296662</Dekont_ID><Siparis_ID>PGP1</Siparis_ID><Bank_AuthCode>A1</Bank_AuthCode><Bank_HostRefNum>R1</Bank_HostRefNum><Bank_Trans_ID>T1</Bank_Trans_ID>`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGP1", Amount: 100001, Currency: vpos.TRY, Installment: 3, Kind: "sale", Card: card}, CallbackURL: "https://api.test/cb"}
	begin, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || begin.Init.Kind != vpos.ThreeDSHTML || begin.Init.HTML != `<html><form action="https://acs"></form></html>` {
		t.Fatalf("3D HTML bekleniyordu: %+v %+v", begin, fail)
	}
	body := f.bodies[0]
	for _, want := range []string{`<TP_WMD_UCD xmlns="https://turkpos.com.tr/"><G><CLIENT_CODE>10738</CLIENT_CODE>`, "<Islem_Guvenlik_Tip>3D</Islem_Guvenlik_Tip>",
		"<Islem_Tutar>1000,01</Islem_Tutar>", "<Taksit>3</Taksit>", "<KK_SK_Yil>2026</KK_SK_Yil>", "<Basarili_URL>https://api.test/cb</Basarili_URL>",
		"<Islem_Hash>" + Hash("10738", guid, "3", "1000,01", "1000,01", "PGP1") + "</Islem_Hash>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("istekte %q yok:\n%s", want, body)
		}
	}
	cb := map[string]string{"md": "m", "mdStatus": "1", "orderId": "PGP1", "islemGUID": "g-1", "transactionAmount": "1000,01"}
	cb["islemHash"] = CallbackHash(guid, cb)
	res := a.Complete3DS(context.Background(), env(f), req, cb, begin.State)
	if !res.Approved() || res.AuthCode != "A1" || res.RRN != "R1" || f.actions[1] != "TP_WMD_Pay" || !strings.Contains(f.bodies[1], "<UCD_MD>m</UCD_MD>") {
		t.Fatalf("TP_WMD_Pay ile onay bekleniyordu: %+v", res)
	}
	cb["islemHash"] = "sahte"
	if r := a.Complete3DS(context.Background(), env(f), req, cb, begin.State); r.ErrorKind != vpos.Err3DSFailed || len(f.actions) != 2 {
		t.Fatalf("sahte imza reddedilmeli: %+v", r)
	}
}

func TestNonSecureFallbackIsVerified(t *testing.T) {
	f := &fake{resp: map[string]string{
		"TP_WMD_UCD":          `<Islem_ID>55</Islem_ID><UCD_HTML>NONSECURE</UCD_HTML><Sonuc>1</Sonuc>`,
		"TP_Islem_Sorgulama4": `<Sonuc>1</Sonuc><Sonuc_Str>ok</Sonuc_Str><DT_Bilgi><Durum>SUCCESS</Durum><Islem_Tip>SALE</Islem_Tip><Toplam_Tutar>10.5</Toplam_Tutar><Bank_AuthCode>X</Bank_AuthCode></DT_Bilgi>`,
	}}
	a := &Adapter{}
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "PGP2", Amount: 1050, Currency: vpos.TRY, Installment: 1, Kind: "sale", Card: card}, CallbackURL: "https://api.test/cb"}
	begin, fail := a.Begin3DS(context.Background(), env(f), req)
	if fail != nil || begin.State["nonsecure"] != "1" || !strings.Contains(begin.Init.HTML, "https://api.test/cb") {
		t.Fatalf("NONSECURE dönüş adresine yönlendirilmeli: %+v %+v", begin, fail)
	}
	res := a.Complete3DS(context.Background(), env(f), req, map[string]string{"pgw_nonsecure": "1"}, begin.State)
	if !res.Approved() || res.AuthCode != "X" || f.actions[1] != "TP_Islem_Sorgulama4" {
		t.Fatalf("sorgu ile doğrulanan onay bekleniyordu: %+v", res)
	}
	f.resp["TP_Islem_Sorgulama4"] = `<Sonuc>-1</Sonuc><Sonuc_Str>bulunamadı</Sonuc_Str>`
	if r := a.Complete3DS(context.Background(), env(f), req, map[string]string{"pgw_nonsecure": "1"}, begin.State); !r.Pending || r.Approved() {
		t.Fatalf("doğrulanamayan NONSECURE bekleyen kalmalı: %+v", r)
	}
}

func TestCancelRefundFormats(t *testing.T) {
	f := &fake{resp: map[string]string{"TP_Islem_Iptal_Iade_Kismi2": `<Sonuc>1</Sonuc>`, "TP_Islem_Iptal_OnProv": `<Sonuc>1</Sonuc>`}}
	a := &Adapter{}
	if r := a.Refund(context.Background(), env(f), &vpos.RefundRequest{FollowUp: vpos.FollowUp{OrderID: "PGP1"}, Amount: 2550}); !r.Approved() ||
		!strings.Contains(f.bodies[0], "<Durum>IADE</Durum>") || !strings.Contains(f.bodies[0], "<Tutar>25.50</Tutar>") {
		t.Fatalf("iade isteği hatalı: %+v\n%s", r, f.bodies[0])
	}
	if r := a.Cancel(context.Background(), env(f), &vpos.CancelRequest{FollowUp: vpos.FollowUp{OrderID: "PGP1", Refs: map[string]string{"kind": "preauth"}}}); !r.Approved() || f.actions[1] != "TP_Islem_Iptal_OnProv" {
		t.Fatalf("ön provizyon iptali TP_Islem_Iptal_OnProv ile yapılmalı: %+v", r)
	}
}
