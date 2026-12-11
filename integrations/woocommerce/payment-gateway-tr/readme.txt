=== PaymentGateway.com.tr için WooCommerce ===
Contributors: paymentgatewaycomtr
Tags: woocommerce, payments, odeme, sanal pos, 3d secure
Requires at least: 6.0
Tested up to: 6.6
Requires PHP: 7.4
WC requires at least: 8.0
WC tested up to: 9.0
Stable tag: 1.1.0
License: GPLv2 or later

WooCommerce mağazanızda PaymentGateway.com.tr barındırılan ödeme sayfası ile kart tahsilatı alın.

== Açıklama ==

Bu eklenti, ödeme adımında müşterinizi PaymentGateway.com.tr'nin güvenli, barındırılan ödeme sayfasına yönlendirir.
Kart numarası ve CVV mağaza sunucunuza hiç uğramaz; bu da PCI DSS kapsamınızı önemli ölçüde küçültür. Ödeme sonucu,
imzalı bir webhook ile anında mağazanıza bildirilir ve sipariş durumu otomatik güncellenir.

= Özellikler =

* Barındırılan ödeme sayfasına yönlendirme (3D Secure dahil)
* Test ve canlı mod ayrı API anahtarlarıyla
* İmzalı webhook ile otomatik sipariş durumu güncelleme (ödendi / başarısız / iptal / iade)
* Taksit seçenekleri ödeme sayfasında otomatik gösterilir

== Kurulum ==

1. Bu klasörü zip olarak `wp-content/plugins/` altına yükleyin ya da WordPress yönetim panelinden **Eklentiler → Yeni Ekle → Eklenti Yükle** ile zip dosyasını seçin.
2. Eklentiyi etkinleştirin.
3. **WooCommerce → Ayarlar → Ödemeler → PaymentGateway.com.tr** sayfasını açın.
4. [panel.paymentgateway.com.tr](https://panel.paymentgateway.com.tr) hesabınızdan **Geliştirici → API Anahtarları** altında test ve/veya canlı anahtarınızı oluşturup buraya girin.
5. **Geliştirici → Webhook'lar**'da ayarlar sayfasında gösterilen adresi (`.../wc-api/WC_Gateway_PGW`) ekleyip oluşturulan imza sırrını eklenti ayarlarına girin.
6. Ödeme yöntemini etkinleştirin ve kaydedin.

== Sıkça Sorulan Sorular ==

= Kart bilgisi mağazamda saklanıyor mu? =

Hayır. Kart bilgisi hiçbir zaman WordPress/WooCommerce sunucunuza ulaşmaz; müşteri doğrudan PaymentGateway'in ödeme sayfasında kart bilgisini girer.

= Test modunda gerçek para çekiliyor mu? =

Hayır, test modunda hiçbir gerçek tahsilat yapılmaz.

== Değişiklik Günlüğü ==

= 1.0.0 =
İlk sürüm.
