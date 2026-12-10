import type { Metadata } from "next";
import { Download, ShieldCheck, Webhook } from "lucide-react";
import Link from "next/link";
import { Callout, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "E-ticaret eklentileri", alternates: { canonical: "/docs/eklentiler" } };

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Entegrasyon"
        title="E-ticaret eklentileri"
        lead="Hazır eklentilerle kod yazmadan tahsilata başlayın: müşteri barındırılan ödeme sayfasına yönlendirilir, sonuç imzalı webhook ile mağazanıza bildirilir."
      />

      <div className="not-prose my-6 flex flex-col gap-3 rounded-md border border-line bg-surface p-5 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <div className="text-sm font-bold">WooCommerce eklentisi</div>
          <div className="text-sm text-muted">Sürüm 1.0.0 · WooCommerce 8.0+ · PHP 7.4+</div>
        </div>
        <a
          href="/downloads/payment-gateway-tr-woocommerce.zip"
          download
          className="inline-flex h-10 items-center justify-center gap-2 rounded-xl bg-brand px-4 text-sm font-bold text-white hover:opacity-90"
        >
          <Download className="h-4 w-4" /> Eklentiyi indir (.zip)
        </a>
      </div>

      <h2 id="ozellikler">Neler yapar?</h2>
      <ul>
        <li>Ödeme adımında müşteriyi barındırılan ödeme sayfasına yönlendirir; kart bilgisi mağaza sunucunuza hiç uğramaz.</li>
        <li>3D Secure ve taksit seçenekleri ödeme sayfasında otomatik gösterilir.</li>
        <li>İmzalı webhook ile sipariş durumunu otomatik günceller: ödendi, başarısız, iptal, iade.</li>
        <li>Test ve canlı mod için ayrı API anahtarları.</li>
      </ul>

      <h2 id="kurulum">Kurulum</h2>
      <ol>
        <li>Yukarıdaki zip dosyasını indirin.</li>
        <li>WordPress yönetim panelinde <strong>Eklentiler → Yeni Ekle → Eklenti Yükle</strong>'den zip'i seçip yükleyin, ardından etkinleştirin.</li>
        <li><strong>WooCommerce → Ayarlar → Ödemeler → PaymentGateway.com.tr</strong> sayfasını açın.</li>
        <li>Panelden <Link href="/docs/authentication">API anahtarınızı</Link> oluşturup girin (test ve/veya canlı).</li>
        <li>
          Panelde <strong>Geliştirici → Webhook&apos;lar</strong>&apos;da eklenti ayarlarında gösterilen adresi (<code>…/wc-api/WC_Gateway_PGW</code>) ekleyip <code>payment.*</code> olaylarını seçin;
          oluşturulan imza sırrını eklenti ayarlarına girin.
        </li>
        <li>Ödeme yöntemini etkinleştirip kaydedin.</li>
      </ol>

      <Callout kind="info" title="Kaynak kodu">
        <p>
          Eklenti açık kaynaklıdır ve okunabilir, tek dosyalık standart bir WooCommerce ödeme ağ geçididir (<code>WC_Payment_Gateway</code>). Özelleştirmek isterseniz zip içindeki
          <code> payment-gateway-tr.php</code> dosyasını inceleyebilirsiniz.
        </p>
      </Callout>

      <h2 id="guvenlik">Güvenlik</h2>
      <Table
        head={["Kontrol", "Nasıl"]}
        rows={[
          [<><ShieldCheck className="mr-1.5 inline h-4 w-4 text-ok" />Kart verisi</>, "Hiçbir zaman mağaza sunucusuna ulaşmaz; doğrudan ödeme sayfasında girilir."],
          [<><Webhook className="mr-1.5 inline h-4 w-4 text-ok" />Webhook imzası</>, <>HMAC-SHA256 ile doğrulanır, bkz. <Link href="/docs/webhooks#imza">imza doğrulama</Link>.</>],
        ]}
      />

      <h2 id="diger">Diğer platformlar</h2>
      <p>
        PrestaShop ve OpenCart eklentileri yol haritamızdadır. Kendi platformunuz için entegrasyon yazmak isterseniz{" "}
        <Link href="/docs/checkout">hazır ödeme sayfası</Link> veya <Link href="/docs/js-sdk">JS SDK</Link> dokümantasyonuyla başlayabilirsiniz; ikisi de aynı temel API&apos;yi kullanır.
      </p>
    </>
  );
}
