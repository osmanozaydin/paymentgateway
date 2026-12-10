import type { Metadata } from "next";
import Link from "next/link";
import { CodeTabs, Code } from "@/components/code-tabs";
import { Callout, PageHead } from "@/components/doc-ui";
import { createPayment } from "@/lib/samples";
import { urls } from "@/lib/site";

export const metadata: Metadata = { title: "Hızlı başlangıç", alternates: { canonical: "/docs" } };

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Başlarken"
        title="Hızlı başlangıç"
        lead="Hesabınızı açın, bir sanal POS bağlayın ve ilk test ödemenizi API ile alın. Tüm süreç birkaç dakika sürer."
      />

      <h2 id="adimlar">1. Hesap ve üye işyeri</h2>
      <p>
        <a href={urls.panel}>Panelden</a> kayıt olun. Kayıt, ayrı bir kimlik sistemi olan <a href={urls.sso}>SSO</a> üzerinden yapılır; ilk girişte
        üye işyeriniz (tenant) oluşturulur. Ekibinizi rol vererek davet edebilirsiniz.
      </p>

      <h2 id="pos">2. Sanal POS hesabınızı ekleyin</h2>
      <p>
        Panel → <b>Sanal POS&apos;lar</b> → <b>Yeni hesap</b>. Sağlayıcıyı seçin; her sağlayıcı kendi kimlik alanlarını ister (ör. Garanti için
        terminal ve üye işyeri numaraları, iyzico için apiKey/secretKey). Ortamı <code>test</code> olarak seçip bankanızın size verdiği
        <b> test</b> bilgilerini girin, ardından <b>Doğrula</b>&apos;ya basın.
      </p>
      <p>
        Komisyon tablosunu doldurun: borç/kredi kartı ve 1–12 taksit için oranlar. <b>Boş bırakılan hücre, o taksit/kart türünün kapalı olduğu anlamına gelir</b>;
        yönlendirme motoru bu hesabı o ödeme için aday saymaz.
      </p>

      <h2 id="anahtar">3. API anahtarı alın</h2>
      <p>
        Panel → <b>Geliştirici</b> → <b>API anahtarları</b>. <code>pgw_test_</code> ile başlayan anahtar yalnızca test ortamındaki POS hesaplarınıza, <code>pgw_live_</code> ile
        başlayan anahtar canlı hesaplarınıza yönlenir. Anahtar yalnızca oluşturulduğunda bir kez gösterilir.
      </p>

      <h2 id="odeme">4. İlk ödeme</h2>
      <p>Tutarlar <b>kuruş</b> cinsinden tamsayıdır: 159,90 TL için <code>15990</code>. Varsayılan olarak ödeme 3D Secure ile başlatılır.</p>
      <CodeTabs snippets={createPayment} title="POST /v1/payments" />
      <p>3D Secure gerektiğinde yanıt şu biçimde gelir:</p>
      <Code title="201 Created">{`{
  "id": "pay_01J8X...",
  "object": "payment",
  "status": "requires_action",
  "amount": 15990,
  "currency": "TRY",
  "installment": 3,
  "secure": true,
  "provider": { "code": "garanti", "accountId": "acc_..." },
  "nextAction": {
    "type": "three_ds",
    "kind": "form",
    "method": "POST",
    "action": "https://bank.example/3d",
    "fields": { "...": "..." }
  }
}`}</Code>
      <p>
        Müşteriyi <code>nextAction</code> ile bankaya yönlendirin; doğrulama sonrası müşteri <code>returnUrl</code>&apos;e döner. Ayrıntılar için{" "}
        <Link href="/docs/3d-secure">3D Secure akışı</Link>.
      </p>

      <Callout kind="warn" title="Kart verisi ve PCI kapsamı">
        <p>
          Kart numarasını kendi sunucunuzdan API&apos;ye göndermek sizi PCI DSS kapsamına sokar. Kart bilgisi toplamak istemiyorsanız{" "}
          <Link href="/docs/checkout">hazır ödeme sayfasını</Link> kullanın: oturum oluşturur, müşteriyi yönlendirirsiniz; kart girişi bizim sayfamızda yapılır.
        </p>
      </Callout>

      <h2 id="sonraki">Sonraki adımlar</h2>
      <ul>
        <li><Link href="/docs/authentication">Kimlik doğrulama ve idempotency</Link></li>
        <li><Link href="/docs/webhooks">Webhook kurulumu</Link> — sonucu sunucunuzda güvenle öğrenin</li>
        <li><Link href="/docs/operations">İade, iptal ve ön provizyon kapama</Link></li>
        <li><Link href="/docs/routing">Yönlendirme kuralları ve komisyon</Link></li>
      </ul>
    </>
  );
}
