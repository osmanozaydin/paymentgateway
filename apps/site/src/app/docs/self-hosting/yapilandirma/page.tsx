import type { Metadata } from "next";
import { Code } from "@/components/code-tabs";
import { Callout, PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Yapılandırma", alternates: { canonical: "/docs/self-hosting/yapilandirma" } };

export default function Page() {
  return (
    <>
      <PageHead
        eyebrow="Kendi sunucunuzda"
        title="Yapılandırma"
        lead="Kurulum deploy/selfhost/.env dosyasıyla yapılandırılır. Değişiklikten sonra docker compose up -d ile servisleri yeniden başlatın."
      />

      <h2 id="zorunlu">Zorunlu değişkenler</h2>
      <p><code>setup.sh</code> bunların hepsini doldurur.</p>
      <Table
        head={["Değişken", "Açıklama"]}
        rows={[
          [<code key="1">DOMAIN</code>, "Ana alan adı. Servisler sso., api., pay., panel. ve admin. alt alanlarında yayınlanır."],
          [<code key="2">ACME_EMAIL</code>, "Let's Encrypt hesabı ve sertifika uyarıları için e-posta."],
          [<code key="3">ADMIN_EMAIL / ADMIN_PASSWORD</code>, "İlk yönetici hesabı. Yalnızca hiç yönetici yokken kullanılır; sonradan değiştirmek etkisizdir."],
          [<code key="4">PG_PASSWORD</code>, "PostgreSQL parolası."],
          [<code key="5">PGW_MASTER_KEYS</code>, <>Şifreleme anahtar halkası, <code>id:64-hex</code> biçiminde, virgülle ayrılmış. POS kimlik bilgileri, kart kasası ve 2FA sırları bununla şifrelenir.</>],
          [<code key="6">PGW_MASTER_KEY_CURRENT</code>, "Yeni yazımlarda kullanılacak anahtarın kimliği."],
          [<code key="7">CONSOLE_PANEL_SECRET / CONSOLE_ADMIN_SECRET</code>, "Panelin kimlik sunucusundaki OAuth istemci sırları."],
          [<code key="8">SESSION_SECRET</code>, "Panel oturum çerezinin şifreleme anahtarı (en az 32 bayt, base64)."],
        ]}
      />

      <h2 id="istege-bagli">İsteğe bağlı</h2>
      <Table
        head={["Değişken", "Varsayılan", "Açıklama"]}
        rows={[
          [<code key="1">EGRESS_IP</code>, "—", "Sunucunuzun çıkış IP adresi. Panelde, IP tanımı isteyen bankaların notlarında gösterilir."],
          [<code key="2">SMTP_HOST, SMTP_PORT, SMTP_MODE</code>, "—", <>E-posta sunucusu. <code>SMTP_MODE</code>: <code>starttls</code>, <code>tls</code> (465) ya da <code>none</code>.</>],
          [<code key="3">SMTP_USER, SMTP_PASS, SMTP_FROM</code>, "—", "SMTP kimlik bilgileri ve gönderen adresi."],
          [<code key="4">REQUIRE_EMAIL_VERIFICATION</code>, "false", "Yeni kayıtlarda e-posta doğrulaması. SMTP tanımlıysa açmanız önerilir."],
          [<code key="5">REGISTER_LIMIT_PER_HOUR</code>, "5", "Bir IP adresinden saatte açılabilecek hesap sayısı. 0 sınırı kapatır."],
          [<code key="6">TURNSTILE_SITE_KEY, TURNSTILE_SECRET_KEY</code>, "—", "Kayıt formunda Cloudflare Turnstile bot doğrulaması."],
          [<code key="7">REQUIRE_STAFF_MFA</code>, "true", "Yönetici hesaplarında iki adımlı doğrulama zorunluluğu."],
          [<code key="8">BACKUP_KEEP_DAYS</code>, "14", "Günlük yedeklerin saklanma süresi."],
          [<code key="9">DOCS_URL</code>, "paymentgateway.com.tr", "Paneldeki dokümantasyon bağlantılarının gideceği adres."],
        ]}
      />

      <h2 id="ileri">İleri ayarlar</h2>
      <p>Bu değişkenler <code>docker-compose.yml</code> içinde ilgili servisin <code>environment</code> bölümüne eklenir.</p>
      <Table
        head={["Değişken", "Servis", "Varsayılan", "Açıklama"]}
        rows={[
          [<code key="1">PGW_PROVIDER_TIMEOUT</code>, "api", "25s", "Banka/ödeme kuruluşu isteklerinin zaman aşımı."],
          [<code key="2">PGW_RATE_LIMIT_RPS / _BURST</code>, "api, sso", "200/400, 50/100", "IP başına istek sınırı."],
          [<code key="3">PGW_DB_MAX_CONNS</code>, "api, sso", "30, 15", "Veritabanı bağlantı havuzu."],
          [<code key="4">PGW_TRUSTED_PROXIES</code>, "api, sso", "1", "İstemci IP'si okunurken güvenilecek vekil sunucu sayısı."],
          [<code key="5">PGW_LOG_LEVEL</code>, "api, sso", "info", "debug, info, warn, error."],
          [<code key="6">PGW_EDITION</code>, "api, console", "selfhosted", <><code>cloud</code> yalnızca paymentgateway.com.tr içindir: paketleri, kotayı ve abonelik tahsilatını açar.</>],
        ]}
      />

      <Callout kind="info" title="Kart numaraları loglanmaz">
        <p>Log seviyesi ne olursa olsun kart numarası, CVV ve POS şifreleri loglara yazılmaz.</p>
      </Callout>

      <h2 id="ornek">Örnek .env</h2>
      <Code title="deploy/selfhost/.env">{`DOMAIN=odeme.ornek.com
ACME_EMAIL=ops@ornek.com
ADMIN_EMAIL=admin@ornek.com
ADMIN_PASSWORD=…
PG_PASSWORD=…
PGW_MASTER_KEYS=1:6f1c…(64 hex)
PGW_MASTER_KEY_CURRENT=1
CONSOLE_PANEL_SECRET=…
CONSOLE_ADMIN_SECRET=…
SESSION_SECRET=…
EGRESS_IP=203.0.113.10
SMTP_HOST=smtp.ornek.com
SMTP_PORT=587
SMTP_MODE=starttls
SMTP_USER=no-reply@ornek.com
SMTP_PASS=…
SMTP_FROM=PaymentGateway <no-reply@ornek.com>
REQUIRE_EMAIL_VERIFICATION=true`}</Code>
    </>
  );
}
