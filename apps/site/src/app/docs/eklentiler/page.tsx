import type { Metadata } from "next";
import { Download, ShieldCheck, Webhook } from "lucide-react";
import Link from "next/link";
import { Callout, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "E-ticaret eklentileri", alternates: { canonical: "/docs/eklentiler" } };

const plugins = [
  { id: "woocommerce", name: "WooCommerce", meta: "Sürüm 1.1.0 · WooCommerce 8.0+ · PHP 7.4+", file: "payment-gateway-tr-woocommerce.zip" },
  { id: "opencart", name: "OpenCart 4", meta: "Sürüm 1.0.0 · OpenCart 4.0+ · PHP 8.0+", file: "pgw.ocmod.zip" },
  { id: "prestashop", name: "PrestaShop 8", meta: "Sürüm 1.0.0 · PrestaShop 8.0+ · PHP 7.4+", file: "payment-gateway-tr-prestashop.zip" },
  { id: "magento", name: "Magento 2 / Adobe Commerce", meta: "Sürüm 1.0.0 · Magento 2.4+ · PHP 7.4+", file: "payment-gateway-tr-magento2.zip" },
];

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Entegrasyon"
        title="E-ticaret eklentileri"
        lead="Hazır eklentilerle kod yazmadan tahsilata başlayın: müşteri barındırılan ödeme sayfasına yönlendirilir, sonuç imzalı webhook ile mağazanıza bildirilir."
      />

      <div className="not-prose my-6 divide-y divide-line rounded-md border border-line bg-surface">
        {plugins.map((p) => (
          <div key={p.id} className="flex flex-col gap-3 p-5 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <div className="text-sm font-semibold">{p.name}</div>
              <div className="font-mono text-[12px] text-muted">{p.meta}</div>
            </div>
            <a href={`/downloads/${p.file}`} download className="btn btn-primary !h-9 !px-3.5 !text-[14px]">
              <Download className="h-4 w-4" aria-hidden /> İndir (.zip)
            </a>
          </div>
        ))}
      </div>

      <h2 id="ozellikler">Neler yapar?</h2>
      <ul>
        <li>Ödeme adımında müşteriyi barındırılan ödeme sayfasına yönlendirir; kart bilgisi mağaza sunucunuza hiç uğramaz.</li>
        <li>3D Secure, taksit seçenekleri ve (Stripe ya da Adyen hesabınız varsa) <Link href="/docs/cuzdan">Google Pay / Apple Pay</Link> ödeme sayfasında otomatik gösterilir.</li>
        <li>Sonucu iki yoldan doğrular: imzalı webhook ve müşteri döndüğünde sunucudan sunucuya sorgu. Tarayıcıdan gelen parametrelere güvenilmez.</li>
        <li>Tahsil edilen tutar ve para birimi siparişle karşılaştırılır; eşleşmezse sipariş ödendi işaretlenmez.</li>
        <li>Test ve canlı mod için ayrı API anahtarları.</li>
      </ul>

      <h2 id="ortak">Ortak ayarlar</h2>
      <ol>
        <li>Panelden <Link href="/docs/authentication">API anahtarınızı</Link> oluşturun (test ve/veya canlı).</li>
        <li>Panelde <strong>Geliştirici → Webhook&apos;lar</strong> bölümünde eklentinin webhook adresini ekleyip <code>payment.*</code> olaylarını seçin.</li>
        <li>Oluşturulan imza sırrını ve API anahtarını eklenti ayarlarına girin; ödeme yöntemini etkinleştirin.</li>
      </ol>
      <Table
        head={["Platform", "Kurulum", "Webhook adresi"]}
        rows={[
          ["WooCommerce", <>Eklentiler → Yeni Ekle → Eklenti Yükle; ardından WooCommerce → Ayarlar → Ödemeler</>, <code key="w">/wc-api/WC_Gateway_PGW</code>],
          ["OpenCart 4", <>Eklentiler → Yükleyici&apos;den <code>pgw.ocmod.zip</code>; Eklentiler → Ödemeler → PaymentGateway.com.tr → Kur / Düzenle</>, <code key="o">index.php?route=extension/pgw/payment/pgw.callback</code>],
          ["PrestaShop 8", <>Modüller → Modül Yöneticisi → Modül yükle; ardından Yapılandır</>, <code key="p">/module/pgw/webhook</code>],
          ["Magento 2", <>Zip&apos;i mağaza köküne açın; <code>bin/magento module:enable PaymentGatewayTr_Pgw</code>, <code>setup:upgrade</code>, <code>setup:di:compile</code>; Mağazalar → Yapılandırma → Satış → Ödeme Yöntemleri</>, <code key="m">/pgw/webhook</code>],
        ]}
      />
      <p className="text-sm text-muted">Eklentinin ayar ekranı, mağazanıza özel tam webhook adresini gösterir.</p>

      <h2 id="guvenlik">Güvenlik</h2>
      <Table
        head={["Kontrol", "Nasıl"]}
        rows={[
          [<><ShieldCheck className="mr-1.5 inline h-4 w-4 text-ok" />Kart verisi</>, "Hiçbir zaman mağaza sunucusuna ulaşmaz; doğrudan ödeme sayfasında girilir."],
          [<><Webhook className="mr-1.5 inline h-4 w-4 text-ok" />Webhook imzası</>, <>HMAC-SHA256 ile doğrulanır, bkz. <Link href="/docs/webhooks#imza">imza doğrulama</Link>.</>],
        ]}
      />

      <Callout kind="info" title="Kaynak kodu">
        <p>
          Eklentiler açık kaynaklıdır; depodaki <code>integrations/</code> klasöründe bulunur. Özelleştirmek isterseniz zip içeriğini inceleyebilirsiniz.
        </p>
      </Callout>

      <h2 id="diger">Diğer platformlar</h2>
      <p>
        IdeaSoft, Ticimax, T-Soft ve Shopify gibi kapalı platformlarda ödeme yöntemi eklemek, platformun iş ortaklığı programını gerektirir; bu entegrasyonlar henüz yok.
        Kendi platformunuz için <Link href="/docs/sdk">sunucu SDK&apos;ları</Link>, <Link href="/docs/checkout">hazır ödeme sayfası</Link> ve <Link href="/docs/js-sdk">JS SDK</Link> ile başlayabilirsiniz.
      </p>
    </>
  );
}
