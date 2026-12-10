import type { Metadata } from "next";
import Link from "next/link";
import { ArrowRight, ArrowUpRight } from "lucide-react";
import { CodeTabs } from "@/components/code-tabs";
import { urls } from "@/lib/site";

export const metadata: Metadata = {
  title: "Açık kaynak",
  description: "PaymentGateway Apache 2.0 lisanslı açık kaynak koddur. Docker Compose ile kendi sunucunuza kurun; kart verisi altyapınızdan çıkmasın.",
  alternates: { canonical: "/acik-kaynak" },
};

const install = `git clone ${urls.github}.git
cd paymentgateway/deploy/selfhost
./setup.sh
docker compose up -d --build`;

const repo: [string, string][] = [
  ["backend/cmd/api", "Ödeme API'si, ödeme sayfası, webhook ve mutabakat işçileri"],
  ["backend/cmd/sso", "OpenID Connect kimlik sunucusu"],
  ["backend/internal/vpos", "Banka ve ödeme kuruluşu bağlayıcıları, ortak sözleşme"],
  ["backend/internal/api/routing", "Kural motoru, komisyon tabloları, onay oranı"],
  ["backend/internal/api/risk", "Risk kuralları ve hız sınırları"],
  ["apps/console", "Üye işyeri ve yönetim paneli (Next.js)"],
  ["apps/site", "Bu site ve dokümantasyon"],
  ["deploy/selfhost", "Docker Compose, Caddy, kurulum betiği"],
];

export default function Page() {
  return (
    <>
      <section className="wrap pb-16 pt-16 lg:pt-24">
        <div className="grid gap-14 lg:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]">
          <div>
            <p className="eyebrow">Açık kaynak · Apache 2.0</p>
            <h1 className="display mt-6 text-[46px] leading-[1.03] sm:text-[64px]">Ödeme altyapınızın kaynak kodu sizde olsun.</h1>
            <p className="mt-7 max-w-[54ch] text-[18px] leading-relaxed text-muted">
              paymentgateway.com.tr bulutunda çalışan kodun tamamı açık. Kendi sunucunuza kurduğunuzda işlem sınırı, paket ya da lisans ücreti yoktur; kart verisi
              ve kayıtlar altyapınızdan çıkmaz.
            </p>
            <div className="mt-9 flex flex-wrap gap-3">
              <a href={urls.github} className="btn btn-primary" rel="noopener">GitHub&apos;da incele <ArrowUpRight size={17} /></a>
              <Link href="/docs/self-hosting" className="btn btn-ghost">Kurulum rehberi</Link>
            </div>
          </div>
          <div className="min-w-0 lg:pt-12">
            <CodeTabs title="Kurulum" snippets={[{ lang: "sh", label: "Dört komutta kurulum", code: install }]} />
            <p className="mt-3 text-[13.5px] text-muted">Linux, Docker 24+, bir alan adı. Ayrıntılar kurulum rehberinde.</p>
          </div>
        </div>
      </section>

      <section className="border-y border-line bg-surface2/60">
        <div className="wrap grid gap-10 py-20 lg:grid-cols-[260px_minmax(0,1fr)]">
          <div className="eyebrow pt-2">Ne zaman hangisi?</div>
          <div className="grid gap-10 md:grid-cols-2">
            <div className="border-t pt-6" style={{ borderColor: "var(--line-strong)" }}>
              <h2 className="text-[22px] font-semibold tracking-tight">Kendi sunucunuz</h2>
              <ul className="mt-5 space-y-3 text-[15px] leading-relaxed text-muted">
                <li>PCI DSS sertifikasyonu olan ya da almayı planlayan ekipler</li>
                <li>Kart verisinin şirket dışına çıkmaması gereken kurumlar</li>
                <li>Çok yüksek hacimde işlem yapan, maliyeti sabitlemek isteyenler</li>
                <li>Bağlayıcıları ve kuralları koduyla değiştirmek isteyenler</li>
              </ul>
            </div>
            <div className="border-t pt-6" style={{ borderColor: "var(--line-strong)" }}>
              <h2 className="text-[22px] font-semibold tracking-tight">paymentgateway.com.tr</h2>
              <ul className="mt-5 space-y-3 text-[15px] leading-relaxed text-muted">
                <li>Sunucu ve veritabanı işletmek istemeyen ekipler</li>
                <li>Bugün entegre olup yarın canlıya çıkmak isteyenler</li>
                <li>Günlük işlem sayısına göre öngörülebilir aylık ücret</li>
                <li>Güncelleme, yedek ve izleme dahil</li>
              </ul>
              <Link href="/fiyatlandirma" className="mt-6 inline-flex items-center gap-1.5 font-medium text-brand">Bulut fiyatları <ArrowRight size={16} /></Link>
            </div>
          </div>
        </div>
      </section>

      <section className="wrap py-20">
        <div className="grid gap-10 lg:grid-cols-[260px_minmax(0,1fr)]">
          <div className="eyebrow pt-2">Depo yapısı</div>
          <div>
            <h2 className="display max-w-[22ch] text-[36px] leading-[1.08] sm:text-[44px]">Go ile yazılmış tek bir monorepo.</h2>
            <p className="mt-5 max-w-[62ch] text-[16.5px] leading-relaxed text-muted">
              Arka uç Go ve PostgreSQL, panel ve site Next.js. Her banka bağlayıcısı aynı arayüzü uygular ve sahte bir HTTP istemcisiyle test edilir; yeni bir
              sağlayıcı eklemek tek bir paket yazmak demektir.
            </p>
            <table className="mt-10 w-full text-left text-[14.5px]">
              <tbody>
                {repo.map(([p, d]) => (
                  <tr key={p} className="border-b border-line align-top">
                    <td className="w-[44%] py-3 pr-6 font-mono text-[13px]">{p}</td>
                    <td className="py-3 text-muted">{d}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      </section>

      <section className="wrap">
        <div className="grid gap-10 border-t pt-12 lg:grid-cols-[260px_minmax(0,1fr)]" style={{ borderColor: "var(--line-strong)" }}>
          <div className="eyebrow pt-2">Katkı</div>
          <div className="grid gap-8 md:grid-cols-3">
            {[
              ["Hata bildirin", "Bir bankanın beklenmedik yanıtı ya da dokümandaki bir eksik: issue açın, mümkünse maskelenmiş istek/yanıt örneğiyle.", `${urls.github}/issues`],
              ["Bağlayıcı ekleyin", "Listede olmayan bir banka ya da ödeme kuruluşuyla çalışıyorsanız CONTRIBUTING.md'deki bağlayıcı rehberiyle başlayın.", `${urls.github}/blob/main/CONTRIBUTING.md`],
              ["Güvenlik", "Açıkları herkese açık issue olarak değil, GitHub'ın özel güvenlik bildirimi kanalıyla iletin (SECURITY.md).", `${urls.github}/blob/main/SECURITY.md`],
            ].map(([t, d, h]) => (
              <a key={t} href={h} className="group block" rel="noopener">
                <h3 className="flex items-center gap-1.5 text-[16px] font-semibold">
                  {t} <ArrowUpRight size={15} className="text-muted group-hover:text-brand" />
                </h3>
                <p className="mt-2 text-[14.5px] leading-relaxed text-muted">{d}</p>
              </a>
            ))}
          </div>
        </div>
      </section>
    </>
  );
}
