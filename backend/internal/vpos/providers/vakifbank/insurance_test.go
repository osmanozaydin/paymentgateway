package vakifbank

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

func insReq() *vpos.PaymentRequest {
	return &vpos.PaymentRequest{OrderID: "INS1", Amount: 8000, Currency: vpos.TRY, Installment: 1, Kind: "sale",
		Customer: vpos.Customer{IP: "1.1.1.1"}, PartialCard: &vpos.PartialCard{First8: "49384101", Last4: "5591", IdentityNo: "74924239426"}}
}

// Rehber §2.2 / §6.3: form gövdesi ve JSON yanıt.
func TestInsuranceSale(t *testing.T) {
	f := &fake{resp: []string{`{"TransactionType":"Sale","AuthCode":"613698","ResultDetail":"İŞLEM BAŞARILI","BatchNo":802,"CurrencyAmount":80.00,
"TransactionId":"INS1","Rrn":"619941935116","CurrencyCode":949,"ResultCode":"0000","HostDate":"20260718162906"}`}}
	r := (&InsuranceAdapter{}).Sale(context.Background(), env(f), insReq())
	if !r.Approved() || r.AuthCode != "613698" || r.RRN != "619941935116" || r.Refs["transactionId"] != "INS1" {
		t.Fatalf("sonuç: %+v", r)
	}
	if f.urls[0] != insuranceTest {
		t.Fatalf("url: %s", f.urls[0])
	}
	if ct := f.headers[0].Get("Content-Type"); ct != "application/x-www-form-urlencoded" {
		t.Fatalf("content-type: %s", ct)
	}
	q, _ := url.ParseQuery(f.body[0])
	want := map[string]string{"MerchantId": "000100000013506", "TerminalNo": "VP000579", "TransactionType": "Sale", "InquiryValue": "74924239426",
		"CurrencyAmount": "80.00", "CurrencyCode": "949", "CardNoFirst": "49384101", "CardNoLast": "5591", "ClientIp": "1.1.1.1", "TransactionId": "INS1"}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, beklenen %q", k, q.Get(k), v)
		}
	}
	for _, k := range []string{"NumberOfInstallments", "MerchantType", "HostSubMerchantId", "Pan", "Cvv"} {
		if q.Has(k) {
			t.Errorf("%s gönderilmemeli", k)
		}
	}
	if s, _ := r.Raw["InquiryValue"].(string); s != "" && s != "***" {
		t.Errorf("kimlik ham yanıtta maskelenmeli: %v", r.Raw)
	}
}

// Rehber §3.1 ve §7.3: ana bayi → alt bayi; iptalde TerminalNo yerine HostSubMerchantId + MerchantType=2.
func TestInsuranceSubMerchant(t *testing.T) {
	f := &fake{resp: []string{`{"ResultCode":"1061","ResultDetail":"Aynı sipariş"}`, `<VposResponse><ResultCode>0000</ResultCode></VposResponse>`}}
	e := env(f)
	e.Creds["hostSubMerchantId"] = "000100000012854"
	req := insReq()
	req.Installment = 3
	r := (&InsuranceAdapter{}).Sale(context.Background(), e, req)
	if r.Approved() {
		t.Fatal("1061 onay sayılmamalı")
	}
	q, _ := url.ParseQuery(f.body[0])
	if q.Get("MerchantType") != "2" || q.Get("HostSubMerchantId") != "000100000012854" || q.Get("NumberOfInstallments") != "3" {
		t.Fatalf("alt bayi/taksit alanları: %v", q)
	}
	c := (&InsuranceAdapter{}).Cancel(context.Background(), e, &vpos.CancelRequest{FollowUp: vpos.FollowUp{OrderID: "INS1", Refs: map[string]string{"transactionId": "TX9"}}})
	if !c.Approved() {
		t.Fatalf("iptal: %+v", c)
	}
	b := f.body[1]
	for _, s := range []string{"<HostSubMerchantId>000100000012854</HostSubMerchantId>", "<MerchantType>2</MerchantType>", "<ReferenceTransactionId>TX9</ReferenceTransactionId>", "<TransactionType>Cancel</TransactionType>"} {
		if !strings.Contains(b, s) {
			t.Errorf("iptal isteğinde %s yok: %s", s, b)
		}
	}
	if strings.Contains(b, "TerminalNo") {
		t.Errorf("alt bayi iptalinde TerminalNo gönderilmemeli: %s", b)
	}
}

func TestInsuranceValidation(t *testing.T) {
	cases := map[string]func(*vpos.PaymentRequest){
		"kısmi kart yok": func(r *vpos.PaymentRequest) { r.PartialCard = nil },
		"ilk 8 kısa":     func(r *vpos.PaymentRequest) { r.PartialCard.First8 = "4938410" },
		"kimlik 9 hane":  func(r *vpos.PaymentRequest) { r.PartialCard.IdentityNo = "123456789" },
		"döviz":          func(r *vpos.PaymentRequest) { r.Currency = vpos.USD },
		"ön provizyon":   func(r *vpos.PaymentRequest) { r.Kind = "preauth" },
	}
	for name, mut := range cases {
		f := &fake{}
		r := insReq()
		mut(r)
		if res := (&InsuranceAdapter{}).Sale(context.Background(), env(f), r); res.ErrorKind != vpos.ErrConfig || len(f.urls) != 0 {
			t.Errorf("%s: %+v (istek sayısı %d)", name, res, len(f.urls))
		}
	}
}
