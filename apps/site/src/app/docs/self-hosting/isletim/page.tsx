import type { Metadata } from "next";
import { Code } from "@/components/code-tabs";
import { Callout, PageHead } from "@/components/doc-ui";
import { urls } from "@/lib/site";

export const metadata: Metadata = { title: "Güncelleme, yedek ve anahtarlar", alternates: { canonical: "/docs/self-hosting/isletim" } };

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Kendi sunucunuzda"
        title="Güncelleme, yedek ve anahtarlar"
        lead="Kurulumu ayakta tutmak için bilmeniz gereken işler: sürüm yükseltme, yedekten dönüş, şifreleme anahtarını değiştirme ve izleme."
      />

      <h2 id="guncelleme">Güncelleme</h2>
      <p>
        Sürümler <a href={`${urls.github}/releases`}>GitHub Releases</a> sayfasında değişiklik notlarıyla yayımlanır. Veritabanı değişiklikleri servis açılırken
        otomatik uygulanır ve yalnızca ileri yönlüdür; güncellemeden önce yedek alın.
      </p>
      <Code title="deploy/selfhost içinde">{`# önce elle bir yedek
docker compose exec backup sh -c 'pg_dump -h db -U pgw -Fc pgw_api > /backups/pgw_api-elle.dump'
docker compose exec backup sh -c 'pg_dump -h db -U pgw -Fc pgw_sso > /backups/pgw_sso-elle.dump'

git fetch --tags
git checkout v1.4.0          # ya da: git pull
docker compose up -d --build`}</Code>
      <p>
        Kapsayıcılar yeniden oluşturulurken birkaç saniyelik kesinti olur; yoğun saatler dışında güncelleyin. 3D Secure dönüşü bekleyen ödemelerin durumu
        veritabanında tutulduğu için kaybolmaz.
      </p>

      <h2 id="yedek">Yedekler</h2>
      <p>
        <code>backup</code> servisi her gün iki veritabanının <code>pg_dump</code> çıktısını <code>deploy/selfhost/backups</code> klasörüne yazar ve{" "}
        <code>BACKUP_KEEP_DAYS</code> günden eskileri siler. Bu klasörü düzenli olarak sunucu dışına (S3, başka bir sunucu) kopyalayın. Yedekler şifreli
        alanları şifreli hâliyle içerir; geri dönebilmek için <code>.env</code> dosyasındaki anahtarlar da gerekir.
      </p>
      <h3>Yedekten dönüş</h3>
      <Code title="deploy/selfhost içinde">{`docker compose stop api sso console
docker compose exec db dropdb -U pgw pgw_api
docker compose exec db createdb -U pgw pgw_api
docker compose exec -T db pg_restore -U pgw -d pgw_api < backups/pgw_api-20261201-030000.dump
# pgw_sso için aynı adımlar
docker compose start sso api console`}</Code>

      <h2 id="anahtar">Şifreleme anahtarını değiştirme</h2>
      <p>
        <code>PGW_MASTER_KEYS</code> bir anahtar halkasıdır. Yeni anahtar eklediğinizde eski kayıtlar eski anahtarla okunmaya devam eder, yeni kayıtlar yeni
        anahtarla yazılır. Bu yüzden eski anahtarı halkadan <b>asla</b> çıkarmayın.
      </p>
      <Code title="anahtar ekleme">{`openssl rand -hex 32
# .env:
PGW_MASTER_KEYS=1:<eski anahtar>,2:<yeni anahtar>
PGW_MASTER_KEY_CURRENT=2

docker compose up -d sso api`}</Code>
      <Callout kind="warn" title="Anahtar sızdıysa">
        <p>
          Yeni anahtar eklemek eski verileri yeniden şifrelemez. Anahtarın ele geçirildiğinden şüpheleniyorsanız POS kimlik bilgilerini bankanızdan yeniletip
          panelde güncelleyin; kart kasasındaki kayıtlar için müşterilerden kartlarını yeniden kaydetmelerini isteyin.
        </p>
      </Callout>

      <h2 id="izleme">İzleme</h2>
      <ul>
        <li>
          Sağlık uçları: <code>https://api.&lt;alanadı&gt;/healthz</code> ve <code>https://sso.&lt;alanadı&gt;/healthz</code>. Harici bir çalışma süresi izleyicisine
          bağlayın.
        </li>
        <li>Loglar JSON biçimindedir: <code>docker compose logs -f api</code>. Bir log toplayıcıya (Loki, Elastic) yönlendirilebilir.</li>
        <li>Yönetim panelindeki <b>İzleme</b> ekranı sağlayıcı bazında onay oranını, gecikmeyi ve teknik hataları gösterir.</li>
      </ul>

      <h2 id="pci">PCI DSS</h2>
      <p>
        Kart numarasını API&apos;ye kendi sunucunuzdan gönderiyor ya da kart kasasını kullanıyorsanız bu kurulum kart verisi işleyen bir sistemdir ve PCI DSS
        kapsamındadır. Yazılım kart verisini şifreler ve loglamaz, ancak sunucu güvenliği, erişim denetimi, ağ ayrımı ve denetim süreçleri işletenin
        sorumluluğundadır. Kapsamı daraltmak için hazır ödeme sayfasını kullanın ve yalnızca ödeme sayfası ile API&apos;yi internete açın.
      </p>

      <h2 id="destek">Destek ve katkı</h2>
      <p>
        Hata bildirimleri ve özellik istekleri için <a href={`${urls.github}/issues`}>GitHub Issues</a>. Güvenlik açıklarını herkese açık issue olarak değil,
        depodaki <code>SECURITY.md</code> dosyasında anlatılan yolla bildirin. Yeni bir banka ya da ödeme kuruluşu eklemek için <code>CONTRIBUTING.md</code>{" "}
        dosyasındaki bağlayıcı rehberine bakın.
      </p>
    </>
  );
}
