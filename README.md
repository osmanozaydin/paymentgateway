# PaymentGateway

Türkiye'deki bankaların ve ödeme kuruluşlarının sanal POS'larını tek bir API arkasında birleştiren açık kaynak ödeme orkestrasyonu.

Kendi banka ve ödeme kuruluşu sözleşmelerinizi bağlarsınız; hangi kartın hangi POS'tan geçeceğine kurallarla karar verir, bir POS
yanıt vermediğinde ödemeyi diğerinden sürdürürsünüz. Yönetilen bulut sürümü [paymentgateway.com.tr](https://paymentgateway.com.tr)
adresindedir; bu depo aynı kodun tamamıdır.

- **Dokümantasyon:** https://paymentgateway.com.tr/docs
- **API şeması (OpenAPI 3.1):** https://paymentgateway.com.tr/openapi.yaml
- **Kendi sunucunuza kurulum:** https://paymentgateway.com.tr/docs/self-hosting
- **Lisans:** Apache 2.0

## Neler var?

### Ödeme

| | |
|---|---|
| **Tek API** | Satış, 3D Secure, ön provizyon ve kapama, iptal, kısmi/tam iade, işlem sorgu. Tutarlar kuruş, tüm sağlayıcılarda yanıtlar aynı biçim. |
| **Taksit ve puan** | 1–12 taksit; Garanti, İş Bankası, QNB, Vakıfbank gibi bankalarda puan sorgulama ve puanla ödeme. |
| **Sigorta tahsilatı** | Kartın ilk 8 / son 4 hanesi ve kart sahibinin kimlik numarasıyla tahsilat (Vakıfbank). |
| **Google Pay ve Apple Pay** | Stripe ya da Adyen hesabı bağlandığında ödeme sayfasında ve API'de (`wallet`). |
| **Ödeme sayfası** | Barındırılan ödeme sayfası, ödeme linkleri, gömülebilir kart formu (JS SDK). Kart bilgisi sunucunuza uğramaz. |
| **Kart kasası** | AES-256-GCM ile şifreli kart saklama; kayıtlı kartla tek tıkla ödeme. |
| **Tekrarlayan ödeme** | Günlük/haftalık/aylık/yıllık planlar; kayıtlı karttan 3D'siz tahsilat, başarısız tahsilatta ayarlanabilir yeniden deneme, duraklatma ve iptal. |

### Yönlendirme ve dayanıklılık

| | |
|---|---|
| **Yönlendirme** | Öncelikli kurallar: kartın bankası, en düşük komisyon, son 24 saatin onay oranı, ağırlıklı dağıtım. BIN çözümleme, komisyon tabloları ve kuralları ödeme yapmadan deneyen simülatör. |
| **Failover** | Bağlantı hatasında sıradaki POS denenir. Banka yanıtı belirsizse geçilmez; işlem önce sorgulanır, çifte çekim yapılmaz. |
| **Akıllı yeniden deneme** | POS kaynaklı geçici redde (kart bankasına ulaşılamadı, sistem hatası…) ödeme bir kez başka POS'ta denenir. Kart kaynaklı redler kart ağı kuralları gereği tekrarlanmaz. |
| **Mutabakat** | Sonucu belirsiz işlemler arka planda bankada sorgulanıp kapatılır. |
| **Risk kuralları** | BIN, IP/CIDR, e-posta, kart kaynağı ve tutara göre engelleme ya da 3D zorunluluğu; kart, IP ve e-posta başına hız sınırı. |

### Entegrasyon

| | |
|---|---|
| **OpenAPI 3.1** | Tüm API [`openapi.yaml`](apps/site/public/openapi.yaml) dosyasında tanımlı ([canlı](https://paymentgateway.com.tr/openapi.yaml)); Postman'e aktarılabilir, istediğiniz dilde istemci üretilebilir. |
| **SDK'lar** | Node.js / TypeScript, PHP, Python ve .NET istemcileri ([`sdks/`](sdks)); bağımlılıksız, yeniden deneme ve webhook imza doğrulaması dahil. |
| **E-ticaret eklentileri** | WooCommerce, OpenCart 4, PrestaShop 8 ve Magento 2 ([`integrations/`](integrations)). |
| **Webhook'lar** | HMAC-SHA256 imzalı ödeme ve tekrarlayan ödeme olayları; teslim edilemeyen olaylar 24 saate kadar artan aralıklarla yeniden gönderilir. |
| **Yapay zekâ asistanları** | Doküman ve sağlayıcı kataloğu MCP sunucusu üzerinden Claude, Cursor ve VS Code'a açılır ([MCP](https://paymentgateway.com.tr/docs/mcp)). |

### İşletim

| | |
|---|---|
| **Üye işyeri paneli** | Ödemeler, iade ve iptal, POS hesapları, yönlendirme ve risk kuralları, kayıtlı kartlar, ödeme linkleri, API anahtarları, webhook'lar. |
| **Raporlar** | Ciro, başarı oranı, komisyon ve net tutar; banka, kart türü ve taksit dağılımları; CSV dışa aktarım. |
| **Ekip ve güvenlik** | Roller, TOTP ile iki adımlı doğrulama, denetim kaydı, OpenID Connect kimlik sunucusu. |
| **Yönetim paneli** | Üye işyerleri, sağlayıcı sağlığı ve cevap süreleri, sistem durumu; işletimsel e-posta bildirimleri. |

## Hızlı örnek

```sh
curl https://api.paymentgateway.com.tr/v1/checkout/sessions \
  -H "Authorization: Bearer pgw_test_..." \
  -H "Content-Type: application/json" \
  -d '{"amount": 125000, "currency": "TRY", "merchantOrderId": "1042", "returnUrl": "https://magaza.example/sonuc"}'
```

Yanıttaki `url` adresine müşteriyi yönlendirin; sonuç webhook ile gelir. Kart verisini kendiniz toplamak isterseniz
[`POST /v1/payments`](https://paymentgateway.com.tr/docs/payments) kullanın.

### Entegre kurumlar

Toplam **41 sağlayıcı** entegredir. Tablolardaki işlemler: tek çekim/taksitli satış, 3D Secure, ön provizyon ve kapama, iptal, iade, işlem sorgulama; bazı bankalarda puanla ödeme ve sigorta tahsilatı.

#### Bankalar (23)

| Kurum | Kod | Taksit | İşlemler |
|---|---|---|---|
| Akbank | `akbank` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Akbank (NestPay) | `akbank-nestpay` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Anadolubank | `anadolubank` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| DenizBank | `denizbank` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Diğer NestPay Bankası | `nestpay-custom` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Diğer PayFlex Bankası | `payflex-custom` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Enpara | `enpara` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Garanti BBVA | `garanti` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |
| Halkbank | `halkbank` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |
| ING | `ing` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| QNB (Finansbank) | `qnb` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |
| QNB (NestPay) | `qnb-nestpay` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| TEB | `teb` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |
| Türkiye Finans | `turkiyefinans` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |
| Vakıfbank | `vakifbank` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |
| Vakıfbank (Ortak Ödeme) | `vakifbank-ortak` | 1–12 | 3D, İptal, İade, Sorgu |
| Vakıfbank (Sigorta: ilk 8 / son 4) | `vakifbank-sigorta` | 1–12 | İptal, İade, Sorgu, Sigorta |
| Yapı Kredi | `yapikredi` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Ziraat Bankası | `ziraat` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |
| Ziraat Bankası (PayFlex) | `ziraat-payflex` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Ziraat Katılım | `ziraatkatilim` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| İş Bankası | `isbank` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |
| Şekerbank | `sekerbank` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Puan |

#### Katılım bankaları (3)

| Kurum | Kod | Taksit | İşlemler |
|---|---|---|---|
| Albaraka Türk | `albaraka` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Kuveyt Türk | `kuveytturk` | 1–12 | Satış, 3D, İptal, İade, Sorgu |
| Vakıf Katılım | `vakifkatilim` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |

#### Ödeme kuruluşları (13)

| Kurum | Kod | Taksit | İşlemler |
|---|---|---|---|
| HalkÖde | `halkode` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Lidio | `lidio` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Moka United | `moka` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Param | `param` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Paratika | `paratika` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| PayTR | `paytr` | 1–12 | Satış, 3D, İptal, İade, Sorgu |
| Paynet | `paynet` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Tami | `tami` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Tosla | `tosla` | 1–12 | Satış, 3D, Kapama, İptal, İade, Sorgu |
| VakıfPayS | `vakifpays` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| ZiraatPay | `ziraatpay` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| iyzico | `iyzico` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu |
| Ödeal | `odeal` | 1–12 | Satış, 3D, İptal, İade, Sorgu |

#### Uluslararası (2)

| Kurum | Kod | Taksit | İşlemler |
|---|---|---|---|
| Adyen | `adyen` | 1–12 | Satış, 3D, Ön prov., Kapama, İptal, İade, Google Pay / Apple Pay |
| Stripe | `stripe` | Tek çekim | Satış, 3D, Ön prov., Kapama, İptal, İade, Sorgu, Google Pay / Apple Pay |

Google Pay ve Apple Pay ayrı bir sağlayıcı değildir; Stripe ya da Adyen hesabı bağlandığında barındırılan ödeme sayfasında ve API'de (`wallet`) sunulur. Bkz. [Google Pay ve Apple Pay](https://paymentgateway.com.tr/docs/cuzdan).

Güncel liste ve ayrıntılı işlem desteği [sağlayıcı matrisinde](https://paymentgateway.com.tr/docs/providers) listelenir.

## Hızlı kurulum

Linux, Docker 24+ ve bir alan adı yeterli:

```sh
git clone https://github.com/osmanozaydin/paymentgateway.git
cd paymentgateway/deploy/selfhost
./setup.sh                 # .env'yi rastgele sırlarla oluşturur
docker compose up -d --build
```

`sso.`, `api.`, `pay.`, `panel.` ve `admin.` alt alanlarının DNS kaydı sunucuyu göstermelidir; TLS sertifikaları Caddy tarafından
otomatik alınır. Ayrıntılar, yedekleme ve güncelleme için [kurulum rehberine](https://paymentgateway.com.tr/docs/self-hosting) bakın.

## Geliştirme

Gereksinimler: Go 1.26+, Node.js 22+.

```sh
npm install
cp .env.local.example .env.local      # boş sırları doldurun
npm run db:start                      # PGlite ile yerel PostgreSQL (54329/54330), Docker gerekmez

# ayrı terminallerde:
cd backend && go build -o ../.tools/pgw-sso ./cmd/sso && go build -o ../.tools/pgw-api ./cmd/api && cd ..
node tools/with-env.mjs --db sso .tools/pgw-sso     # :8081
node tools/with-env.mjs --db api .tools/pgw-api     # :8080
node tools/with-env.mjs npm run dev:console         # :3000 panel
node tools/with-env.mjs npm run dev:site            # :3001 site ve dokümantasyon
```

Testler:

```sh
cd backend
go test ./internal/vpos/...           # bağlayıcılar (ağ erişimi gerekmez)
PGW_TEST_DB=postgres://... go test -p 1 ./...   # uçtan uca testler dahil
```

## Depo yapısı

```
backend/cmd/api            Ödeme API'si, ödeme sayfası, işçiler
backend/cmd/sso            OpenID Connect kimlik sunucusu
backend/internal/vpos      Sağlayıcı sözleşmesi ve bağlayıcılar (providers/<ad>)
backend/internal/api       Modüller: payments, routing, risk, accounts, cards, webhooks, ...
apps/console               Üye işyeri ve yönetim paneli (Next.js)
apps/site                  Tanıtım sitesi ve dokümantasyon (Next.js)
deploy/selfhost            Docker Compose + Caddy kurulumu
integrations/              WooCommerce, OpenCart, PrestaShop, Magento eklentileri
sdks/                      Node.js, PHP, Python, .NET istemcileri
docs/ARCHITECTURE.md       Mimari notları
```

## Katkı ve güvenlik

Yeni bir banka veya ödeme kuruluşu eklemek, hata bildirmek ya da kod göndermek için [CONTRIBUTING.md](CONTRIBUTING.md).
Güvenlik açıklarını herkese açık issue olarak değil, [SECURITY.md](SECURITY.md)'de anlatılan yolla bildirin.

## Lisans

[Apache License 2.0](LICENSE). Banka ve ödeme kuruluşu adları ve markaları sahiplerine aittir; bu proje onlarla bağlantılı değildir.
