import type { Metadata } from "next";
import Link from "next/link";
import { Code, CodeTabs } from "@/components/code-tabs";
import { Callout, Endpoint, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Google Pay ve Apple Pay", alternates: { canonical: "/docs/cuzdan" } };

const A = "https://api.paymentgateway.com.tr";

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="API"
        title="Google Pay ve Apple Pay"
        lead="Stripe ya da Adyen hesabınızı bağladığınızda hazır ödeme sayfası cüzdan düğmelerini kendiliğinden gösterir. Kendi sayfanızda alınan cüzdan jetonunu da API ile tahsil edebilirsiniz."
      />

      <h2 id="nasil">Nasıl çalışır?</h2>
      <ul>
        <li>Cüzdan ödemesi, cüzdan jetonunu üreten sağlayıcının hesabında tahsil edilir. Bu nedenle yalnızca <strong>Stripe</strong> ve <strong>Adyen</strong> hesaplarıyla çalışır; Türk bankalarının sanal POS&apos;ları Google Pay / Apple Pay jetonu kabul etmez.</li>
        <li>Jeton belirli bir hesaba aittir. Yönlendirme ve yedek POS&apos;a geçiş (failover) cüzdan ödemelerinde uygulanmaz; ödeme seçilen hesapta denenir.</li>
        <li>Cüzdan ödemesi tek çekimdir. Banka ek doğrulama isterse ödeme <code>requires_action</code> döner ve müşteri, kart ödemesinde olduğu gibi yönlendirilir.</li>
        <li>Ödeme kaydında <code>wallet</code> alanı <code>google_pay</code> ya da <code>apple_pay</code> olur; webhook olayları ve iade/iptal kart ödemesiyle aynıdır.</li>
      </ul>

      <h2 id="kurulum">Hesap ayarları</h2>
      <Table
        head={["Sağlayıcı", "Panelde girilecek ek bilgiler", "Notlar"]}
        rows={[
          ["Stripe", <><code key="a">publishableKey</code> (pk_test_… / pk_live_…)</>, "Ödeme sayfasının alan adı Stripe hesabınıza Payment Method Domain olarak otomatik kaydedilir. Ülke bilgisi hesabınızdan alınır."],
          ["Adyen", <><code key="b">clientKey</code> (test_… / live_…), canlıda <code>liveRegion</code></>, "Customer Area'da Google Pay ve Apple Pay yöntemlerini açın; ödeme sayfası alan adını Client Key'in izinli kökenlerine ve Apple Pay alan adlarına ekleyin."],
        ]}
      />
      <p>
        Bilgileri girdikten sonra ödeme sayfası, o ödeme için uygun ilk Stripe ve ilk Adyen hesabını bulur ve cüzdan düğmelerini kartla ödeme formunun üstünde gösterir.
        Müşterinin cihazında cüzdan yoksa düğme hiç görünmez; kartla ödeme her zaman açıktır.
      </p>

      <Callout kind="warn" title="Apple Pay ve Google Pay için ek koşullar">
        <p>
          <strong>Apple Pay</strong> yalnızca Safari ve Apple cihazlarında, alan adı doğrulanmış sayfalarda çalışır. Doğrulama dosyası ödeme sayfasının alan adında,{" "}
          <code>/.well-known/apple-developer-merchantid-domain-association</code> adresinde durmalıdır. Kendi sunucunuzda kuruyorsanız sağlayıcınızın verdiği dosyanın yolunu{" "}
          <code>PGW_APPLE_PAY_DOMAIN_FILE</code> ortam değişkeniyle verin. Bir alan adında tek dosya sunulabildiği için Apple Pay aynı alan adında Stripe ya da Adyen&apos;den yalnızca biriyle çalışır.
        </p>
        <p>
          <strong>Google Pay</strong> test ortamında hemen çalışır. Canlıda sağlayıcınızın (Stripe ya da Adyen) Google Pay koşullarını kabul etmiş olmanız gerekir.
        </p>
      </Callout>

      <h2 id="api">Kendi sayfanızda: API ile</h2>
      <p>
        Cüzdan düğmesini kendi sayfanızda Stripe.js ya da Adyen Web ile gösteriyorsanız, oluşan jetonu karttan bağımsız <code>wallet</code> alanıyla gönderin.
        <code>accountId</code> zorunludur: jetonu üreten anahtarın ait olduğu sağlayıcı hesabınızın kimliğidir.
      </p>
      <Endpoint method="POST" path="/v1/payments" />
      <CodeTabs
        title="Cüzdanla ödeme"
        snippets={[
          {
            lang: "curl", label: "cURL",
            code: `curl ${A}/v1/payments \\
  -H "Authorization: Bearer pgw_test_..." \\
  -H "Idempotency-Key: 1042-gpay" \\
  -H "Content-Type: application/json" \\
  -d '{
    "amount": 125000,
    "currency": "TRY",
    "accountId": "acc_01J...",
    "wallet": { "type": "google_pay", "token": "pm_1Q..." },
    "merchantOrderId": "1042",
    "returnUrl": "https://magaza.example/odeme/sonuc"
  }'`,
          },
          {
            lang: "node", label: "Node.js",
            code: `import { PaymentGateway } from "@paymentgateway-tr/node";
const pgw = new PaymentGateway(process.env.PGW_API_KEY);

const p = await pgw.payments.create({
  amount: 125000, currency: "TRY", accountId: "acc_01J...",
  wallet: { type: "apple_pay", token: paymentMethodId },
  merchantOrderId: "1042", returnUrl: "https://magaza.example/odeme/sonuc",
});
if (p.status === "requires_action") { /* p.nextAction ile müşteriyi yönlendirin */ }`,
          },
        ]}
      />
      <Table
        head={["Sağlayıcı", "token değeri"]}
        rows={[
          ["Stripe", <>Stripe.js Payment Request düğmesinin <code key="s">paymentmethod</code> olayındaki <code>paymentMethod.id</code> (<code>pm_…</code>). Google Pay&apos;in <code>stripe</code> ağ geçidiyle aldığınız <code>tok_…</code> de kabul edilir.</>],
          ["Adyen", <>Adyen Web <code key="d">googlepay</code> / <code>applepay</code> bileşeninin <code>onSubmit</code> olayındaki <code>state.data.paymentMethod.googlePayToken</code> ya da <code>applePayToken</code>.</>],
        ]}
      />
      <Code title="201 Created">{`{
  "id": "pay_01J...",
  "status": "captured",
  "amount": 125000,
  "currency": "TRY",
  "installment": 1,
  "wallet": "google_pay",
  "secure": true
}`}</Code>
      <p>
        <code>wallet</code> ile birlikte <code>card</code>, <code>cardId</code>, <code>saveCard</code>, puan ya da tekrarlayan ödeme alanları gönderilemez. Hatalar için bkz. <Link href="/docs/errors">hatalar</Link>.
      </p>
    </>
  );
}
