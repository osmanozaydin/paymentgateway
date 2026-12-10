# PaymentGateway — Mimari

Türkiye'deki tüm banka ve ödeme kuruluşlarına **tek entegrasyonla** bağlanan ödeme orkestrasyon platformu.

## Servisler

| Servis | Alan adı | Teknoloji | Görev |
|---|---|---|---|
| `sso` | sso.paymentgateway.com.tr | Go | Kullanıcılar, roller, oturumlar, MFA, OpenID Connect (OIDC) sağlayıcısı |
| `api` | api.paymentgateway.com.tr, pay.paymentgateway.com.tr | Go | Ödeme API'si, yönlendirme, komisyon, hosted ödeme sayfası, webhook, yönetim API'leri |
| `console` | panel. / admin.paymentgateway.com.tr | Next.js | Müşteri paneli + Admin paneli (aynı kod tabanı, rol tabanlı) |
| `site` | paymentgateway.com.tr | Next.js | Tanıtım sitesi + Geliştirici dokümanı |
| PostgreSQL | — | 16 | `pgw_sso` ve `pgw_api` ayrı veritabanları |

Servisler arası tek bağ **OIDC/JWT**: panel kullanıcısı SSO'dan token alır, API bu token'ı SSO'nun JWKS'i ile doğrular.
Üye işyeri sistemleri ise API'yi **API anahtarı** ile çağırır.

## Dizin yapısı

```
backend/                       Go modülü (tek go.mod, çoklu binary)
  cmd/api, cmd/sso             Composition root: yapılandırma → bağımlılıklar → modüller → sunucu
  pkg/                         İş bilgisi içermeyen, yeniden kullanılabilir "framework" katmanı
    kernel/                    Module arayüzü, yaşam döngüsü (migrasyon → init → route → worker → graceful shutdown)
    httpx/                     Router, middleware zinciri, JSON/hata yardımcıları, doğrulama
    dbx/                       pgx havuzu, transaction yardımcısı, gömülü migrasyon çalıştırıcı
    cryptox/                   AES-GCM sır kutusu, argon2id, HMAC, TOTP, güvenli rastgele
    config/                    Ortam değişkeni yapılandırması
  internal/
    vpos/                      Banka/ödeme kuruluşu bağlantı çerçevesi (DB'den bağımsız)
      providers/<aile>/        Her protokol ailesi ayrı paket, init() ile kendini kaydeder
      providers/all/           Tüm sağlayıcıları içe aktarır (blank import)
    api/<modül>/               model → repository → service → handler (her modül aynı kalıp)
      migrations/              Modülün sıralı SQL migrasyonları (go:embed)
    sso/<modül>/
apps/console, apps/site        Next.js (App Router) + Tailwind
deploy/                        Dockerfile'lar; deploy/selfhost: kendi sunucunuz için Docker Compose + Caddy
tools/pg.mjs                   Yerel geliştirme veritabanları (PGlite)
docs/                          Mimari ve geliştirici kılavuzları
```

## Katman kuralları

1. **Bağımlılık yönü tek yönlü**: `handler → service → repository`. Handler iş kuralı içermez; repository iş kuralı içermez.
2. Modüller birbirinin **iç paketlerini** import etmez; yalnızca dışa açtıkları küçük arayüzleri kullanır.
3. `pkg/` hiçbir zaman `internal/`'ı import etmez. `internal/vpos` hiçbir zaman DB'ye dokunmaz.
4. Bağımlılıklar **constructor injection** ile `cmd/*/main.go` içinde bağlanır (gizli global yok).
5. Her modül `kernel.Module` arayüzünü uygular: `Name()`, `Migrations()`, `Routes(r)`, `Workers()`.
6. Kart verisi (PAN/CVV/son kullanma) **asla loglanmaz, asla saklanmaz**. `vpos.Card` `slog.LogValuer` ile maskelenir.
7. Üye işyeri kimlik bilgileri AES-256-GCM ile şifreli saklanır (anahtar: `PGW_MASTER_KEY`, sürümlü).

## vpos çerçevesi (eklenti modeli)

Bir banka/ödeme kuruluşu = bir **Provider**. Provider yalnızca desteklediği işlemlerin arayüzünü uygular
(interface segregation): `Seller`, `ThreeDSer`, `PostAuthorizer`, `Canceller`, `Refunder`, `Searcher`, `PointsInquirer`.
Yetenek listesi (`Definition.Capabilities`) ile uygulanan arayüzler bir birim testle tutarlılık için doğrulanır.

Yeni sağlayıcı eklemek: `internal/vpos/providers/<aile>/` altında paket oluşturup `init()` içinde kaydedin,
`providers/all/all.go`'ya blank import ekleyin; `all_test.go` yetenek/arayüz tutarlılığını doğrular.

## Ödeme akışı (özet)

```
POST /v1/payments ─▶ doğrulama ─▶ (canlı mod) abonelik günlük sınırı ─▶ BIN çözümleme ─▶ yönlendirme motoru ─▶ aday POS listesi (maliyet/öncelik/ağırlık)
     ─▶ sağlayıcı çağrısı ─▶ (teknik hata ise sıradaki adaya failover) ─▶ kayıt + webhook kuyruğu
3D: begin3ds ─▶ banka ACS ─▶ POST /v1/3ds/callback/{payment} ─▶ complete3ds ─▶ merchant return_url
```

## Abonelik paketleri (`internal/api/billing`)

- Paketler `plans` tablosunda; yönetim panelinden (Abonelik Paketleri) fiyat, günlük canlı işlem sınırı (boş = sınırsız), görünürlük ve varsayılan paket yönetilir.
- Aboneliği olmayan üye işyeri varsayılan pakettedir. Paket değişikliği panelde sözleşme onayıyla yapılır; onaylanan metin, IP, kullanıcı ve SHA-256 özetiyle `subscription_changes` tablosunda saklanır.
- Sözleşme metni `billing/agreement.go` içinde tek kaynaktır; değiştirildiğinde `AgreementVersion` artırılmalıdır. Sağlayıcı şirket bilgileri `COMPANY_*` ortam değişkenlerinden gelir.
- Sınır yalnızca canlı modda, Türkiye saatine göre günlük uygulanır; aşımda `429 daily_limit_exceeded`.

## Yüksek hacim tasarım kararları

- Go + `net/http` + pgxpool; sıcak yolda (BIN, yönlendirme, komisyon, sağlayıcı yapılandırması) **bellek içi önbellek** (TTL + yazma anında geçersiz kılma).
- BIN veritabanı başlangıçta belleğe yüklenir (prefix haritası) — sorgu başına DB yok.
- Idempotency-Key ile tekrar gönderimler güvenli; kayıtlar benzersiz indeksle korunur.
- Webhook'lar Postgres tabanlı kuyruk (`FOR UPDATE SKIP LOCKED`) ile, üstel geri çekilmeyle, ayrı worker goroutine'lerinde.
- Sağlayıcı çağrıları paylaşılan `http.Transport` (bağlantı havuzu, HTTP/2, zaman aşımları) üzerinden; sağlayıcı başına devre kesici.
