# PaymentGateway

Türkiye'deki bankaların ve ödeme kuruluşlarının sanal POS'larını tek bir API arkasında birleştiren açık kaynak ödeme orkestrasyonu.

Kendi banka ve ödeme kuruluşu sözleşmelerinizi bağlarsınız; hangi kartın hangi POS'tan geçeceğine kurallarla karar verir, bir POS
yanıt vermediğinde ödemeyi diğerinden sürdürürsünüz. Yönetilen bulut sürümü [paymentgateway.com.tr](https://paymentgateway.com.tr)
adresindedir; bu depo aynı kodun tamamıdır.

- **Dokümantasyon:** https://paymentgateway.com.tr/docs
- **Kendi sunucunuza kurulum:** https://paymentgateway.com.tr/docs/self-hosting
- **Lisans:** Apache 2.0

## Neler var?

| | |
|---|---|
| **Tek API** | Satış, 3D Secure, ön provizyon ve kapama, iptal, kısmi/tam iade, işlem sorgu, puan kullanımı. Tutarlar kuruş, yanıtlar aynı biçim. |
| **Yönlendirme** | Öncelikli kurallar: kartın bankası, en düşük komisyon, son 24 saatin onay oranı, ağırlıklı dağıtım. BIN çözümleme ve komisyon tabloları. |
| **Failover** | Bağlantı hatasında sıradaki POS denenir. Banka yanıtı belirsizse geçilmez; işlem önce sorgulanır, çifte çekim yapılmaz. |
| **Risk kuralları** | BIN, IP/CIDR, e-posta, kart kaynağı ve tutara göre engelleme ya da 3D zorunluluğu; kart, IP ve e-posta başına hız sınırı. |
| **Kart kasası** | AES-256-GCM ile şifreli kart saklama, kayıtlı kartla tekrarlayan tahsilat. |
| **Ödeme sayfası** | Barındırılan ödeme sayfası, ödeme linkleri, gömülebilir kart formu (JS SDK), WooCommerce eklentisi. |
| **Mutabakat** | Sonucu belirsiz işlemler arka planda bankada sorgulanıp kapatılır. HMAC imzalı webhook'lar, yeniden deneme. |
| **Panel** | Üye işyeri paneli ve yönetim paneli; ekip, roller, TOTP ile iki adımlı doğrulama, denetim kaydı. |

### Sağlayıcılar

**Bankalar:** Akbank, Anadolubank, DenizBank, Enpara, Garanti BBVA, Halkbank, ING, İş Bankası, QNB, Şekerbank, TEB, Vakıfbank,
Yapı Kredi, Ziraat Bankası ve NestPay / PayFlex altyapısını kullanan diğer bankalar.
**Katılım bankaları:** Albaraka Türk, Kuveyt Türk, Türkiye Finans, Vakıf Katılım, Ziraat Katılım.
**Ödeme kuruluşları:** iyzico, Moka United, Param, Paratika, PayTR, Paynet, Tosla.

Her sağlayıcının desteklediği işlemler [sağlayıcı matrisinde](https://paymentgateway.com.tr/docs/providers) listelenir.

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
integrations/woocommerce   WooCommerce eklentisi
docs/ARCHITECTURE.md       Mimari notları
```

## Katkı ve güvenlik

Yeni bir banka veya ödeme kuruluşu eklemek, hata bildirmek ya da kod göndermek için [CONTRIBUTING.md](CONTRIBUTING.md).
Güvenlik açıklarını herkese açık issue olarak değil, [SECURITY.md](SECURITY.md)'de anlatılan yolla bildirin.

## Lisans

[Apache License 2.0](LICENSE). Banka ve ödeme kuruluşu adları ve markaları sahiplerine aittir; bu proje onlarla bağlantılı değildir.
