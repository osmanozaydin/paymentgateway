# Güvenlik politikası

## Açık bildirimi

Güvenlik açıklarını **herkese açık issue olarak açmayın.** GitHub'ın özel bildirim kanalını kullanın:
depo sayfasında **Security → Report a vulnerability**.

Bildiriminize şunları ekleyin:

- Etkilenen bileşen (api, sso, console, belirli bir sağlayıcı bağlayıcısı) ve sürüm
- Açığı yeniden üretme adımları
- Olası etki (kart verisine erişim, yetki yükseltme, ödeme tutarını değiştirme …)

İlk yanıtı 3 iş günü içinde vermeyi hedefliyoruz. Düzeltme yayımlanana kadar ayrıntıları paylaşmamanızı rica ediyoruz; düzeltme
notlarında, isterseniz adınızla teşekkür ederiz.

## Kapsam

Kapsamda:

- Kimlik doğrulama ve yetkilendirme (API anahtarları, OIDC, roller, iki adımlı doğrulama)
- Kart verisinin, POS kimlik bilgilerinin veya şifreleme anahtarlarının sızması
- 3D Secure dönüşünde imza/tutar doğrulamasının atlatılması
- Webhook imzası, ödeme sayfası ve ödeme linklerindeki açıklar
- Kiracılar (üye işyerleri) arası veri erişimi

Kapsam dışı:

- Bankaların ve ödeme kuruluşlarının kendi sistemlerindeki açıklar (ilgili kuruma bildirin)
- Self-hosted kurulumlarda işletenin yapılandırma hataları (açık veritabanı portu, zayıf `.env` sırları vb.)
- Hizmet engelleme (DoS) ve sosyal mühendislik

## Desteklenen sürümler

Güvenlik düzeltmeleri en son yayımlanan sürüm için çıkarılır. Self-hosted kurulumlarınızı güncel tutun.
