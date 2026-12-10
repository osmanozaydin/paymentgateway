// Package boa, BOA altyapısını kullanan katılım bankalarının (Kuveyt Türk, Vakıf Katılım) bağdaştırıcılarıdır.
//
// Ortak imza: HashData = base64(SHA1(MerchantId + MerchantOrderId + Amount + OkUrl + FailUrl + UserName + base64(SHA1(Şifre)))).
// Olmayan alanlar boş metin olarak katılır. Tutarlar kuruş (tamsayı), para birimi "0949" biçimindedir.
package boa

import (
	"strings"

	"paymentgateway/internal/vpos"
)

const apiVersion = "TDV2.0.0"

// HashedPassword base64(SHA1(şifre)).
func HashedPassword(pw string) string { return vpos.SHA1B64(pw) }

// HashData BOA istek imzası.
func HashData(merchantID, orderID, amount, okURL, failURL, userName, password string) string {
	return vpos.SHA1B64(merchantID + orderID + amount + okURL + failURL + userName + HashedPassword(password))
}

var currencyCodes = map[vpos.Currency]string{vpos.TRY: "0949", vpos.USD: "0840", vpos.EUR: "0978", vpos.GBP: "0826"}

func installment(n int) string {
	if n > 1 {
		return vpos.MinorStr(int64(n))
	}
	return "0"
}

// cardType BIN markasından (yoksa numara önekinden) BOA kart tipi.
func cardType(c vpos.Card, brand string) string {
	switch strings.ToLower(brand) {
	case "visa":
		return "Visa"
	case "mastercard", "master":
		return "MasterCard"
	case "troy":
		return "Troy"
	}
	switch {
	case strings.HasPrefix(c.Number, "4"):
		return "Visa"
	case strings.HasPrefix(c.Number, "5"), strings.HasPrefix(c.Number, "2"):
		return "MasterCard"
	case strings.HasPrefix(c.Number, "9"):
		return "Troy"
	}
	return "Visa"
}

func holder(c vpos.Card) string {
	h := strings.TrimSpace(vpos.ASCIIFold(c.Holder))
	if h == "" {
		return "KART SAHIBI"
	}
	return h
}

func nz(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// looksLikeHTML 3D başlatma yanıtının banka ACS formu olup olmadığını söyler.
func looksLikeHTML(body string) bool {
	b := strings.ToLower(body)
	return strings.Contains(b, "<form") || strings.Contains(b, "<html")
}

// mapCode BOA yanıt kodunu sonuca çevirir: "00" onay; iki haneli sayısal kodlar banka reddi; diğerleri (HashDataError,
// MetaDataNotFound ...) üye işyeri yapılandırması / istek hatası sayılır.
func mapCode(code, msg string, r vpos.TxResult) *vpos.TxResult {
	if code == "00" {
		return vpos.Approved(r)
	}
	if msg == "" {
		msg = "İşlem reddedildi"
	}
	if len(code) <= 3 && vpos.DigitsOnly(code) == code && code != "" {
		return vpos.Declined(msg, code, r)
	}
	return vpos.Failure(vpos.ErrConfig, msg, nz(code, "BOA_ERROR"), r)
}

const xmlDecl = `<?xml version="1.0" encoding="ISO-8859-1"?>`
