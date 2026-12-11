import type { Metadata } from "next";
import { Check, Minus } from "lucide-react";
import { Callout, PageHead } from "@/components/doc-ui";
import { groupLabels, loadProviders, type Capability } from "@/lib/site";

export const metadata: Metadata = { title: "Sağlayıcı matrisi", alternates: { canonical: "/docs/providers" } };
// Derleme sırasında API erişilebilir olmayabilir; katalog çalışma anında okunur (fetch önbelleği 5 dk).
export const dynamic = "force-dynamic";

const cols: { cap: Capability; label: string }[] = [
  { cap: "sale", label: "Nonsecure" },
  { cap: "sale3d", label: "3D satış" },
  { cap: "preauth", label: "Ön prov." },
  { cap: "postauth", label: "Kapama" },
  { cap: "cancel", label: "İptal" },
  { cap: "refund", label: "İade" },
  { cap: "search", label: "Sorgu" },
  { cap: "pointsSale", label: "Puan satış" },
  { cap: "pointsRefund", label: "Puan iade" },
  { cap: "pointsInquiry", label: "Puan sorgu" },
  { cap: "insuranceSale", label: "Sigorta" },
  { cap: "wallet", label: "Google/Apple Pay" },
];

export default async function Page() {
  const providers = await loadProviders();
  return (
    <>
      <PageHead
        eyebrow="Platform"
        title="Sağlayıcı matrisi"
        lead="Hangi banka ve ödeme kuruluşunun hangi işlemleri desteklediği. Bu tablo canlı sistemden okunur; yeni sağlayıcılar eklendikçe kendiliğinden güncellenir."
      />

      {!providers ? (
        <Callout kind="warn" title="Liste şu an yüklenemedi">
          <p>Sağlayıcı kataloğuna erişilemedi. Lütfen birkaç dakika sonra tekrar deneyin.</p>
        </Callout>
      ) : (
        <>
          <div className="tablewrap my-6">
            <table className="min-w-[860px]">
              <thead>
                <tr>
                  <th>Sağlayıcı</th>
                  <th>Tür</th>
                  <th>Taksit</th>
                  {cols.map((c) => (
                    <th key={c.cap} className="text-center">{c.label}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {providers.map((p) => (
                  <tr key={p.code}>
                    <td className="!text-ink">
                      <span className="mr-2 inline-block h-2.5 w-2.5 rounded-full align-middle" style={{ background: p.color ?? "var(--brand)" }} aria-hidden />
                      <b className="font-semibold">{p.name}</b>
                      <div className="mt-0.5 font-mono text-[11.5px] text-muted">{p.code}</div>
                    </td>
                    <td>{groupLabels[p.group]}</td>
                    <td>{p.maxInstallment > 1 ? `1–${p.maxInstallment}` : "Tek çekim"}</td>
                    {cols.map((c) => {
                      const has = p.capabilities.includes(c.cap);
                      return (
                        <td key={c.cap} className="text-center">
                          {has ? <Check size={17} className="mx-auto text-ok" aria-label="Destekleniyor" /> : <Minus size={15} className="mx-auto text-line" aria-label="Desteklenmiyor" />}
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="text-[13.5px]">{providers.length} sağlayıcı listeleniyor.</p>
        </>
      )}

      <h2 id="notlar">Bilmeniz gerekenler</h2>
      <ul>
        <li>
          <b>Puan işlemleri</b> yalnızca bankanın belgelediği yöntemi olan sağlayıcılarda açıktır. Puan desteği olmayan bir sağlayıcıda puanlı ödeme isteği açık bir hatayla reddedilir;
          asla sessizce puansız işlenmez.
        </li>
        <li>3D ödemelerinde her sağlayıcının 3D modeli farklıdır; farkları platform saklar, siz yalnızca <a href="/docs/3d-secure">nextAction</a> uygularsınız.</li>
        <li>Her sağlayıcı kendi kimlik alanlarını ister (apiKey, clientId, merchantId + şifre …); panel doğru alanları gösterir ve kaydettiğinizde şifreler.</li>
        <li>Listede olmayan bir NestPay/PayFlex tabanlı banka için ilgili &quot;Diğer&quot; seçeneğiyle API adreslerini kendiniz girerek bağlanabilirsiniz.</li>
        <li>
          <b>PayTR</b> ve <b>Tosla</b> gibi tahsilatı 3D adımında kendisi tamamlayan kuruluşlarda sonuç, müşterinin geri dönüşüne güvenilmeden kuruluşta sorgulanarak
          doğrulanır; bu sürede ödeme <code>pending</code> görünebilir. PayTR için mağaza panelinizdeki <b>Bildirim URL</b> alanına{" "}
          <code>https://api.paymentgateway.com.tr/v1/notify/paytr</code> adresini girin.
        </li>
        <li>
          <b>Ödeal</b>, <b>Lidio</b> ve <b>HalkÖde</b> gibi 3D dönüşünü imzasız ileten kuruluşlarda sonuç, dönüş verisine değil kuruluşun durum sorgusuna (ya da
          tamamlama çağrısına) göre belirlenir. <b>VakıfPayS</b> ve <b>ZiraatPay</b>, Paratika ile aynı (Payten) altyapıyı kullanır; kimlik alanları aynıdır.
        </li>
        <li>
          <b>Uluslararası</b> grubundaki <b>Stripe</b> ve <b>Adyen</b>, Türkiye dışındaki bir şirket hesabıyla çalışır ve kart numarasının API&apos;ye doğrudan
          gönderilebilmesi için hesabınızda ham kart verisi (raw card data, PCI DSS SAQ D) yetkisinin açılmasını gerektirir. Stripe taksit desteklemez; Adyen&apos;de
          kapama, iptal ve iade asenkron kabul edilir.
        </li>
        <li>
          Bankaların canlı ortamına özel uçlar ve yetkiler üye işyeri sözleşmenize bağlıdır. Yeni bir hesabı canlıya almadan önce panelde <b>Doğrula</b> ve test ortamında bir deneme yapın.
        </li>
      </ul>
    </>
  );
}
