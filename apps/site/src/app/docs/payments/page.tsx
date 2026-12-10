import type { Metadata } from "next";
import Link from "next/link";
import { CodeTabs, Code } from "@/components/code-tabs";
import { Callout, Endpoint, PageHead, Table } from "@/components/doc-ui";
import { createPayment } from "@/lib/samples";

export const metadata: Metadata = { title: "Ödeme oluşturma", alternates: { canonical: "/docs/payments" } };

export default function Page() {
  return (
    <>
      <PageHead eyebrow="API" title="Ödeme oluşturma" lead="Tek uç nokta; satış, ön provizyon, 3D'li/3D'siz ve puanlı ödemelerin hepsini başlatır. Hangi POS'un kullanılacağına yönlendirme motoru karar verir." />

      <Endpoint method="POST" path="/v1/payments" note="Idempotency-Key desteklenir" />
      <CodeTabs snippets={createPayment} title="Ödeme oluştur" />

      <h2 id="alanlar">İstek alanları</h2>
      <Table
        head={["Alan", "Tür", "Açıklama"]}
        rows={[
          [<code key="1">amount</code>, "integer", <>Zorunlu. Kuruş cinsinden tutar (<code>15990</code> = 159,90). Sıfırdan büyük olmalı.</>],
          [<code key="2">currency</code>, "string", <><code>TRY</code> (varsayılan), <code>USD</code>, <code>EUR</code>, <code>GBP</code>.</>],
          [<code key="3">installment</code>, "integer", <>1–12. Varsayılan 1 (tek çekim). Seçilen POS hesabında o taksit açık olmalı.</>],
          [<code key="4">kind</code>, "string", <><code>sale</code> (varsayılan) ya da <code>preauth</code> (ön provizyon; sonradan <Link href="/docs/operations">kapatılır</Link>).</>],
          [<code key="5">secure</code>, "boolean", <>Varsayılan <code>true</code> (3D Secure). <code>false</code> ise 3D&apos;siz (nonsecure) satış; hesabınızın politikası buna izin vermelidir.</>],
          [<code key="6">card</code>, "object", <><code>number</code>, <code>expMonth</code> (01–12), <code>expYear</code> (2 veya 4 hane), <code>cvv</code>, <code>holder</code>. Luhn ve son kullanma tarihi doğrulanır.</>],
          [<code key="7">merchantOrderId</code>, "string", "Sizin sipariş numaranız (en fazla 64 karakter). Listelemede aranabilir."],
          [<code key="8">description</code>, "string", "Serbest açıklama."],
          [<code key="9">customer</code>, "object", <><code>email</code>, <code>name</code>, <code>phone</code>, <code>ip</code>. Müşteri IP&apos;sini iletmeniz önerilir (bazı bankalar zorunlu tutar); verilmezse istek yapan IP kullanılır.</>],
          [<code key="10">returnUrl</code>, "string", "3D sonrası müşterinin döneceği https adresi (test modunda http de olur)."],
          [<code key="11">points</code>, "object", <><code>{"{ amount }"}</code>: kuruş karşılığı puan kullanımı. Yalnızca puan satışı destekleyen sağlayıcılarda. Vakıfbank ve QNB'de puanla ödeme 3D'siz yapılır (<code>secure: false</code>) ve tutarın tamamı puanla ödenir (<code>points.amount = amount</code>, tek çekim, TL).</>],
          [<code key="14">insurance</code>, "object", <><code>{"{ cardFirst8, cardLast4, identityNumber }"}</code>: sigorta sektörü tahsilatı. <code>card</code> yerine gönderilir; kartın yalnızca ilk 8 ve son 4 hanesi ile kart sahibinin TCKN/YKN (11) ya da VKN (10) numarası kullanılır. 3D'siz, yalnızca TL ve satış. Şu an Vakıfbank (Sigorta) hesabıyla çalışır; bankadan bu yetkinin tanımlanması gerekir.</>],
          [<code key="12">metadata</code>, "object", "Ödemeye iliştirilen serbest JSON; webhook ve yanıtlarda geri döner."],
          [<code key="13">accountId</code>, "string", "Verilirse yönlendirme atlanır ve doğrudan bu POS hesabı kullanılır."],
        ]}
      />

      <h2 id="yanit">Yanıt</h2>
      <p>Başarılı oluşturma <code>201</code> döner; ödemenin durumu <code>status</code> alanındadır.</p>
      <Code title="Tahsil edilmiş ödeme (3D'siz)">{`{
  "id": "pay_01J8X...",
  "object": "payment",
  "mode": "test",
  "status": "captured",
  "kind": "sale",
  "amount": 15990,
  "currency": "TRY",
  "installment": 3,
  "capturedAmount": 15990,
  "refundedAmount": 0,
  "secure": false,
  "merchantOrderId": "1001",
  "provider": { "code": "garanti", "accountId": "acc_..." },
  "authCode": "123456",
  "rrn": "412345678901",
  "card": { "bin": "411111", "last4": "1111", "brand": "visa", "type": "credit", "issuer": "garanti", "origin": "domestic" },
  "commission": { "rate": 2.49, "amount": 398, "net": 15592 },
  "createdAt": "2026-03-02T09:14:22Z",
  "completedAt": "2026-03-02T09:14:23Z"
}`}</Code>

      <Table
        head={["HTTP", "Durum", "Anlamı"]}
        rows={[
          ["201", <code key="a">captured / authorized / requires_action / pending</code>, "Ödeme oluşturuldu; durum alanına bakın."],
          ["402", <code key="b">declined / failed</code>, <>Banka reddetti veya uygun POS bulunamadı. <code>error</code> alanı nedeni içerir.</>],
          ["422", <code key="c">validation_failed</code>, <>Alan doğrulaması: <code>error.details</code> alan → mesaj haritasıdır.</>],
        ]}
      />

      <Callout kind="info" title="Yanıtı belirsiz kalan ödemeler">
        <p>
          Bankadan yanıt alınamazsa (zaman aşımı gibi) ödeme <code>pending</code> kalır ve <b>başka bir POS&apos;a asla yönlendirilmez</b>: sistem önce bankada ödemeyi sorgular; sonuç
          bulunursa kesinleştirir, bulunamazsa reddedilmiş sayar. Kesinleşene kadar webhook&apos;u bekleyin ya da{" "}
          <Link href="/docs/operations#query">sorgu ucunu</Link> kullanın. Aynı siparişi kendiniz yeniden göndermeyin — <code>Idempotency-Key</code> kullanın.
        </p>
      </Callout>

      <h2 id="listele">Ödemeleri listeleme ve okuma</h2>
      <Endpoint method="GET" path="/v1/payments/{id}" note="ödeme + denemeler + işlem hareketleri" />
      <Endpoint method="GET" path="/v1/payments" note="filtreli liste" />
      <Table
        head={["Sorgu parametresi", "Açıklama"]}
        rows={[
          [<code key="1">status</code>, "captured, declined, refunded ..."],
          [<code key="2">provider</code>, "Sağlayıcı kodu (ör. garanti)"],
          [<code key="3">issuer</code>, "Kartı çıkaran banka anahtarı"],
          [<code key="4">q</code>, "Sipariş no, ödeme no, son 4 hane vb. arama"],
          [<code key="5">from</code> , <><code>to</code>: <code>YYYY-MM-DD</code> ya da RFC3339; <code>to</code> tarih ise gün sonu dahildir</>],
          [<code key="6">minAmount</code>, <><code>maxAmount</code> (kuruş)</>],
          [<code key="7">limit</code>, <><code>offset</code> ile sayfalama. Yanıt: <code>{"{ data: [...], total }"}</code></>],
        ]}
      />
      <p>Ödeme detayında her POS denemesi (<code>attempts</code>) ve her banka hareketi (<code>transactions</code>) görünür; failover ve mutabakat kararlarını buradan izleyebilirsiniz.</p>
    </>
  );
}
