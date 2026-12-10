import type { Metadata } from "next";
import { CodeTabs, Code } from "@/components/code-tabs";
import { Callout, Endpoint, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "JS SDK ve kart formu", alternates: { canonical: "/docs/js-sdk" } };

const A = "https://api.paymentgateway.com.tr";

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Entegrasyon"
        title="JS SDK ve kart formu"
        lead="Müşteriyi başka bir sekmeye göndermeden, kendi sayfanızda gömülü bir ödeme formu gösterin. Kart bilgisi yine mağazanıza uğramaz: form, korumalı bir iframe içinde pay.paymentgateway.com.tr'de çalışır."
      />

      <Callout kind="tip" title="Bu, hazır ödeme sayfasının bir varyantıdır">
        <p>
          Aynı oturum ve ödeme altyapısını kullanır (bkz. <a href="/docs/checkout">hazır ödeme sayfası</a>); tek fark, tam sayfa yönlendirme yerine sayfanıza gömülü bir <code>&lt;iframe&gt;</code>&apos;de açılmasıdır.
          3D Secure adımı da aynı iframe içinde tamamlanır.
        </p>
      </Callout>

      <h2 id="akis">Akış</h2>
      <ol>
        <li>
          Sunucunuz <code>POST /v1/checkout/sessions</code> ile <code>{`"embed": true`}</code> ve <code>returnUrl</code> vererek bir oturum oluşturur. <code>returnUrl</code>&apos;ün kökeni (ör. <code>https://magaza.com</code>), formun
          hangi siteye gömülmesine izin verileceğini belirler — başka hiçbir site bu oturumu gömemez.
        </li>
        <li>
          Sayfanıza <code>pgw.js</code>&apos;i ekleyip <code>PGW.embed(...)</code> çağırırsınız; SDK oturum adresini bir iframe&apos;e yükler ve yüksekliğini içeriğe göre otomatik ayarlar.
        </li>
        <li>Müşteri kart bilgisini iframe içinde girer; gerekiyorsa 3D Secure de aynı iframe içinde tamamlanır.</li>
        <li>Sonuç, sayfanıza <code>postMessage</code> ile bildirilir; <code>onSuccess</code>/<code>onDeclined</code>/<code>onPending</code> geri çağrılarınız tetiklenir.</li>
      </ol>

      <h2 id="oturum">1. Gömülü oturum oluşturun</h2>
      <Endpoint method="POST" path="/v1/checkout/sessions" />
      <CodeTabs
        title="Sunucu tarafında"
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
    "returnUrl": "https://magaza.example",
    "embed": true,
    "maxInstallment": 6
  }'`,
          },
          {
            lang: "node", label: "Node.js",
            code: `const res = await fetch("${A}/v1/checkout/sessions", {
  method: "POST",
  headers: { Authorization: \`Bearer \${process.env.PGW_API_KEY}\`, "Content-Type": "application/json" },
  body: JSON.stringify({ amount: 25000, currency: "TRY", merchantOrderId: "1002", returnUrl: "https://magaza.example", embed: true, maxInstallment: 6 }),
});
const session = await res.json();
// session.url'i tarayıcıya (müşteriye) döndürün; kart bilgisi sunucunuza uğramaz.`,
          },
        ]}
      />
      <Table
        head={["Alan", "Açıklama"]}
        rows={[
          [<code key="1">embed</code>, "true: form iframe içinde açılmaya uygun hale gelir (postMessage ile sonuçlanır, tam sayfa yönlendirme yapılmaz)."],
          [<code key="2">returnUrl</code>, "embed:true iken zorunludur; yalnızca kökeni (origin) kullanılır ve o kökenden gömülmesine izin verilir (Content-Security-Policy: frame-ancestors)."],
        ]}
      />

      <h2 id="sdk">2. pgw.js'i ekleyin</h2>
      <Code title="Sayfanıza">{`<div id="pgw-form"></div>
<script src="https://pay.paymentgateway.com.tr/pgw.js"></script>
<script>
  PGW.embed({
    url: session.url, // 1. adımda sunucunuzdan aldığınız oturum adresi
    container: "#pgw-form",
    onSuccess: function (result) {
      // result: { status: "captured" | "authorized", paymentId, orderId }
      window.location.href = "/siparis/" + result.orderId + "/tesekkurler";
    },
    onPending: function (result) {
      // Sonuç sağlayıcıdan doğrulanıyor (ör. bazı yöntemlerde birkaç saniye sürebilir).
      // Kesin durumu webhook veya GET /v1/payments/{id} ile öğrenin.
    },
    onDeclined: function (result) {
      // result.error: kullanıcıya gösterilebilir mesaj. Form aynı iframe içinde açık kalır, müşteri
      // başka bir kartla tekrar deneyebilir.
    },
  });
</script>`}</Code>

      <Table
        head={["Seçenek", "Açıklama"]}
        rows={[
          [<code key="1">url</code>, "1. adımdaki oturumun url alanı (zorunlu)."],
          [<code key="2">container</code>, "CSS seçici (string) ya da DOM elemanı (zorunlu)."],
          [<code key="3">minHeight</code>, "İçerik yüklenene kadarki başlangıç yüksekliği, piksel (varsayılan 420)."],
          [<code key="4">onSuccess / onPending / onDeclined</code>, "Sonuç geri çağrıları; hepsi tek bir obje alır."],
        ]}
      />

      <Callout kind="warn" title="Sonucu her zaman sunucu tarafında doğrulayın">
        <p>
          <code>onSuccess</code> tarayıcı tarafında çalışır ve manipüle edilebilir; siparişi <strong>kesinleştirmeden önce</strong> <a href="/docs/webhooks">webhook</a> ile veya{" "}
          <code>GET /v1/payments/{"{id}"}</code> ile durumu sunucunuzda doğrulayın. <code>onSuccess</code>&apos;u yalnızca kullanıcı arayüzünü güncellemek (ör. yönlendirme) için kullanın.
        </p>
      </Callout>

      <h2 id="stil">Görünüm</h2>
      <p>
        Iframe genişliği <code>container</code>&apos;ınıza uyar (<code>width: 100%</code>) ve yüksekliği içeriğe göre otomatik değişir; ekstra bir stil ayarlamanız gerekmez. Formun kendi
        görünümü (renk, yazı tipi) şu an sabittir; markanıza göre özelleştirme yol haritamızdadır.
      </p>
    </>
  );
}
