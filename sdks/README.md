# Sunucu SDK'ları

PaymentGateway API için resmi istemciler. Hepsi bağımlılıksızdır ve aynı davranışı paylaşır:

- `Authorization: Bearer <API anahtarı>` ile kimlik doğrulama
- Her `POST` isteğine otomatik `Idempotency-Key`; ağ hatası, 429 ve 5xx yanıtlarında aynı anahtarla en fazla 2 yeniden deneme
- Durum kodu, `code` ve alan bazlı `details` taşıyan hata nesneleri
- Webhook imza doğrulaması (`X-Pgw-Signature: t=<unix>,v1=<hex>`, ±300 sn)

| Klasör | Dil | Test |
|---|---|---|
| [`node`](node) | Node.js 18+ / TypeScript | `npm test` |
| [`php`](php) | PHP 7.4+ | `php tests/run.php` |
| [`python`](python) | Python 3.8+ | `python -m unittest discover -s tests` |
| [`dotnet`](dotnet) | .NET Standard 2.0 / .NET 8 | `dotnet run --project tests/PaymentGateway.Tests` |

Tutarlar kuruş (en küçük birim) cinsindendir. Ayrıntılı kullanım: https://paymentgateway.com.tr/docs/sdk

Paketler henüz npm, Packagist, PyPI ve NuGet'te yayımlanmadı; klasörü projenize yerel paket olarak ekleyin.
