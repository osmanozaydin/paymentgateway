import type { Metadata } from "next";
import { Code } from "@/components/code-tabs";
import { Callout, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Kimlik doğrulama", alternates: { canonical: "/docs/authentication" } };

export default function Page() {
  return (
    <>
      <PageHead eyebrow="Başlarken" title="Kimlik doğrulama" lead="API istekleri Bearer API anahtarıyla yetkilendirilir. Anahtarın türü isteğin test mi canlı mı olduğunu belirler." />

      <h2 id="base">Temel adres</h2>
      <Code title="Base URL">{`https://api.paymentgateway.com.tr`}</Code>
      <p>Tüm istek ve yanıtlar <code>application/json</code> (UTF-8). Yalnızca HTTPS kabul edilir.</p>

      <h2 id="openapi">OpenAPI şeması</h2>
      <p>
        API&apos;nin tamamı OpenAPI 3.1 biçiminde tanımlıdır: <a href="/openapi.yaml">/openapi.yaml</a>. Postman, Insomnia ya da Swagger UI&apos;a içe aktarabilir,
        <code>openapi-generator</code> gibi araçlarla istediğiniz dilde istemci üretebilirsiniz. Hazır istemciler için <a href="/docs/sdk">SDK&apos;lar</a> sayfasına bakın.
      </p>
      <Code title="İstemci üretme">{`npx @openapitools/openapi-generator-cli generate \
  -i https://paymentgateway.com.tr/openapi.yaml -g go -o ./pgw-client`}</Code>

      <h2 id="anahtar">API anahtarları</h2>
      <Code title="Authorization başlığı">{`Authorization: Bearer pgw_test_9f3c...`}</Code>
      <Table
        head={["Önek", "Mod", "Davranış"]}
        rows={[
          [<code key="a">pgw_test_</code>, "test", "Yalnızca ortamı test olan POS hesaplarına yönlenir; canlı kartlar bankalara ulaşmaz."],
          [<code key="b">pgw_live_</code>, "live", "Yalnızca canlı hesaplara yönlenir. Gerçek para hareketi olur."],
        ]}
      />
      <ul>
        <li>Anahtarlar panelde <b>Geliştirici → API anahtarları</b> altından oluşturulur ve iptal edilir. Değer yalnızca oluşturma anında gösterilir.</li>
        <li>Anahtarlar sunucu tarafında saklanmalıdır; tarayıcıya veya mobil uygulamaya gömmeyin.</li>
        <li>Sızıntıdan şüphelenirseniz anahtarı hemen iptal edin; yenisi oluşturulabilir.</li>
      </ul>

      <h2 id="idempotency">Idempotency</h2>
      <p>
        Ödeme oluştururken <code>Idempotency-Key</code> başlığı gönderin (en fazla 128 karakter). Aynı anahtarla gelen ikinci istek yeni ödeme yaratmaz; ilk isteğin ödemesini döndürür.
        Ağ zaman aşımı sonrasında güvenle yeniden deneyebilmenizin yolu budur — <b>sipariş numaranızı anahtar olarak kullanmanız önerilir</b>.
      </p>
      <Callout kind="tip">
        <p>Aynı anda gelen iki eşzamanlı istek de tek ödeme üretir: anahtar veritabanı düzeyinde benzersizdir.</p>
      </Callout>

      <h2 id="limit">İstek sınırı</h2>
      <p>
        Aşırı istek <code>429</code> ve <code>rate_limited</code> koduyla reddedilir. Yeniden denemelerde üstel geri çekilme uygulayın.
      </p>

      <h2 id="hata">Kimlik hataları</h2>
      <Table
        head={["HTTP", "code", "Anlamı"]}
        rows={[
          ["401", <code key="1">unauthorized</code>, "Başlık yok, anahtar geçersiz ya da iptal edilmiş."],
          ["403", <code key="2">forbidden</code>, "Anahtarın bu işlem için yetkisi yok."],
        ]}
      />
    </>
  );
}
