import type { Metadata } from "next";
import Link from "next/link";
import { Code } from "@/components/code-tabs";
import { Callout, PageHead, Table } from "@/components/doc-ui";
import { urls } from "@/lib/site";

export const metadata: Metadata = { title: "Kendi sunucunuza kurulum", alternates: { canonical: "/docs/self-hosting" } };

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Kendi sunucunuzda"
        title="Kurulum"
        lead="PaymentGateway'in tamamı Apache 2.0 lisanslı açık kaynak koddur. Bulut sürümünde çalışan API, kimlik sunucusu ve panel aynen kendi sunucunuzda da çalışır."
      />

      <p>
        Kaynak kodu <a href={urls.github}>GitHub&apos;da</a>. Bu rehber tek bir Linux sunucuda Docker Compose ile kurulumu anlatır: veritabanı, API, kimlik
        sunucusu (SSO), yönetim paneli, otomatik TLS sertifikası ve günlük yedek dahil.
      </p>

      <h2 id="bulut-farki">Bulut sürümünden farkı</h2>
      <Table
        head={["", "paymentgateway.com.tr", "Kendi sunucunuz"]}
        rows={[
          ["Banka ve ödeme kuruluşu entegrasyonları", "Tümü", "Tümü"],
          ["Yönlendirme, failover, risk kuralları, kart kasası", "Var", "Var"],
          ["Paketler ve günlük işlem sınırı", "Var", "Yok, sınırsız"],
          ["Abonelik faturalandırması", "Var", "Yok"],
          ["Sunucu, yedek, güncelleme", "Bizde", "Sizde"],
          ["PCI DSS sorumluluğu", "Paylaşımlı", "Tamamen sizde"],
        ]}
      />
      <p>
        Fark tek bir ortam değişkeniyle belirlenir: <code>PGW_EDITION=selfhosted</code> (varsayılan). Bu sürümde abonelik, paket ve fatura ekranları panelde
        görünmez, ödemelere kota uygulanmaz.
      </p>

      <h2 id="gereksinimler">Gereksinimler</h2>
      <ul>
        <li>Linux sunucu (Ubuntu 22.04+ ya da Debian 12 önerilir), en az 2 vCPU, 4 GB RAM, 20 GB disk</li>
        <li>Docker Engine 24+ ve Docker Compose v2</li>
        <li>Bir alan adı ve beş alt alan için DNS kaydı: <code>sso</code>, <code>api</code>, <code>pay</code>, <code>panel</code>, <code>admin</code></li>
        <li>Dışarıya açık 80 ve 443 portları (sertifika için)</li>
        <li>Sabit bir çıkış IP adresi. Bankaların çoğu sanal POS isteklerini yalnızca tanımlı IP&apos;lerden kabul eder.</li>
      </ul>

      <h2 id="kurulum">Adım adım</h2>
      <h3>1. Kodu indirin</h3>
      <Code title="sunucuda">{`git clone ${urls.github}.git
cd paymentgateway/deploy/selfhost`}</Code>

      <h3>2. Yapılandırmayı oluşturun</h3>
      <p>
        <code>setup.sh</code> alan adınızı ve iki e-posta adresini sorar, veritabanı parolası, şifreleme anahtarı ve oturum sırlarını rastgele üretip{" "}
        <code>.env</code> dosyasına yazar.
      </p>
      <Code title="sunucuda">{`./setup.sh`}</Code>
      <Callout kind="warn" title=".env dosyasını yedekleyin">
        <p>
          <code>PGW_MASTER_KEYS</code> kaybolursa veritabanındaki POS şifreleri ve kayıtlı kartlar çözülemez. Bu dosyayı sunucunun dışında, güvenli bir
          parola kasasında saklayın.
        </p>
      </Callout>

      <h3>3. DNS</h3>
      <p>Beş alt alanın A kaydını sunucunun IP adresine yönlendirin (ya da tek bir joker kayıt: <code>*.odeme.ornek.com</code>).</p>

      <h3>4. Başlatın</h3>
      <Code title="sunucuda">{`docker compose up -d --build
docker compose ps`}</Code>
      <p>
        İlk derleme birkaç dakika sürer. Servisler açılırken veritabanı şemaları otomatik oluşturulur; Caddy sertifikaları alır. Tüm servisler{" "}
        <code>healthy</code> olduğunda kurulum tamamdır.
      </p>

      <h3>5. İlk giriş</h3>
      <ol>
        <li>
          <code>https://admin.&lt;alanadınız&gt;</code> adresine gidin, <code>.env</code> dosyasındaki <code>ADMIN_EMAIL</code> ve <code>ADMIN_PASSWORD</code> ile giriş
          yapın. Yönetici hesapları için iki adımlı doğrulama zorunludur; ilk girişte kurulum ekranı açılır.
        </li>
        <li>Yönetim panelinden bir üye işyeri oluşturun ya da <code>https://panel.&lt;alanadınız&gt;</code> üzerinden kayıt olun.</li>
        <li>
          Üye işyeri panelinde sanal POS hesabınızı ekleyip test ödemesi alın. Buradan sonrası bulut sürümüyle aynıdır:{" "}
          <Link href="/docs">Hızlı başlangıç</Link>.
        </li>
      </ol>

      <h2 id="mimari">Neler çalışıyor?</h2>
      <Table
        head={["Servis", "Görev", "Port (iç)"]}
        rows={[
          [<code key="1">db</code>, "PostgreSQL 16. pgw_api ve pgw_sso adında iki veritabanı", "5432"],
          [<code key="2">sso</code>, "OpenID Connect kimlik sunucusu: kayıt, giriş, iki adımlı doğrulama, roller", "8081"],
          [<code key="3">api</code>, "Ödeme API'si, hazır ödeme sayfası (pay.), webhook ve mutabakat işçileri", "8080"],
          [<code key="4">console</code>, "Üye işyeri paneli (panel.) ve yönetim paneli (admin.)", "3000"],
          [<code key="5">caddy</code>, "TLS sonlandırma ve yönlendirme", "80, 443"],
          [<code key="6">backup</code>, "Günlük pg_dump, ./backups altına", "—"],
        ]}
      />
      <p>
        Kendi ters vekil sunucunuzu (nginx, Traefik, bulut yük dengeleyici) kullanacaksanız <code>caddy</code> servisini kaldırıp bu üç servisi aynı alt alan
        adlarıyla yayınlamanız yeterlidir. Vekil sunucunun <code>X-Forwarded-For</code> başlığını eklediğinden emin olun; risk kuralları ve oran sınırları
        müşteri IP&apos;sini buradan okur.
      </p>

      <h2 id="sonraki">Sonraki adımlar</h2>
      <ul>
        <li><Link href="/docs/self-hosting/yapilandirma">Yapılandırma: tüm ortam değişkenleri</Link></li>
        <li><Link href="/docs/self-hosting/isletim">Güncelleme, yedekten dönüş ve anahtar değiştirme</Link></li>
        <li><Link href="/docs/providers">Bankanızın hangi işlemleri desteklediği</Link></li>
      </ul>
    </>
  );
}
