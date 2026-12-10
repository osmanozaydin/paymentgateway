package nestpay

import "paymentgateway/internal/vpos"

// NestPay kullanan bankalar. Canlı URL'ler referans kütüphanelerin (mewebstudio/pos) üretim yapılandırmasından alınmıştır.
// URL'si doğrulanamayan bankalar için API/Gate URL alanları panelde zorunlu tutulur (RequireURLs).
var banks = []Bank{
	{Code: "isbank", Name: "İş Bankası", IssuerKey: "isbank", PointField: "MAXIPUAN", Color: "#1c3d90",
		Live: Endpoints{"https://sanalpos.isbank.com.tr/fim/api", "https://sanalpos.isbank.com.tr/fim/est3Dgate"}},
	{Code: "akbank-nestpay", Name: "Akbank (NestPay)", IssuerKey: "akbank", Color: "#e30613",
		Notes: []string{"Yeni üye işyerleri için 'Akbank Sanal POS' (REST API) sağlayıcısını tercih edin."},
		Live:  Endpoints{"https://www.sanalakpos.com/fim/api", "https://www.sanalakpos.com/fim/est3Dgate"}},
	{Code: "halkbank", Name: "Halkbank", IssuerKey: "halkbank", PointField: "ODUL", Color: "#005baa",
		Live: Endpoints{"https://sanalpos.halkbank.com.tr/fim/api", "https://sanalpos.halkbank.com.tr/fim/est3dgate"}},
	{Code: "ziraat", Name: "Ziraat Bankası", IssuerKey: "ziraat", PointField: "KULLANPUAN", Color: "#e2001a",
		Live: Endpoints{"https://sanalpos2.ziraatbank.com.tr/fim/api", "https://sanalpos2.ziraatbank.com.tr/fim/est3Dgate"}},
	{Code: "teb", Name: "TEB", IssuerKey: "teb", PointField: "KULLANBONUS", Color: "#00a19a",
		Live: Endpoints{"https://sanalpos.teb.com.tr/fim/api", "https://sanalpos.teb.com.tr/fim/est3Dgate"}},
	{Code: "sekerbank", Name: "Şekerbank", IssuerKey: "sekerbank", PointField: "KULLANBONUS", Color: "#e2001a",
		Live: Endpoints{"https://sanalpos.sekerbank.com.tr/fim/api", "https://sanalpos.sekerbank.com.tr/fim/est3Dgate"}},
	{Code: "qnb-nestpay", Name: "QNB (NestPay)", IssuerKey: "qnb", Color: "#7a1f8a",
		Notes: []string{"QNB'nin NestPay (Asseco) altyapısındaki üye işyerleri içindir; PayFor tanımlı işyerleri 'QNB (Finansbank)' sağlayıcısını kullanmalıdır."},
		Live:  Endpoints{"https://www.fbwebpos.com/fim/api", "https://www.fbwebpos.com/fim/est3dgate"}},
	{Code: "anadolubank", Name: "Anadolubank", IssuerKey: "anadolubank", Color: "#0072bc",
		Notes: []string{"Canlı API ve 3D Gate URL'lerini bankanızdan aldığınız entegrasyon dokümanına göre girin."}},
	{Code: "ing", Name: "ING", IssuerKey: "ing", Color: "#ff6200",
		Notes: []string{"Canlı API ve 3D Gate URL'lerini bankanızdan aldığınız entegrasyon dokümanına göre girin."}},
	{Code: "turkiyefinans", Name: "Türkiye Finans", IssuerKey: "turkiyefinans", PointField: "KULLANPUAN", Color: "#00a94f",
		Notes: []string{"Canlı API ve 3D Gate URL'lerini bankanızdan aldığınız entegrasyon dokümanına göre girin."}},
	{Code: "nestpay-custom", Name: "Diğer NestPay Bankası", IssuerKey: "", Color: "#64748b",
		Notes: []string{"Listede olmayan NestPay (Asseco/EST) bankaları için: API ve 3D Gate URL'lerini kendiniz girin."}},
}

func init() {
	for _, b := range banks {
		vpos.Register(New(b))
	}
}
