import type { Metadata } from "next";
import Link from "next/link";
import { CodeTabs } from "@/components/code-tabs";
import { Callout, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Sunucu SDK'ları", alternates: { canonical: "/docs/sdk" } };

const GH = "https://github.com/osmanozaydin/paymentgateway/tree/main/sdks";

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Entegrasyon"
        title="Sunucu SDK'ları"
        lead="Node.js, PHP, Python ve .NET için resmi istemciler. Hepsi bağımlılıksızdır; kimlik doğrulama, yeniden deneme, idempotency ve webhook imza doğrulamasını sizin yerinize yapar."
      />

      <Table
        head={["Dil", "Sürüm gereksinimi", "Kaynak"]}
        rows={[
          ["Node.js / TypeScript", "Node 18+", <a key="n" href={`${GH}/node`}>sdks/node</a>],
          ["PHP", "PHP 7.4+, curl", <a key="p" href={`${GH}/php`}>sdks/php</a>],
          ["Python", "Python 3.8+", <a key="y" href={`${GH}/python`}>sdks/python</a>],
          [".NET", ".NET Standard 2.0 / .NET 8", <a key="d" href={`${GH}/dotnet`}>sdks/dotnet</a>],
        ]}
      />
      <Callout kind="info" title="Kurulum">
        <p>
          Paketler henüz npm, Packagist, PyPI ve NuGet&apos;te yayımlanmadı. Şimdilik kaynak klasörünü projenize kopyalayın ya da depodan yerel paket olarak ekleyin
          (ör. <code>npm install ./sdks/node</code>, <code>pip install ./sdks/python</code>).
        </p>
      </Callout>
      <p>
        Başka bir dil mi kullanıyorsunuz? API&apos;nin <a href="/openapi.yaml">OpenAPI 3.1 şemasından</a> istemci üretebilir ya da Postman&apos;e içe aktarabilirsiniz
        (bkz. <a href="/docs/authentication#openapi">Kimlik doğrulama → OpenAPI</a>).
      </p>

      <h2 id="odeme-sayfasi">Ödeme sayfası oluşturma</h2>
      <CodeTabs
        title="Oturum aç ve yönlendir"
        snippets={[
          {
            lang: "node", label: "Node.js",
            code: `import { PaymentGateway } from "@paymentgateway-tr/node";
const pgw = new PaymentGateway(process.env.PGW_API_KEY);

const session = await pgw.checkoutSessions.create({
  amount: 125000, currency: "TRY", merchantOrderId: "1042",
  returnUrl: "https://magaza.example/odeme/sonuc",
});
res.redirect(session.url);`,
          },
          {
            lang: "php", label: "PHP",
            code: `$pgw = new \\PaymentGateway\\Client(getenv('PGW_API_KEY'));

$session = $pgw->checkoutSessions->create([
    'amount' => 125000, 'currency' => 'TRY', 'merchantOrderId' => '1042',
    'returnUrl' => 'https://magaza.example/odeme/sonuc',
]);
header('Location: ' . $session['url']);`,
          },
          {
            lang: "python", label: "Python",
            code: `from paymentgateway import PaymentGateway
pgw = PaymentGateway(os.environ["PGW_API_KEY"])

session = pgw.checkout_sessions.create(
    amount=125000, currency="TRY", merchantOrderId="1042",
    returnUrl="https://magaza.example/odeme/sonuc",
)
return redirect(session["url"])`,
          },
          {
            lang: "csharp", label: ".NET",
            code: `var pgw = new PaymentGatewayClient(Environment.GetEnvironmentVariable("PGW_API_KEY")!);

var session = await pgw.CheckoutSessions.CreateAsync(new {
    amount = 125000, currency = "TRY", merchantOrderId = "1042",
    returnUrl = "https://magaza.example/odeme/sonuc",
});
return Redirect((string)session["url"]!);`,
          },
        ]}
      />

      <h2 id="webhook">Webhook doğrulama</h2>
      <p>Gövdeyi JSON&apos;a çevirmeden, ham haliyle verin. İmza ya da zaman damgası (±5 dk) geçersizse hata fırlatılır.</p>
      <CodeTabs
        title="X-Pgw-Signature"
        snippets={[
          { lang: "node", label: "Node.js", code: `import { constructEvent } from "@paymentgateway-tr/node";
app.post("/pgw/webhook", express.raw({ type: "application/json" }), (req, res) => {
  const event = constructEvent(req.body, req.get("X-Pgw-Signature"), process.env.PGW_WEBHOOK_SECRET);
  if (event.type === "payment.captured") { /* siparişi ödendi işaretleyin */ }
  res.send("OK");
});` },
          { lang: "php", label: "PHP", code: `$event = \\PaymentGateway\\Webhook::constructEvent(
    file_get_contents('php://input'), $_SERVER['HTTP_X_PGW_SIGNATURE'] ?? null, getenv('PGW_WEBHOOK_SECRET')
);` },
          { lang: "python", label: "Python", code: `from paymentgateway import construct_event
event = construct_event(request.get_data(), request.headers.get("X-Pgw-Signature"), os.environ["PGW_WEBHOOK_SECRET"])` },
          { lang: "csharp", label: ".NET", code: `var body = await new StreamReader(Request.Body).ReadToEndAsync();
var ev = Webhook.ConstructEvent(body, Request.Headers["X-Pgw-Signature"], secret);` },
        ]}
      />

      <h2 id="davranis">Ortak davranış</h2>
      <ul>
        <li>Her <code>POST</code> isteğine otomatik bir <code>Idempotency-Key</code> eklenir; isterseniz kendiniz verin (ör. sipariş numarası). Yeniden denemelerde aynı anahtar kullanılır.</li>
        <li>Ağ hatası, 429 ve 5xx yanıtlarında en fazla 2 kez yeniden denenir.</li>
        <li>API hataları; durum kodu, <code>code</code> ve alan bazlı <code>details</code> taşıyan bir hata nesnesiyle fırlatılır. Bkz. <Link href="/docs/errors">hatalar</Link>.</li>
        <li>Kaynaklar: <code>payments</code> (oluştur, getir, listele, kapama, iptal, iade, sorgu), <code>checkoutSessions</code>, <code>cards</code>, <code>recurring</code>, <code>bins</code>.</li>
      </ul>
    </>
  );
}
