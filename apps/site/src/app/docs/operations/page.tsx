import type { Metadata } from "next";
import { CodeTabs, Code } from "@/components/code-tabs";
import { Callout, Endpoint, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "İşlemler: kapama, iptal, iade, sorgu", alternates: { canonical: "/docs/operations" } };

const A = "https://api.paymentgateway.com.tr";

export default function Page() {
  return (
    <>
      <PageHead eyebrow="API" title="İşlemler" lead="Ödeme oluşturulduktan sonra yapılabilen işlemler. Hepsi ödemenin bağlı olduğu POS hesabı üzerinden bankaya iletilir; POS'un desteklemediği işlem açık bir hata döner." />

      <h2 id="capture">Ön provizyon kapama</h2>
      <Endpoint method="POST" path="/v1/payments/{id}/capture" />
      <p>
        Yalnızca <code>authorized</code> durumundaki ödemeler kapatılır. <code>amount</code> verilmezse tam tutar, verilirse (kuruş) ön provizyon tutarını aşmayan kısmi tutar tahsil edilir.
      </p>
      <CodeTabs
        title="Kapama"
        snippets={[
          { lang: "curl", label: "cURL", code: `curl -X POST ${A}/v1/payments/pay_01J.../capture \\\n  -H "Authorization: Bearer pgw_test_..." \\\n  -H "Content-Type: application/json" \\\n  -d '{ "amount": 12000 }'` },
          { lang: "node", label: "Node.js", code: `await fetch(\`${A}/v1/payments/\${id}/capture\`, {\n  method: "POST",\n  headers: { Authorization: \`Bearer \${key}\`, "Content-Type": "application/json" },\n  body: JSON.stringify({ amount: 12000 }),\n});` },
        ]}
      />

      <h2 id="cancel">İptal</h2>
      <Endpoint method="POST" path="/v1/payments/{id}/cancel" />
      <p>
        Tahsil edilmiş ya da ön provizyonu alınmış ödemeyi bankada geri alır. Bankalar iptali genellikle <b>aynı gün</b> kabul eder; gün sonu kesildikten sonra <b>iade</b> kullanın.
        Kısmen iade edilmiş ödemeler iptal edilemez.
      </p>

      <h2 id="refund">İade</h2>
      <Endpoint method="POST" path="/v1/payments/{id}/refund" />
      <p>
        <code>captured</code> ya da <code>partially_refunded</code> ödemelerde çalışır. <code>amount</code> verilmezse kalan tüm tutar iade edilir; verilirse iade edilebilir tutarı
        aşmamalıdır. Puanla yapılmış satışlarda puan iadesi bankada gerçekleşir.
      </p>
      <Code title="Örnek yanıt (200)">{`{
  "payment": { "id": "pay_01J...", "status": "partially_refunded", "capturedAmount": 15990, "refundedAmount": 5000 },
  "transaction": { "id": "txn_...", "type": "refund", "amount": 5000, "status": "approved", "rrn": "412345678902" }
}`}</Code>
      <Callout kind="info" title="Banka reddi">
        <p>
          Banka işlemi reddederse <code>422</code> ve <code>provider_declined</code> (ya da teknik hatada <code>provider_error</code>) döner; <code>error.details</code> içinde güncel
          <code> payment</code> ve <code>transaction</code> bulunur. Reddedilen iade ödemenin durumunu değiştirmez.
        </p>
      </Callout>

      <h2 id="query">Bankada sorgulama</h2>
      <Endpoint method="POST" path="/v1/payments/{id}/query" />
      <p>Ödemeyi POS hesabının bankasında canlı sorgular; kayıtlı durum ile bankadaki durumu birlikte döndürür. Bekleyen (<code>pending</code>) bir ödeme burada kesinleştirilir.</p>
      <Code title="Yanıt">{`{
  "payment": { "id": "pay_01J...", "status": "captured" },
  "bank": { "found": true, "state": "approved", "amount": 15990, "code": "00", "authCode": "123456", "rrn": "412345678901" }
}`}</Code>
      <Table
        head={["bank.state", "Anlamı"]}
        rows={[
          [<code key="1">approved</code>, "Bankada onaylı satış var."],
          [<code key="2">preauth</code>, "Ön provizyon açık, kapanmamış."],
          [<code key="3">cancelled / refunded / partially_refunded</code>, "Banka tarafında iptal/iade edilmiş."],
          [<code key="4">declined</code>, "Bankada reddedilmiş kayıt."],
          [<code key="5">unknown</code>, <><code>found: false</code> ise bankada kayıt yok; aksi halde sorgu yapılamadı (teknik hata).</>],
        ]}
      />

      <h2 id="points">Puan sorgulama</h2>
      <Endpoint method="POST" path="/v1/payments/points/inquiry" />
      <p>
        Kartın puan bakiyesini (Bonus, World, Maximum, …) sorgular; yalnızca puan sorgulamayı belgeleyen sağlayıcılarda çalışır (bkz. <a href="/docs/providers">sağlayıcı matrisi</a>).
        <code> accountId</code> verilmezse kart bankasına göre uygun hesap seçilir.
      </p>
      <Code title="İstek">{`{ "card": { "number": "4506349043524136", "expMonth": "12", "expYear": "2030", "cvv": "123", "holder": "ALI VELI" }, "currency": "TRY" }`}</Code>
      <Code title="Yanıt">{`{ "accountId": "acc_...", "providerCode": "garanti", "ok": true, "balances": [{ "name": "BNS", "value": "125.50", "amountMinor": 12550 }], "totalAmount": 12550 }`}</Code>

      <h2 id="durum">Hangi durumda hangi işlem?</h2>
      <Table
        head={["Ödeme durumu", "capture", "cancel", "refund"]}
        rows={[
          [<code key="1">authorized</code>, "✓", "✓", "—"],
          [<code key="2">captured</code>, "—", "✓ (iade yoksa)", "✓"],
          [<code key="3">partially_refunded</code>, "—", "—", "✓ (kalan tutar kadar)"],
          [<code key="4">refunded / cancelled / declined / failed</code>, "—", "—", "—"],
        ]}
      />
      <p>Geçersiz durumda işlem denenirse <code>409</code> ve <code>invalid_state</code> döner.</p>
    </>
  );
}
