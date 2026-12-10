import type { Metadata } from "next";
import Link from "next/link";
import { loadCompany } from "@/lib/site";

export const dynamic = "force-dynamic";

export const metadata: Metadata = {
  title: "Gizlilik Politikası",
  description: "PaymentGateway.com.tr üzerinde topladığımız veriler, kullanım amaçları ve güvenlik önlemleri.",
  alternates: { canonical: "/gizlilik-politikasi" },
};

export default async function Page() {
  const c = await loadCompany();
  const title = c?.title || "PaymentGateway";
  return (
    <div className="wrap max-w-3xl py-14">
      <div className="doc">
        <span className="eyebrow">Yasal</span>
        <h1 className="mt-4">Gizlilik Politikası</h1>
        <p className="!mt-3">
          Bu politika, {title} olarak paymentgateway.com.tr, panel.paymentgateway.com.tr, pay.paymentgateway.com.tr ve api.paymentgateway.com.tr (birlikte &quot;Platform&quot;) üzerinden
          topladığımız verileri, bunları nasıl kullandığımızı ve koruduğumuzu açıklar. Kişisel verilerin işlenmesine ilişkin haklarınız için <Link href="/kvkk">KVKK Aydınlatma Metni</Link>&apos;ni
          okuyun.
        </p>

        <h2>1. Topladığımız veriler</h2>
        <ul>
          <li><strong>Hesap bilgileri:</strong> panelde oluşturduğunuz kullanıcı ve üye işyeri hesabına ait ad, e-posta, telefon, ticari unvan, vergi bilgileri.</li>
          <li><strong>Ödeme işlem verileri:</strong> tutar, para birimi, tarih, durum, kart BIN&apos;i, son 4 hane, marka ve tipi. Tam kart numarası yalnızca açıkça &quot;kartı kaydet&quot; seçildiğinde
            AES-256-GCM ile şifrelenerek saklanır; CVV hiçbir koşulda saklanmaz.</li>
          <li><strong>Kullanım verileri:</strong> API isteklerinin kaydı, oturum ve denetim (audit) günlükleri, IP adresi, tarayıcı bilgisi.</li>
          <li><strong>İletişim verileri:</strong> bizimle e-posta yoluyla iletişime geçtiğinizde paylaştığınız bilgiler.</li>
        </ul>
        <p>Platform üzerinde üçüncü taraf reklam veya analiz çerezleri kullanmıyoruz; ayrıntı için <Link href="/cerez-politikasi">Çerez Politikası</Link>&apos;na bakın.</p>

        <h2>2. Verileri nasıl kullanıyoruz</h2>
        <ul>
          <li>Hesabınızı oluşturmak, panele ve API&apos;ye erişiminizi sağlamak,</li>
          <li>Ödeme isteklerinizi ilgili banka/ödeme kuruluşuna yönlendirmek ve sonucu size bildirmek,</li>
          <li>Abonelik ücretlerini tahsil etmek ve faturalandırmak,</li>
          <li>Hesap güvenliğini sağlamak, dolandırıcılığı önlemek, hataları teşhis etmek,</li>
          <li>Yasal ve sözleşmesel yükümlülüklerimizi yerine getirmek,</li>
          <li>Destek taleplerinize yanıt vermek.</li>
        </ul>

        <h2>3. Verilerin paylaşılması</h2>
        <p>
          Ödeme bilgileriniz, işlemi gerçekleştirmek üzere sizin seçtiğiniz banka veya ödeme kuruluşuna iletilir; bu kuruluşlar kendi gizlilik politikaları kapsamında veri işler.
          Barındırma ve altyapı sağlayıcılarımızla yalnızca hizmetin sunulması için gerekli ölçüde veri paylaşılır. Yasal zorunluluk olmadıkça verileriniz üçüncü taraflara satılmaz.
        </p>

        <h2>4. Güvenlik önlemleri</h2>
        <ul>
          <li>Kart numaraları AES-256-GCM ile, sürümlü ana anahtarlarla şifrelenir; CVV hiçbir zaman saklanmaz veya loglanmaz.</li>
          <li>Sanal POS kimlik bilgileri (banka API anahtarları vb.) şifreli saklanır.</li>
          <li>Tüm bağlantılar HTTPS/TLS ile şifrelenir; hazır ödeme sayfası nonce&apos;lı bir İçerik Güvenlik Politikası (CSP) ile korunur.</li>
          <li>Panel erişimi çok faktörlü kimlik doğrulama (2FA) ile desteklenir; personel erişimi rol bazlı yetkilendirmeyle sınırlıdır.</li>
          <li>Hassas işlemler denetim (audit) kaydına geçirilir.</li>
        </ul>

        <h2>5. Saklama süresi</h2>
        <p>
          Verileriniz, hesabınız aktif olduğu sürece ve ilgili mevzuatta (vergi, muhasebe, ödeme hizmetleri) öngörülen süreler boyunca saklanır. Hesabınızın kapatılmasını talep etmeniz
          halinde, yasal saklama yükümlülüğü bulunmayan veriler silinir.
        </p>

        <h2>6. Haklarınız</h2>
        <p>
          Kişisel verilerinize erişim, düzeltme, silme ve itiraz haklarınız için <Link href="/kvkk">KVKK Aydınlatma Metni</Link>&apos;ndeki başvuru yöntemini kullanabilirsiniz.
        </p>

        <h2>7. Değişiklikler</h2>
        <p>Bu politikayı güncelleyebiliriz; önemli değişiklikler panelden veya e-posta ile bildirilir. Güncel sürüm her zaman bu sayfada yayınlanır.</p>

        <h2>8. İletişim</h2>
        <p>
          Sorularınız için <Link href="/iletisim">İletişim</Link> sayfasındaki bilgileri kullanabilirsiniz{c?.email ? <> veya doğrudan <a href={`mailto:${c.email}`}>{c.email}</a> adresine yazabilirsiniz</> : null}.
        </p>
      </div>
    </div>
  );
}
