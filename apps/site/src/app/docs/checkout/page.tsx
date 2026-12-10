import type { Metadata } from "next";
import { CodeTabs, Code } from "@/components/code-tabs";
import { Callout, Endpoint, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Hazır ödeme sayfası", alternates: { canonical: "/docs/checkout" } };

const A = "https://api.paymentgateway.com.tr";

export default function Page() {
  return (
    <>
      <PageHead eyebrow="API" title="Hazır ödeme sayfası" lead="Kart bilgisi sunucunuza hiç uğramadan tahsilat: bir oturum oluşturun, müşteriyi yönlendirin. Kart girişi, taksit seçimi ve 3D Secure yönlendirmesi bizim sayfamızda yürür." />

      <h2 id="akis">Akış</h2>
      <ol>
        <li>Sunucunuz <code>POST /v1/checkout/sessions</code> ile oturum oluşturur; yanıttaki <code>url</code> alanını alır.</li>
        <li>Müşteriyi bu adrese yönlendirirsiniz (<code>https://pay.paymentgateway.com.tr/c/…</code>).</li>
        <li>Müşteri kartını girer. Sayfa, kartın BIN&apos;ine göre kullanılabilir taksit seçeneklerini ve toplam tutarı canlı gösterir; 3D Secure gerekiyorsa bankaya yönlendirir.</li>
        <li>İşlem bitince müşteri <code>returnUrl</code>&apos;e döner. Sonucu webhook veya <code>GET /v1/payments/{"{id}"}</code> ile doğrulayın.</li>
      </ol>

      <Endpoint method="POST" path="/v1/checkout/sessions" />
      <CodeTabs
        title="Oturum oluştur"
        snippets={[
          {
            lang: "curl", label: "cURL",
            code: `curl ${A}/v1/checkout/sessions \\
  -H "Authorization: Bearer pgw_test_..." \\
  -H "Content-Type: application/json" \\
  -d '{
    "amount": 25000,
    "currency": "TRY",
    "merchantOrderId": "1002",
    "description": "Siparis #1002",
    "customer": { "email": "ali@example.com", "name": "Ali Veli" },
    "returnUrl": "https://magaza.example/odeme/sonuc",
    "maxInstallment": 6,
    "expiresInMinutes": 60
  }'`,
          },
          {
            lang: "node", label: "Node.js",
            code: `const res = await fetch("${A}/v1/checkout/sessions", {
  method: "POST",
  headers: { Authorization: \`Bearer \${process.env.PGW_API_KEY}\`, "Content-Type": "application/json" },
  body: JSON.stringify({ amount: 25000, currency: "TRY", merchantOrderId: "1002", returnUrl: "https://magaza.example/odeme/sonuc", maxInstallment: 6 }),
});
const session = await res.json();
// müşteriyi yönlendirin: session.url`,
          },
        ]}
      />
      <Code title="201 Created">{`{
  "id": "chk_01J...",
  "mode": "test",
  "amount": 25000,
  "currency": "TRY",
  "status": "open",
  "maxInstallment": 6,
  "expiresAt": "2026-03-02T10:14:22Z",
  "url": "https://pay.paymentgateway.com.tr/c/Zk3n..."
}`}</Code>

      <Table
        head={["Alan", "Açıklama"]}
        rows={[
          [<code key="1">amount</code>, "Kuruş cinsinden tutar (zorunlu)."],
          [<code key="2">currency</code>, "TRY (varsayılan), USD, EUR, GBP."],
          [<code key="3">maxInstallment</code>, "Sayfada sunulacak en yüksek taksit (1–12, varsayılan 12). Gerçek seçenekler ayrıca POS komisyon tablolarına göre daralır."],
          [<code key="4">expiresInMinutes</code>, "Oturum ömrü: 5 dakika – 7 gün (varsayılan 60)."],
          [<code key="5">returnUrl</code>, "Sonuç sonrası yönlendirme (https)."],
          [<code key="6">merchantOrderId, description, customer, metadata</code>, "Ödemeye taşınır."],
          [<code key="7">saveCard, customerRef</code>, <>Ödeme onaylanınca kart <code>customerRef</code> müşterisi için kaydedilir; sayfada müşteriye bildirilir. Bkz. <a href="/docs/cards">kart saklama</a>.</>],
          [<code key="8">embed</code>, <>true ise sayfa kendi sitenize gömülü (iframe) açılmaya uygun hale gelir; <code>returnUrl</code> zorunlu olur. Bkz. <a href="/docs/js-sdk">JS SDK</a>.</>],
        ]}
      />

      <Callout kind="tip" title="Neden hazır sayfa?">
        <p>
          Kart verisi yalnızca bizim alan adımızda ve sıkı bir içerik güvenlik politikasıyla (nonce&apos;lı CSP) işlenir; sizin sistemlerinize ulaşmaz. Bu, PCI DSS kapsamınızı
          önemli ölçüde küçültür.
        </p>
      </Callout>

      <h2 id="oturum">Oturum durumu</h2>
      <Endpoint method="GET" path="/v1/checkout/sessions/{id}" />
      <p>Oturum <code>open</code>, ödeme tamamlanınca bağlandığı <code>payment_id</code> ile kapanır; süresi dolan oturumlar ödeme kabul etmez.</p>
    </>
  );
}
