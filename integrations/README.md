# E-ticaret eklentileri

| Klasör | Platform | Paket |
|---|---|---|
| [`woocommerce`](woocommerce) | WooCommerce 8+ | `payment-gateway-tr-woocommerce.zip` |
| [`opencart`](opencart) | OpenCart 4 | `pgw.ocmod.zip` |
| [`prestashop`](prestashop) | PrestaShop 8 | `payment-gateway-tr-prestashop.zip` |
| [`magento`](magento) | Magento 2.4 / Adobe Commerce | `payment-gateway-tr-magento2.zip` |

Hepsi aynı akışı izler: sipariş oluşturulur, müşteri barındırılan ödeme sayfasına yönlendirilir (kart verisi mağazaya
uğramaz), sonuç imzalı webhook ile ve müşteri döndüğünde sunucudan sunucuya sorgu ile siparişe işlenir. Tahsil edilen
tutar ve para birimi siparişle eşleşmezse sipariş ödendi işaretlenmez.

Paketleri üretmek için: `python tools/build-plugins.py` (çıktı: `apps/site/public/downloads/`).

Kurulum: https://paymentgateway.com.tr/docs/eklentiler
