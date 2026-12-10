# Katkı rehberi

Katkılarınız için teşekkürler. Bu belge hata bildirimini, kod gönderimini ve yeni bir banka ya da ödeme kuruluşu eklemeyi anlatır.

## Hata bildirimi

Issue açarken şunları ekleyin:

- Sürüm (etiket ya da commit) ve kurulum biçimi (self-hosted / bulut)
- Sağlayıcı kodu (`garanti`, `iyzico` …) ve ortam (`test` / `live`)
- Beklenen ve gerçekleşen davranış
- Sağlayıcının istek/yanıt örneği. **Kart numarası, CVV, POS şifresi, API anahtarı ve müşteri bilgilerini mutlaka maskeleyin.**

Güvenlik açıklarını issue olarak açmayın; [SECURITY.md](SECURITY.md).

## Kod gönderimi

1. Depoyu fork'layın, `main`'den bir dal açın.
2. Değişikliği küçük ve tek amaçlı tutun. Davranış değişiyorsa test ekleyin.
3. Göndermeden önce:
   ```sh
   cd backend && gofmt -l . && go vet ./... && go test ./internal/vpos/... ./internal/api/routing ./internal/api/risk
   npm run typecheck
   ```
   Veritabanına dokunan değişikliklerde uçtan uca testleri de çalıştırın (`PGW_TEST_DB` ile, bkz. README).
4. Pull request açıklamasında neyi neden değiştirdiğinizi ve nasıl test ettiğinizi yazın.

Kod ve yorumlar Türkçedir; tanımlayıcılar (değişken, fonksiyon adları) İngilizcedir.

### Kurallar

- Kart numarası, CVV ve POS sırları **hiçbir koşulda** loglanmaz, hata mesajına yazılmaz, veritabanına düz metin girmez.
- Veritabanı değişiklikleri modülün `migrations/` klasörüne yeni, sıralı bir dosya olarak eklenir. Yayımlanmış bir migration dosyası değiştirilmez.
- Bir sağlayıcıdan gelen yanıt belirsizse (zaman aşımı, ayrıştırılamayan gövde) sonuç `Ambiguous` döndürülür; tahmin yürütülmez.

## Yeni bir banka ya da ödeme kuruluşu eklemek

Her sağlayıcı `backend/internal/vpos/providers/<kod>/` altında tek bir Go paketidir ve veritabanından, HTTP sunucusundan habersizdir.

### 1. Önce mevcut bir aileye uyuyor mu bakın

Türkiye'deki bankaların çoğu birkaç ortak altyapıdan birini kullanır. Bankanız bunlardan birini kullanıyorsa yeni paket yazmak yerine
mevcut ailenin altına bir tanım eklemek yeterlidir:

| Aile | Paket | Örnek bankalar |
|---|---|---|
| NestPay (EST) | `providers/nestpay` | İş Bankası, Halkbank, TEB, Şekerbank, Anadolubank, ING, Ziraat, Türkiye Finans |
| GVP | `providers/garanti` | Garanti BBVA |
| PosNet | `providers/posnet` | Yapı Kredi |
| PayFor | `providers/payfor` | QNB, Enpara |
| InterVPOS | `providers/intervpos` | DenizBank |
| PayFlex | `providers/payflex`, `providers/vakifbank` | Vakıfbank, Ziraat |
| BOA | `providers/boa` | Kuveyt Türk, Vakıf Katılım |

Akbank ve Albaraka kendi API'leri için ayrı paketlere sahiptir (`providers/akbank`, `providers/albaraka`).

### 2. Paketi yazın

```go
package ornekpsp

type Adapter struct{}

func init() { vpos.Register(&Adapter{}) }

func (a *Adapter) Definition() vpos.Definition {
	return vpos.Definition{
		Code: "ornekpsp", Name: "Örnek PSP", Group: vpos.GroupPSP, Family: "ornekpsp",
		CredentialFields: []vpos.CredentialField{ /* panelde istenecek alanlar */ },
		Capabilities:     []vpos.Capability{vpos.CapSale, vpos.CapSale3D, vpos.CapCancel, vpos.CapRefund, vpos.CapSearch},
		Currencies:       []vpos.Currency{vpos.TRY},
		MaxInstallment:   12,
		DocsURL:          "https://...",
	}
}
```

Ardından `Capabilities` içinde bildirdiğiniz her işlem için ilgili arayüzü uygulayın (`types.go`):

| Yetenek | Arayüz |
|---|---|
| `sale`, `preauth` | `Seller` |
| `sale3d`, `preauth3d` | `ThreeDSer` (`Begin3DS` / `Complete3DS`) |
| `postauth` | `PostAuthorizer` |
| `cancel` | `Canceller` |
| `refund` | `Refunder` |
| `search` | `Searcher` |
| `pointsInquiry` | `PointsInquirer` |

3D dönüşünü sağlayıcı kendisi tahsil ediyorsa (3D Pay modeli) `AsyncConfirmer` uygulayın. Sonuçları `vpos.Approved`, `vpos.Declined`,
`vpos.Failure` yardımcılarıyla üretin; hata türleri (`ErrConfig`, `ErrInvalidRequest`, `Err3DSFailed` …) yönlendirme motorunun failover
kararını belirler: yalnızca teknik hatalarda sıradaki POS'a geçilir.

`Complete3DS` içinde dönüş formundaki alanlara güvenmeyin: imzayı/hash'i doğrulayın, mümkünse sonucu sağlayıcıdan sunucudan sunucuya
sorgulayın ve tutarın eşleştiğini kontrol edin.

### 3. Kaydedin ve test edin

- `providers/all/all.go` dosyasına boş içe aktarma ekleyin.
- `providers/testkit` sahte HTTP istemcisiyle en az şunları test edin: imza/hash hesaplama, onay, red, yapılandırma hatası, belirsiz yanıt,
  3D akışı (sahte imza ve sipariş uyuşmazlığı dahil), sorgu durumları ve iade/iptal istek gövdeleri.
- `go test ./internal/vpos/...` bildirilen yeteneklerle uygulanan arayüzlerin tutarlı olduğunu da denetler.

Sağlayıcı ağına bağlanan testler yazmayın; testler internetsiz çalışmalıdır.

## Lisans

Gönderdiğiniz katkılar depo ile aynı lisans altında, [Apache 2.0](LICENSE) ile yayımlanır.
