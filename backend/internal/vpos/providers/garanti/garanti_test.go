package garanti

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"paymentgateway/internal/vpos"
)

// Vektörler mewebstudio/pos test paketinden.
func testAcct() *acct {
	return &acct{merchantID: "7000679", terminalID: "30691298", provUser: "PROVAUT", provPass: "123qweASD/", refundUser: "PROVRFN", refundPass: "123qweASD/", storeKey: "12345678"}
}

func TestHash3DVector(t *testing.T) {
	f := map[string]string{
		"terminalid": "30691298", "orderid": "order222", "txnamount": "10025", "txninstallmentcount": "", "txntype": "sales",
		"txncurrencycode": "949", "successurl": "https://domain.com/success", "errorurl": "https://domain.com/fail_url",
	}
	want := "372D6CB20B2B699D0A6667DFF46E3AA8CF3F9D8C2BB69A7C411895151FFCFAAB5277CCFE3B3A06035FEEFBFBFD40C79DBE51DBF867D0A24B37335A28F0CEFDE2"
	if got := testAcct().hash3D(f); got != want {
		t.Fatalf("3D hash uyuşmuyor\n got  %s\n want %s", got, want)
	}
}

func TestAPIHashVectors(t *testing.T) {
	a := testAcct()
	cases := []struct{ order, amount, want string }{
		{"order222", "10025", "0CFE09F107274C6A07292DA061A4EECAB0F5F0CF87F831F2D3626A3346A941126C52D1D95A3B77ADF5AC348B3D25C76BA5D8D98A29557D087D3367BFFACCD25C"},
		{"4499996", "100", "C0C88761726D1844AF49FBE756DBE4586F7339169994CF700AE50AA8EAD0C8E81F5828C3392CE39CFC3F8C976FC3E24B576F4DB55DAF2E7D3A6F6B6E5E89B189"},
		{"4499996", "202", "0F97D922001221B9C90AA692CF5D4082FF6D3EB38BE863A47F9C08E63CD87312270D6F298E5FBBC320654861DA1C6EE826E0C83E904916351A9D3032FA426BAA"},
	}
	for _, c := range cases {
		if got := a.apiHash(c.order, "", c.amount, "949", a.provPass); got != c.want {
			t.Errorf("hash uyuşmuyor (%s/%s)\n got  %s\n want %s", c.order, c.amount, got, c.want)
		}
	}
}

type fakeDoer struct{ last, resp string }

func (f *fakeDoer) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.last = string(b)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/xml"}}, Body: io.NopCloser(strings.NewReader(f.resp))}, nil
}

func env(d vpos.HTTPDoer) *vpos.Env {
	return &vpos.Env{ProviderCode: "garanti", Environment: vpos.EnvTest, HTTP: d, Creds: vpos.Credentials{
		"merchantId": "7000679", "terminalId": "30691298", "provUserId": "PROVAUT", "provPassword": "123qweASD/",
		"refundUserId": "PROVRFN", "refundPassword": "123qweASD/", "storeKey": "12345678",
	}}
}

const approvedXML = `<GVPSResponse><Mode></Mode><Order><OrderID>ORD1</OrderID><GroupID></GroupID></Order><Transaction><Response><Source>HOST</Source><Code>00</Code><ReasonCode>00</ReasonCode><Message>Approved</Message><ErrorMsg></ErrorMsg><SysErrMsg></SysErrMsg></Response><RetrefNum>123456789012</RetrefNum><AuthCode>123456</AuthCode></Transaction></GVPSResponse>`

func TestSaleAmountInKurusAndReward(t *testing.T) {
	f := &fakeDoer{resp: approvedXML}
	res := (&Adapter{}).Sale(context.Background(), env(f), &vpos.PaymentRequest{
		OrderID: "ORD1", Amount: 10025, Currency: vpos.TRY, Installment: 1, Kind: "sale",
		Card:     vpos.Card{Number: "4282209027132016", ExpMonth: "05", ExpYear: "2030", CVV: "358"},
		Customer: vpos.Customer{IP: "1.2.3.4"}, Points: &vpos.PointsUse{Amount: 500},
	})
	if !res.Approved() || res.RRN != "123456789012" || res.AuthCode != "123456" || res.PointsUsed != 500 {
		t.Fatalf("beklenmeyen sonuç: %+v", res)
	}
	for _, want := range []string{"<Amount>10025</Amount>", "<ExpireDate>0530</ExpireDate>", "<Type>sales</Type>", "<Mode>TEST</Mode>", "<ID>30691298</ID>",
		"<RewardList><Reward><Type>BNS</Type><UsedAmount>500</UsedAmount></Reward></RewardList>", "<InstallmentCnt></InstallmentCnt>"} {
		if !strings.Contains(f.last, want) {
			t.Errorf("istekte %s yok:\n%s", want, f.last)
		}
	}
}

func TestRefundUsesRefundUserAndOriginalRetref(t *testing.T) {
	f := &fakeDoer{resp: approvedXML}
	res := (&Adapter{}).Refund(context.Background(), env(f), &vpos.RefundRequest{
		FollowUp: vpos.FollowUp{OrderID: "ORD1", Currency: vpos.TRY, Refs: map[string]string{"retrefNum": "999"}}, Amount: 202,
	})
	if !res.Approved() {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	for _, want := range []string{"<ProvUserID>PROVRFN</ProvUserID>", "<Type>refund</Type>", "<OriginalRetrefNum>999</OriginalRetrefNum>", "<Amount>202</Amount>"} {
		if !strings.Contains(f.last, want) {
			t.Errorf("istekte %s yok:\n%s", want, f.last)
		}
	}
}

func TestPointsInquiryParsesBalances(t *testing.T) {
	xml := `<GVPSResponse><Order><OrderID>Q1</OrderID></Order><Transaction><Response><Code>00</Code></Response><RewardInqResult><RewardList><Reward><Type>BNS</Type><TotalAmount>12550</TotalAmount></Reward><Reward><Type>FBB</Type><TotalAmount>300</TotalAmount></Reward></RewardList></RewardInqResult></Transaction></GVPSResponse>`
	res := (&Adapter{}).PointsInquiry(context.Background(), env(&fakeDoer{resp: xml}), &vpos.PointsInquiryRequest{OrderID: "Q1", Currency: vpos.TRY,
		Card: vpos.Card{Number: "4282209027132016", ExpMonth: "05", ExpYear: "2030", CVV: "358"}})
	if !res.OK || len(res.Balances) != 2 || res.Balances[0].Name != "BNS" || res.Balances[0].AmountMinor != 12550 || res.TotalAmount != 12850 {
		t.Fatalf("beklenmeyen puan sonucu: %+v", res)
	}
}

func TestComplete3DPayValidatesHash(t *testing.T) {
	a := &Adapter{}
	cb := map[string]string{
		"clientid": "30691298", "oid": "ORD1", "authcode": "A1", "procreturncode": "00", "response": "Approved", "mdstatus": "1",
		"cavv": "cv", "eci": "02", "md": "mdval", "rnd": "rr", "hashparams": "clientid:oid:authcode:procreturncode:response:mdstatus:cavv:eci:md:rnd:",
		"secure3dsecuritylevel": "3D_PAY", "hostrefnum": "HR", "transid": "TID",
	}
	// doğru hash: hashparams sırasıyla değerler + storeKey
	concat := "30691298" + "ORD1" + "A1" + "00" + "Approved" + "1" + "cv" + "02" + "mdval" + "rr" + "12345678"
	cb["hash"] = strings.ToUpper(vpos.SHA512Hex(concat))
	req := &vpos.ThreeDSRequest{PaymentRequest: vpos.PaymentRequest{OrderID: "ORD1", Amount: 100, Currency: vpos.TRY, Installment: 1}}
	res := a.Complete3DS(context.Background(), env(&fakeDoer{}), req, cb, map[string]string{"model": "3D_PAY"})
	if !res.Approved() || res.RRN != "HR" {
		t.Fatalf("onay bekleniyordu: %+v", res)
	}
	cb["hash"] = "BOGUS"
	res = a.Complete3DS(context.Background(), env(&fakeDoer{}), req, cb, map[string]string{"model": "3D_PAY"})
	if res.ErrorKind != vpos.Err3DSFailed {
		t.Fatalf("hash reddi bekleniyordu: %+v", res)
	}
}
