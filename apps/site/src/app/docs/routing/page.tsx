import type { Metadata } from "next";
import { Code } from "@/components/code-tabs";
import { Callout, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Yönlendirme ve komisyon", alternates: { canonical: "/docs/routing" } };

export default function Page() {
  return (
    <>
      <PageHead eyebrow="Platform" title="Yönlendirme ve komisyon" lead="Bir ödemenin hangi POS hesabından, hangi sırayla denenmesi gerektiğini kural motoru belirler. Kurallar ve komisyon tabloları panelden yönetilir." />

      <h2 id="model">Nasıl karar verilir?</h2>
      <ol>
        <li>Kart <b>BIN</b> tablosundan çözülür: çıkaran banka, marka, kart türü (kredi/borç/ön ödemeli), yerli/yabancı.</li>
        <li>İşlemi yapabilecek <b>aday hesaplar</b> belirlenir: yetenek (3D, ön provizyon…), para birimi, 3D politikası, tutar limitleri ve <b>komisyon tablosu</b> uygun olmalı.</li>
        <li>Kurallar <b>öncelik sırasıyla</b> denenir; koşulları ödemeye uyan ilk kural seçilir. Uyan kural yoksa varsayılan sıralama kullanılır.</li>
        <li>Kuralın <b>adımları</b> aday listesini üretir; teknik hata olursa sıradaki adaya geçilir (failover).</li>
      </ol>

      <h2 id="kosullar">Kural koşulları</h2>
      <p>Boş bırakılan koşul &quot;fark etmez&quot; demektir.</p>
      <Table
        head={["Koşul", "Değerler"]}
        rows={[
          [<code key="1">issuers</code>, "Kartı çıkaran banka anahtarları: garanti, isbank, akbank, yapikredi …"],
          [<code key="2">cardTypes</code>, "credit, debit, prepaid"],
          [<code key="3">origins</code>, "domestic, foreign"],
          [<code key="4">brands</code>, "visa, mastercard, troy, amex …"],
          [<code key="5">currencies</code>, "TRY, USD, EUR, GBP"],
          [<code key="6">minAmount / maxAmount</code>, "Kuruş cinsinden tutar aralığı"],
          [<code key="7">minInstallment / maxInstallment</code>, "Taksit aralığı"],
        ]}
      />

      <h2 id="adimlar">Adımlar</h2>
      <Table
        head={["Adım", "Davranış"]}
        rows={[
          [<code key="1">issuer_bank</code>, "Kartı çıkaran bankanın kendi POS hesabı (varsa). Komisyon çoğu zaman en düşük olan seçenektir."],
          [<code key="2">account</code>, "Belirli bir hesap (accountId)."],
          [<code key="3">priority</code>, "Hesapların öncelik sırası (isteğe bağlı accountIds ile daraltılır)."],
          [<code key="4">lowest_cost</code>, "Ödemenin taksit/kart türü için tablodaki en düşük komisyonlu hesap."],
          [<code key="5">weighted</code>, "Hesap ağırlıklarına göre olasılıksal dağıtım (yük dengeleme)."],
          [<code key="6">success_rate</code>, "Son 24 saatteki onay oranı en yüksek hesap önce. Az işlemli hesaplar ortalamaya çekilir; eşitlikte komisyon belirler."],
        ]}
      />
      <h3 id="onay-orani">Onay oranına göre yönlendirme</h3>
      <p>
        <code>success_rate</code> adımı her hesabın son 24 saatteki satış ve 3D tamamlama denemelerini sayar: onaylananlar, banka retleri ve teknik
        hatalar. Kartın yetersiz bakiye gibi müşteri kaynaklı retleri de oranı etkiler, çünkü bankalar arasındaki fark çoğu zaman tam burada ortaya çıkar.
      </p>
      <p>
        Birkaç işlemlik bir geçmiş yanıltıcı olmasın diye oran, tüm hesaplarınızın ortalamasına doğru yumuşatılır (Bayes ortalaması, 20 işlemlik ağırlık).
        Yeni açılan bir POS ne en üste fırlar ne de dibe gömülür; işlem geldikçe gerçek oranına yaklaşır. İstatistikler bir dakika önbelleklenir.
        Panelde simülasyon yaptığınızda her adayın hesaplanan oranı görünür.
      </p>
      <Code title="Örnek kural">{`{
  "name": "Yerli kredi kartları",
  "priority": 20,
  "active": true,
  "conditions": { "origins": ["domestic"], "cardTypes": ["credit"] },
  "steps": [ { "type": "issuer_bank" }, { "type": "lowest_cost" } ],
  "failover": { "enabled": true, "maxAttempts": 3 }
}`}</Code>

      <h2 id="failover">Failover kuralları</h2>
      <p>Failover, para kaybı ve çifte çekim riskini önlemek için yalnızca <b>güvenli</b> durumlarda yapılır:</p>
      <Table
        head={["Durum", "Sonraki adaya geçilir mi?"]}
        rows={[
          ["Banka reddi (yetersiz bakiye, kart kısıtı…)", <b key="1">Hayır</b>],
          ["Yapılandırma hatası (yanlış kimlik bilgisi)", "Evet"],
          ["Bağlantı kurulamadı — istek bankaya hiç ulaşmadı", "Evet"],
          ["3D başlatılamadı (henüz para hareketi yok)", "Evet"],
          [<>İstek bankaya gitmiş olabilir ama yanıt gelmedi (zaman aşımı)</>, <><b key="2">Hayır</b> — önce bankada sorgulanır; bulunursa onaylanır, bulunamazsa reddedilir, belirsizse mutabakata bırakılır.</>],
        ]}
      />

      <h2 id="komisyon">Komisyon tabloları</h2>
      <p>Her POS hesabının kendi tablosu vardır: <b>kart türü × yerli/yabancı × taksit (1–12)</b> için yüzde oranı. Boş hücre &quot;bu kombinasyon kapalı&quot; demektir; motor o hesabı o ödeme için aday saymaz ve ödeme sayfası o taksiti sunmaz.</p>
      <p>Tahsil edilen ödemede uygulanan oran, komisyon tutarı ve net tutar ödeme nesnesinde (<code>commission</code>) tutulur; raporlar bu değerlerden üretilir.</p>

      <Callout kind="tip" title="Simülasyon">
        <p>Panel → <b>Yönlendirme → Simülasyon</b>: bir BIN, tutar ve taksit girin; hangi kuralın uyduğunu, hangi hesapların neden elendiğini ve nihai sırayı görün. Ödeme yapmaz.</p>
      </Callout>
    </>
  );
}
