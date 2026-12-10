import type { Metadata } from "next";
import { CodeTabs, Code } from "@/components/code-tabs";
import { Callout, Endpoint, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Kart saklama ve tekrarlayan ödeme", alternates: { canonical: "/docs/cards" } };

const A = "https://api.paymentgateway.com.tr";

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="API"
        title="Kart saklama ve tekrarlayan ödeme"
        lead="Müşterinizin kartını ilk ödemede güvenle kaydedin; sonraki ödemelerde yalnızca kart kimliğini gönderin ya da belirli aralıklarla otomatik tahsil eden bir plan kurun."
      />

      <h2 id="nasil">Nasıl çalışır?</h2>
      <ul>
        <li>Kart numarası AES-256-GCM ile şifrelenerek saklanır; CVV hiçbir zaman saklanmaz. API ve panel yalnızca BIN, son 4 hane ve son kullanma tarihini gösterir.</li>
        <li>Kart her zaman sizin hesabınıza, bir ortama (test/canlı) ve sizin verdiğiniz müşteri kimliğine (<code>customerRef</code>) bağlıdır. Başka hesap veya ortamda kullanılamaz.</li>
        <li>Ödemeyle kaydedilen kart, ödeme <strong>onaylanınca</strong> etkinleşir; reddedilen ödemenin kartı kaydedilmez. Aynı müşteri için aynı kart tekrar kaydedilirse mevcut kayıt döner.</li>
      </ul>
      <Callout kind="warn" title="Müşteri onayı sizin sorumluluğunuzdadır">
        <p>Kart saklamadan önce müşterinizden açık onay alın ve hangi durumlarda otomatik çekim yapacağınızı bildirin. Hazır ödeme sayfası, <code>saveCard</code> seçiliyken müşteriye kart kaydını ayrıca gösterir.</p>
      </Callout>

      <h2 id="kaydet">1. Ödemeyle kartı kaydetme</h2>
      <p><code>POST /v1/payments</code> isteğine <code>saveCard</code> ve <code>customerRef</code> ekleyin. Ödeme 3D Secure ile yapılabilir; kart, 3D doğrulaması ve tahsilat tamamlanınca kaydedilir. Yanıttaki <code>cardId</code> alanını saklayın.</p>
      <Code title="İstek">{`{
  "amount": 14990,
  "card": { "number": "4242424242424242", "expMonth": "12", "expYear": "2030", "cvv": "123" },
  "saveCard": true,
  "customerRef": "musteri-1042"
}`}</Code>
      <p>Kart bilgisini hiç almak istemiyorsanız <a href="/docs/checkout">hazır ödeme sayfası</a> oturumunda <code>{`"saveCard": true, "customerRef": "..."`}</code> gönderin. Panelde Ödeme Linkleri ekranında da &quot;Kartı kaydet&quot; seçeneği vardır.</p>

      <h2 id="kartla-ode">2. Kayıtlı kartla ödeme</h2>
      <p><code>card</code> yerine <code>cardId</code> gönderin. CVV isteğe bağlıdır. Müşteri oturumdaysa 3D Secure (varsayılan) kullanın.</p>
      <Code title="İstek">{`{ "amount": 9990, "cardId": "card_01J..." }`}</Code>

      <h2 id="kartlar">Kart uçları</h2>
      <Table
        head={["Uç", "Açıklama"]}
        rows={[
          [<code key="1">POST /v1/cards</code>, "Ödemesiz kart kaydı: card + customerRef. Kart ilk tahsilatta doğrulanır; mümkünse ödemeyle kaydetmeyi tercih edin."],
          [<code key="2">GET /v1/cards?customerRef=</code>, "Müşterinin kayıtlı kartları."],
          [<code key="3">GET /v1/cards/{"{id}"}</code>, "Kart özeti (numara içermez)."],
          [<code key="4">DELETE /v1/cards/{"{id}"}</code>, "Kartı siler; şifreli numara kalıcı olarak temizlenir."],
        ]}
      />

      <h2 id="tekrarlayan">3. Tekrarlayan ödeme planı</h2>
      <p>Plan kurduğunuzda tahsilatları biz yaparız: vadesi gelen dönemde kayıtlı karttan 3D Secure&apos;suz (üye işyeri başlatımlı) çekim yapılır, sonuç webhook ile bildirilir.</p>
      <Endpoint method="POST" path="/v1/recurring" />
      <CodeTabs
        title="Aylık plan"
        snippets={[
          {
            lang: "curl", label: "cURL",
            code: `curl ${A}/v1/recurring \\
  -H "Authorization: Bearer pgw_test_..." \\
  -H "Content-Type: application/json" \\
  -d '{
    "cardId": "card_01J...",
    "amount": 14990,
    "description": "Pro üyelik",
    "interval": "month",
    "intervalCount": 1,
    "startAt": "2026-10-01T09:00:00+03:00",
    "maxRuns": 12,
    "maxRetries": 3,
    "retryHours": 24
  }'`,
          },
        ]}
      />
      <Table
        head={["Alan", "Açıklama"]}
        rows={[
          [<code key="1">interval, intervalCount</code>, "day | week | month | year ve çarpanı (ör. 3 + month = üç ayda bir). Aylık planlarda gün korunur; 31'inde başlayan plan kısa aylarda ayın son günü çekilir."],
          [<code key="2">startAt</code>, "İlk tahsilat zamanı; boşsa hemen (1 dakika içinde)."],
          [<code key="3">maxRuns</code>, "Toplam tahsilat sayısı; boşsa iptal edilene kadar sürer. Ulaşıldığında plan completed olur."],
          [<code key="4">maxRetries, retryHours</code>, "Başarısız dönemde yeniden deneme sayısı ve aralığı (varsayılan 3 kez, 24 saat). Bitince plan past_due olur."],
        ]}
      />
      <Table
        head={["Uç", "Açıklama"]}
        rows={[
          [<code key="1">GET /v1/recurring</code>, "Liste (?status=, customerRef=, cardId=)."],
          [<code key="2">GET /v1/recurring/{"{id}"}</code>, "Plan, kart ve son denemeler (runs)."],
          [<code key="3">PATCH /v1/recurring/{"{id}"}</code>, "Tutar, açıklama, kart (cardId) veya maxRuns güncelle; sonraki tahsilattan geçerli."],
          [<code key="4">POST /v1/recurring/{"{id}"}/pause</code>, "Duraklat."],
          [<code key="5">POST /v1/recurring/{"{id}"}/resume</code>, "Sürdür; past_due plan hemen yeniden denenir."],
          [<code key="6">POST /v1/recurring/{"{id}"}/cancel</code>, "Kalıcı iptal."],
        ]}
      />
      <Callout kind="tip" title="Çifte çekim olmaz">
        <p>Her deneme kendine özgü bir idempotency anahtarıyla yapılır. Sonucu belirsiz kalan (zaman aşımı) tahsilat yeniden çekilmez; mutabakatla kesinleşmesi beklenir.</p>
      </Callout>

      <h2 id="webhook">Webhook olayları</h2>
      <p>
        <code>recurring.payment_succeeded</code>, <code>recurring.payment_failed</code>, <code>recurring.past_due</code> ve <code>recurring.completed</code> olaylarında <code>data</code> planı, <code>paymentId</code> ve varsa <code>error</code> alanını içerir.
        Tahsilatın kendisi için ayrıca <code>payment.captured</code> / <code>payment.failed</code> olayları da gönderilir (<code>metadata.recurringId</code> ile).
      </p>
    </>
  );
}
