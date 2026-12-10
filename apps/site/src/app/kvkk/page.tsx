import type { Metadata } from "next";
import Link from "next/link";
import { loadCompany } from "@/lib/site";

export const dynamic = "force-dynamic";

export const metadata: Metadata = {
  title: "KVKK Aydınlatma Metni",
  description: "6698 sayılı Kişisel Verilerin Korunması Kanunu kapsamında aydınlatma metni.",
  alternates: { canonical: "/kvkk" },
};

const v = (s?: string) => (s && s.trim() ? s : "—");

export default async function Page() {
  const c = await loadCompany();
  const title = c?.title || "PaymentGateway";
  return (
    <div className="wrap max-w-3xl py-14">
      <div className="doc">
        <span className="eyebrow">Yasal</span>
        <h1 className="mt-4">KVKK Aydınlatma Metni</h1>
        <p className="!mt-3">
          Bu metin, 6698 sayılı Kişisel Verilerin Korunması Kanunu (&quot;KVKK&quot;) uyarınca, {title} (&quot;Sağlayıcı&quot;) tarafından veri sorumlusu sıfatıyla işlenen kişisel verileriniz
          hakkında sizi bilgilendirmek amacıyla hazırlanmıştır.
        </p>

        <h2>1. Veri sorumlusu</h2>
        <p>
          {title}{c?.address ? `, ${c.address}` : ""}{c?.taxOffice || c?.taxNumber ? ` (vergi dairesi/no: ${v(c?.taxOffice)} / ${v(c?.taxNumber)})` : ""}
          {c?.mersis ? `, MERSİS: ${c.mersis}` : ""} bu aydınlatma metni kapsamında veri sorumlusudur.
        </p>

        <h2>2. İşlenen kişisel veri kategorileri</h2>
        <ul>
          <li><strong>Kimlik ve iletişim bilgileri:</strong> panel kullanıcılarının ad, e-posta, telefon bilgileri.</li>
          <li><strong>Hesap ve işlem bilgileri:</strong> üye işyeri firma bilgileri, API kullanım kayıtları, oturum ve denetim (audit) kayıtları.</li>
          <li><strong>Ödeme işlem bilgileri:</strong> tutar, tarih, işlem durumu, kartın ilk 6 / son 4 hanesi, kart markası ve tipi. Tam kart numarası ve CVV, açıkça onay verilip kart kaydedilmediği sürece saklanmaz; kaydedilen kart numaraları AES-256 ile şifrelenir, CVV hiçbir koşulda saklanmaz.</li>
          <li><strong>İşlem güvenliği bilgileri:</strong> IP adresi, tarayıcı bilgisi, oturum kayıtları, hatalı giriş denemeleri.</li>
        </ul>

        <h2>3. İşleme amaçları</h2>
        <ul>
          <li>Üye işyerlerine sanal POS orkestrasyon hizmetinin sunulması, ödeme işlemlerinin yürütülmesi ve bankalara/ödeme kuruluşlarına iletilmesi,</li>
          <li>Hesap güvenliğinin sağlanması, dolandırıcılık ve kötüye kullanımın önlenmesi,</li>
          <li>Yasal yükümlülüklerin (vergi, muhasebe, finansal düzenlemeler) yerine getirilmesi,</li>
          <li>Müşteri destek taleplerinin yanıtlanması,</li>
          <li>Abonelik sözleşmesinin kurulması ve ifası.</li>
        </ul>

        <h2>4. Hukuki sebep</h2>
        <p>
          Kişisel verileriniz; bir sözleşmenin kurulması veya ifasıyla doğrudan ilgili olması, hukuki yükümlülüğün yerine getirilmesi, ilgili kişinin temel hak ve özgürlüklerine zarar
          vermemek kaydıyla veri sorumlusunun meşru menfaati ve gerektiğinde açık rızanız hukuki sebeplerine dayanılarak işlenmektedir.
        </p>

        <h2>5. Aktarım</h2>
        <p>
          Ödeme işlemlerini gerçekleştirmek amacıyla, seçtiğiniz sanal POS hesabına ait banka veya ödeme kuruluşuna işlem bilgileri iletilir. Barındırma ve altyapı hizmeti aldığımız
          tedarikçilerle, yalnızca hizmetin verilmesi için gerekli ölçüde ve gizlilik yükümlülükleri altında veri paylaşılabilir. Yasal zorunluluk halinde yetkili kamu kurumlarıyla paylaşım yapılır.
          Verileriniz açık rızanız veya yukarıdaki sebepler dışında üçüncü taraflara pazarlama amacıyla satılmaz veya kiralanmaz.
        </p>

        <h2>6. Saklama süresi</h2>
        <p>
          Kişisel verileriniz, işleme amacının gerektirdiği süre boyunca ve ilgili mevzuatta (vergi, muhasebe, ödeme hizmetleri mevzuatı) öngörülen zamanaşımı süreleri kadar saklanır;
          bu sürelerin sonunda silinir, yok edilir veya anonim hale getirilir.
        </p>

        <h2>7. Haklarınız</h2>
        <p>KVKK&apos;nın 11. maddesi uyarınca bize başvurarak:</p>
        <ul>
          <li>Kişisel verinizin işlenip işlenmediğini öğrenme,</li>
          <li>İşlenmişse buna ilişkin bilgi talep etme,</li>
          <li>İşlenme amacını ve amacına uygun kullanılıp kullanılmadığını öğrenme,</li>
          <li>Yurt içinde/yurt dışında aktarıldığı üçüncü kişileri bilme,</li>
          <li>Eksik/yanlış işlenmişse düzeltilmesini isteme,</li>
          <li>KVKK&apos;nın 7. maddesindeki şartlar oluştuğunda silinmesini/yok edilmesini isteme,</li>
          <li>Yapılan işlemlerin, verilerin aktarıldığı üçüncü kişilere bildirilmesini isteme,</li>
          <li>Münhasıran otomatik sistemlerle analiz sonucu aleyhinize bir sonucun ortaya çıkmasına itiraz etme,</li>
          <li>Kanuna aykırı işleme nedeniyle zarara uğramanız hâlinde zararın giderilmesini talep etme haklarına sahipsiniz.</li>
        </ul>

        <h2>8. Başvuru yöntemi</h2>
        <p>
          Yukarıdaki haklarınızı kullanmak için kimliğinizi tevsik edici belgelerle birlikte{" "}
          {c?.email ? <a href={`mailto:${c.email}`}>{c.email}</a> : "iletişim bilgilerimiz aydınlatma metnine henüz eklenmedi"} adresine yazılı olarak başvurabilirsiniz.
          Başvurunuz, niteliğine göre en geç 30 (otuz) gün içinde ücretsiz olarak sonuçlandırılır. Ayrıntılı iletişim bilgileri <Link href="/iletisim">İletişim</Link> sayfasındadır.
        </p>

        <p className="!mt-10 text-sm">
          Ödeme verilerinizin nasıl korunduğu hakkında daha fazla bilgi için <Link href="/gizlilik-politikasi">Gizlilik Politikası</Link> ve{" "}
          <Link href="/docs/cards">kart saklama dokümantasyonuna</Link> bakabilirsiniz.
        </p>
      </div>
    </div>
  );
}
