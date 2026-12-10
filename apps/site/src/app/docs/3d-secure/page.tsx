import type { Metadata } from "next";
import Link from "next/link";
import { CodeTabs, Code } from "@/components/code-tabs";
import { Callout, PageHead, Table } from "@/components/doc-ui";
import { continue3DS } from "@/lib/samples";

export const metadata: Metadata = { title: "3D Secure akışı", alternates: { canonical: "/docs/3d-secure" } };

export default function Page() {
  return (
    <>
      <PageHead eyebrow="API" title="3D Secure akışı" lead="Bankalar 3D doğrulamasını farklı biçimlerde yürütür. Biz bunu tek bir nextAction sözleşmesine indirger; siz yalnızca müşteriyi yönlendirirsiniz." />

      <h2 id="akis">Akış</h2>
      <ol>
        <li>Sunucunuz <code>POST /v1/payments</code> çağırır. Yanıt <code>status: &quot;requires_action&quot;</code> ve <code>nextAction</code> içerir.</li>
        <li>Sunucunuz <code>nextAction</code>&apos;ı tarayıcıya iletir; tarayıcı kullanıcıyı bankanın doğrulama sayfasına gönderir.</li>
        <li>Müşteri doğrulamayı tamamlar; banka müşteriyi <b>bizim callback adresimize</b> döndürür. Sonucu biz doğrular (imza/MAC kontrolü), gerekiyorsa provizyonu tamamlarız.</li>
        <li>Müşteri <code>returnUrl</code>&apos;e yönlendirilir. Ödemenin son durumunu <b>sunucunuzdan</b> okuyun (<code>GET /v1/payments/{"{id}"}</code>) ya da webhook&apos;u bekleyin.</li>
      </ol>

      <h2 id="nextaction">nextAction türleri</h2>
      <Table
        head={["kind", "Ne yapılır", "Alanlar"]}
        rows={[
          [<code key="1">form</code>, <>Tarayıcıda <code>action</code> adresine <code>method</code> ile <code>fields</code> içeriğini gönderen bir form otomatik submit edilir.</>, "action, method, fields"],
          [<code key="2">redirect</code>, "Tarayıcı verilen adrese yönlendirilir. Bankanın HTML sayfası sunan sağlayıcılarda bu adres bizim tek kullanımlık sayfamızdır.", "url"],
        ]}
      />
      <CodeTabs snippets={continue3DS} title="nextAction'ı uygulama" />

      <Callout kind="warn" title="returnUrl parametrelerine güvenmeyin">
        <p>
          Müşteri <code>returnUrl</code>&apos;e <code>?paymentId=…&amp;status=…&amp;orderId=…</code> ile döner. Bu değerleri tarayıcı taşıdığı için kullanıcı değiştirebilir;
          siparişi onaylamadan önce mutlaka ödemeyi API&apos;den okuyun veya imzalı webhook&apos;u esas alın.
        </p>
      </Callout>

      <h2 id="durumlar">3D sonuç durumları</h2>
      <Table
        head={["Durum", "Anlamı"]}
        rows={[
          [<code key="1">captured</code>, "Doğrulama ve provizyon başarılı; ödeme tahsil edildi."],
          [<code key="2">authorized</code>, "Ön provizyon (kind=preauth) alındı; kapatılmayı bekliyor."],
          [<code key="3">declined</code>, <>Doğrulama başarısız (<code>error.kind = 3ds_failed</code>) ya da banka provizyonu reddetti.</>],
          [<code key="4">pending</code>, "Sonuç doğrulanıyor; arka planda bankada sorgulanır. Webhook ile kesinleşir."],
          [<code key="5">failed</code>, <>Müşteri 30 dakika içinde dönmediyse <code>error.kind = expired</code> ile kapatılır.</>],
        ]}
      />

      <h2 id="callback">Callback güvenliği</h2>
      <ul>
        <li>Callback adresi ödemeye özel, tahmin edilemez bir jeton içerir; jeton yalnızca özet halinde saklanır.</li>
        <li>Aynı callback tekrar (yenileme, çift gönderim) gelse de banka çağrısı bir kez yapılır; ikinci istek mevcut sonucu döndürür.</li>
        <li>Banka imzaları (hash/MAC) sağlayıcı bazında doğrulanır; imza geçersizse ödeme reddedilir.</li>
        <li>Kartı 3D dönüşünden sonra gerektiren sağlayıcılarda kart, yalnızca bu ödeme için şifreli ve tek kullanımlık saklanır; callback sahiplenildiği anda silinir.</li>
      </ul>

      <h2 id="ornek">Örnek yanıtlar</h2>
      <Code title="kind: form">{`"nextAction": {
  "type": "three_ds",
  "kind": "form",
  "method": "POST",
  "action": "https://sanalposprov.garanti.com.tr/servlet/gt3dengine",
  "fields": { "mode": "TEST", "terminalid": "...", "secure3dhash": "..." }
}`}</Code>
      <Code title="kind: redirect">{`"nextAction": {
  "type": "three_ds",
  "kind": "redirect",
  "url": "https://api.paymentgateway.com.tr/v1/3ds/start/pay_01J.../a1b2c3..."
}`}</Code>
      <p>
        Kart bilgisi toplamak istemiyorsanız <Link href="/docs/checkout">hazır ödeme sayfası</Link> bu akışın tamamını sizin yerinize yürütür.
      </p>
    </>
  );
}
