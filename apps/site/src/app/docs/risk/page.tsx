import type { Metadata } from "next";
import { Code } from "@/components/code-tabs";
import { Callout, Endpoint, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Risk kuralları", alternates: { canonical: "/docs/risk" } };

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Platform"
        title="Risk kuralları"
        lead="Bir ödeme bankaya gitmeden önce risk kurallarınızdan geçer. Kural ödemeyi engelleyebilir ya da 3D Secure'u zorunlu kılabilir."
      />

      <h2 id="nasil">Nasıl değerlendirilir?</h2>
      <ol>
        <li>Kart BIN tablosundan çözülür (marka, kart türü, yurt içi/dışı).</li>
        <li>Aktif kurallar <b>öncelik sırasıyla</b> (küçük sayı önce) denenir. Koşulları ve varsa hız sınırı tutan ilk kural uygulanır.</li>
        <li>
          <code>block</code>: ödeme kaydı <code>failed</code> durumunda oluşturulur, hata türü <code>risk</code>, kodu <code>RISK_BLOCKED</code> olur. Sağlayıcıya istek
          gönderilmez ve işlem günlük paket kotasından düşülmez.
        </li>
        <li>
          <code>require_3ds</code>: ödeme 3D Secure ile başlatılır (<code>secure: false</code> gönderilmiş olsa bile). Kayıtlı kartla yapılan tekrarlayan
          tahsilatlarda müşteri ortamda olmadığı için 3D yapılamaz; bu durumda kural engelleme gibi davranır.
        </li>
      </ol>
      <p>Engellenen ödemede hata nesnesi kuralın adını taşır:</p>
      <Code title="Engellenen ödeme">{`{
  "id": "pay_01J9...",
  "status": "failed",
  "error": {
    "kind": "risk",
    "code": "RISK_BLOCKED",
    "message": "Risk kuralı nedeniyle engellendi: Kart başına hız sınırı"
  }
}`}</Code>
      <p>Her kuralın kaç kez tetiklendiği ve en son ne zaman tetiklendiği panelde ve kural listesinde görünür.</p>

      <h2 id="kosullar">Koşullar</h2>
      <p>Boş bırakılan koşul &quot;fark etmez&quot; demektir; dolu olan tüm koşullar birlikte sağlanmalıdır. Koşulsuz bir engelleme kuralı kaydedilemez.</p>
      <Table
        head={["Alan", "Değer", "Örnek"]}
        rows={[
          [<code key="1">bins</code>, "Kart numarası öneki, 6–8 hane", <code key="1e">[&quot;454360&quot;, &quot;52693512&quot;]</code>],
          [<code key="2">ips</code>, "Tek IP ya da CIDR bloğu", <code key="2e">[&quot;203.0.113.7&quot;, &quot;198.51.100.0/24&quot;]</code>],
          [<code key="3">emails</code>, "Tam adres ya da @alanadi", <code key="3e">[&quot;@gecici-posta.com&quot;]</code>],
          [<code key="4">origins</code>, "domestic, foreign", ""],
          [<code key="5">brands</code>, "visa, mastercard, troy, amex", ""],
          [<code key="6">cardTypes</code>, "credit, debit, prepaid", ""],
          [<code key="7">currencies</code>, "TRY, USD, EUR, GBP", ""],
          [<code key="8">minAmount / maxAmount</code>, "Kuruş cinsinden tutar aralığı", <code key="8e">500000</code>],
        ]}
      />
      <p>
        IP ve e-posta, ödeme isteğindeki <code>customer.ip</code> ve <code>customer.email</code> alanlarından okunur. Hazır ödeme sayfasında IP otomatik
        doldurulur; API ile ödeme alıyorsanız bu alanları göndermeniz kuralların işlemesi için gereklidir.
      </p>

      <h2 id="hiz">Hız sınırı (velocity)</h2>
      <p>
        Bir kurala hız sınırı eklerseniz, koşullar tutsa bile kural ancak aynı anahtarla pencere içinde daha önce en az <code>max</code> ödeme denemesi
        yapılmışsa tetiklenir. Başarılı ve başarısız denemelerin hepsi sayılır; test ve canlı mod ayrı sayılır.
      </p>
      <Table
        head={["key", "Neye göre sayılır"]}
        rows={[
          [<code key="1">card</code>, "Aynı kart (BIN + son 4 hane)"],
          [<code key="2">ip</code>, "Aynı müşteri IP adresi"],
          [<code key="3">email</code>, "Aynı müşteri e-postası (büyük/küçük harf duyarsız)"],
        ]}
      />
      <Code title="Aynı karttan 10 dakikada 3'ten fazla deneme: engelle">{`{
  "name": "Kart başına hız sınırı",
  "priority": 10,
  "active": true,
  "action": "block",
  "conditions": {},
  "velocity": { "key": "card", "max": 3, "windowMinutes": 10 }
}`}</Code>
      <Callout kind="tip" title="Sayaç hatası ödemeyi durdurmaz">
        <p>Hız sınırı sayılırken veritabanı hatası olursa kural uygulanmaz ve ödeme devam eder. Risk katmanı arıza durumunda satış kaybettirmez.</p>
      </Callout>

      <h2 id="api">API</h2>
      <p>Kurallar panelde <b>Risk Kuralları</b> sayfasından yönetilir. Aynı işlemler oturum açmış kullanıcı için API&apos;de de vardır:</p>
      <Endpoint method="GET" path="/v1/me/risk/rules" note="isabet sayısı ve son tetiklenme zamanıyla" />
      <Endpoint method="POST" path="/v1/me/risk/rules" />
      <Endpoint method="PUT" path="/v1/me/risk/rules/{id}" />
      <Endpoint method="DELETE" path="/v1/me/risk/rules/{id}" />
      <p>Kural değişiklikleri denetim kaydına yazılır. Kurallar ödeme sırasında 15 saniye önbelleklenir; değişiklik en geç bu süre içinde devreye girer.</p>

      <h2 id="ornekler">Sık kullanılan kurallar</h2>
      <Table
        head={["Amaç", "Kural"]}
        rows={[
          ["Yabancı kartlarda dolandırıcılığı azaltmak", "origins: foreign → require_3ds"],
          ["Yüksek tutarlı ödemeleri doğrulatmak", "minAmount: 500000 → require_3ds"],
          ["Kart deneme (card testing) saldırısı", "velocity card, max 3 / 10 dk → block"],
          ["Tek IP'den toplu deneme", "velocity ip, max 10 / 60 dk → block"],
          ["Bilinen kötü BIN veya alan adı", "bins / emails → block"],
        ]}
      />
    </>
  );
}
