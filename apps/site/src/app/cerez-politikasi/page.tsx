import type { Metadata } from "next";
import Link from "next/link";

export const metadata: Metadata = {
  title: "Çerez Politikası",
  description: "PaymentGateway.com.tr ve panelde kullanılan çerezler.",
  alternates: { canonical: "/cerez-politikasi" },
};

export default function Page() {
  return (
    <div className="wrap max-w-3xl py-14">
      <div className="doc">
        <span className="eyebrow">Yasal</span>
        <h1 className="mt-4">Çerez Politikası</h1>
        <p className="!mt-3">
          Platformumuz, reklam veya üçüncü taraf analiz amaçlı çerez kullanmaz. Yalnızca hizmetin çalışması için zorunlu, aşağıdaki çerezleri kullanırız.
        </p>

        <h2>1. Zorunlu çerezler</h2>
        <table>
          <thead>
            <tr><th>Çerez</th><th>Amaç</th><th>Süre</th></tr>
          </thead>
          <tbody>
            <tr><td><code>pgw_session</code></td><td>Panelde ve hesap yönetiminde (sso.paymentgateway.com.tr) oturumunuzu açık tutar.</td><td>Oturum / en fazla 30 gün (&quot;beni hatırla&quot;)</td></tr>
            <tr><td><code>pgw_csrf</code></td><td>Formların yalnızca kendi sayfalarımızdan gönderilmesini sağlar (CSRF koruması).</td><td>Oturum</td></tr>
            <tr><td><code>pgw_theme</code></td><td>Panelde seçtiğiniz açık/koyu tema tercihini hatırlar.</td><td>1 yıl</td></tr>
          </tbody>
        </table>
        <p>Bu çerezler olmadan panele giriş yapamaz veya oturumunuzu sürdüremezsiniz; bu nedenle açık rıza gerektiren isteğe bağlı çerez kategorisinde değildir.</p>

        <h2>2. Hazır ödeme sayfası</h2>
        <p>
          pay.paymentgateway.com.tr adresindeki hazır ödeme sayfası, yalnızca o oturuma özel, dışarıdan okunamayan bir tekil oturum belirteci kullanır; kalıcı bir izleme çerezi bırakmaz.
        </p>

        <h2>3. Çerezleri nasıl kontrol edersiniz</h2>
        <p>
          Tarayıcınızın ayarlarından çerezleri silebilir veya engelleyebilirsiniz; ancak zorunlu çerezleri engellemeniz panele giriş yapmanızı imkânsız kılar. Analiz veya reklam çerezimiz
          olmadığı için ayrıca bir çerez tercih paneli sunmuyoruz.
        </p>

        <h2>4. Değişiklikler</h2>
        <p>İleride bir analiz aracı eklersek bu sayfa güncellenir ve gerekli onay mekanizması eklenir.</p>

        <p className="!mt-10 text-sm">
          Kişisel verilerin işlenmesi hakkında ayrıntılı bilgi için <Link href="/kvkk">KVKK Aydınlatma Metni</Link>&apos;ni ve <Link href="/gizlilik-politikasi">Gizlilik Politikası</Link>&apos;nı
          inceleyebilirsiniz.
        </p>
      </div>
    </div>
  );
}
