import type { Metadata } from "next";
import { CodeTabs, Code } from "@/components/code-tabs";
import { Callout, PageHead, Table } from "@/components/doc-ui";
import { verifyWebhook } from "@/lib/samples";

export const metadata: Metadata = { title: "Webhook'lar", alternates: { canonical: "/docs/webhooks" } };

export default function Page() {
  return (
    <>
      <PageHead eyebrow="Entegrasyon" title="Webhook'lar" lead="Ödemenin son durumunu tarayıcıya güvenmeden, imzalı sunucu-sunucu bildirimleriyle öğrenin." />

      <h2 id="kurulum">Kurulum</h2>
      <p>
        Panel → <b>Geliştirici → Webhook&apos;lar</b> → <b>Uç nokta ekle</b>. Https adresinizi, dinlenecek olayları ve modu (test/canlı) seçin. Oluşturmada bir <b>imza sırrı</b> gösterilir; yalnızca bir kez görüntülenir
        ve gerektiğinde döndürülebilir (rotate). Panelden <b>Test olayı gönder</b> ile uç noktanızı deneyebilir, teslimat geçmişini görüp başarısız teslimatı yeniden gönderebilirsiniz.
      </p>
      <Callout kind="info">
        <p>Güvenlik gereği webhook adresleri özel/yerel ağ IP&apos;lerine (10.x, 192.168.x, 127.x, link-local …) çözümleniyorsa gönderim yapılmaz (SSRF koruması).</p>
      </Callout>

      <h2 id="olaylar">Olaylar</h2>
      <Table
        head={["type", "Ne zaman"]}
        rows={[
          [<code key="1">payment.requires_action</code>, "3D doğrulaması bekleniyor."],
          [<code key="2">payment.authorized</code>, "Ön provizyon alındı."],
          [<code key="3">payment.captured</code>, "Ödeme tahsil edildi (satış ya da ön provizyon kapama)."],
          [<code key="4">payment.failed</code>, "Ödeme reddedildi ya da başarısız oldu."],
          [<code key="5">payment.cancelled</code>, "Ödeme iptal edildi."],
          [<code key="6">payment.refunded</code>, "Kısmi ya da tam iade yapıldı."],
          [<code key="8">recurring.payment_succeeded</code>, "Tekrarlayan ödeme planından tahsilat yapıldı."],
          [<code key="9">recurring.payment_failed</code>, "Tekrarlayan tahsilat başarısız; plan yeniden denenecek ya da gecikmeye düştü."],
          [<code key="10">recurring.past_due</code>, "Deneme hakkı bitti veya kart kullanılamıyor; plan gecikmede (past_due)."],
          [<code key="11">recurring.completed</code>, "Plan toplam tahsilat sayısına ulaştı."],
          [<code key="7">webhook.test</code>, "Panelden gönderilen deneme olayı."],
        ]}
      />

      <h2 id="govde">İstek gövdesi ve başlıklar</h2>
      <Code title="POST https://sizin-adresiniz/webhook">{`{
  "id": "evt_01J...",
  "type": "payment.captured",
  "mode": "live",
  "createdAt": "2026-03-02T09:14:23Z",
  "data": { "id": "pay_01J...", "object": "payment", "status": "captured", "amount": 15990, "...": "..." }
}`}</Code>
      <Table
        head={["Başlık", "İçerik"]}
        rows={[
          [<code key="1">X-Pgw-Event</code>, "Olay türü."],
          [<code key="2">X-Pgw-Delivery</code>, "Teslimat numarası (yeniden denemelerde aynı kalır)."],
          [<code key="3">X-Pgw-Signature</code>, <><code>t=&lt;unix&gt;,v1=&lt;hex&gt;</code></>],
        ]}
      />

      <h2 id="imza">İmza doğrulama</h2>
      <p>
        İmza: <code>HMAC-SHA256(secret, &quot;&lt;t&gt;.&lt;ham gövde&gt;&quot;)</code> değerinin küçük harfli hex çıktısıdır. <b>Gövdeyi ayrıştırmadan, gelen ham haliyle</b> imzalayın; zaman damgasını da kontrol ederek
        (ör. ±5 dakika) tekrar saldırılarını engelleyin ve karşılaştırmayı sabit zamanlı yapın.
      </p>
      <CodeTabs snippets={verifyWebhook} title="İmza doğrulama" />

      <h2 id="yanit">Yanıtınız ve yeniden deneme</h2>
      <ul>
        <li>İsteği <b>2xx</b> ile yanıtlayın; başka her yanıt ya da 10 saniyeyi aşan zaman aşımı başarısız sayılır.</li>
        <li>Başarısız teslimatlar artan aralıklarla yeniden denenir: 30 sn, 2 dk, 10 dk, 30 dk, 2 sa, 6 sa, 12 sa, 24 sa. Sonuncudan sonra teslimat <code>failed</code> olarak işaretlenir; panelden elle yeniden gönderilebilir.</li>
        <li>Aynı olay birden fazla kez gelebilir. İşlemi <code>id</code> (olay) ya da ödeme <code>id</code> + <code>status</code> ile <b>idempotent</b> yapın.</li>
        <li>Olayların sırası garanti edilmez; durumu kesinleştirmek gerekirse ödemeyi <code>GET /v1/payments/{"{id}"}</code> ile okuyun.</li>
      </ul>
    </>
  );
}
