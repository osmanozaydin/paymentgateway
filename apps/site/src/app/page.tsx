import Link from "next/link";
import { ArrowRight, ArrowUpRight } from "lucide-react";
import { CodeTabs } from "@/components/code-tabs";
import { PlanCards, PlansUnavailable } from "@/components/plan-cards";
import { capabilityLabels, groupLabels, loadPlans, loadProviders, urls, type Provider } from "@/lib/site";

// Katalog ve paketler çalışma anında API'den okunur (fetch önbelleği 1–5 dk).
export const dynamic = "force-dynamic";

const request = `curl https://api.paymentgateway.com.tr/v1/payments \\
  -H "Authorization: Bearer pgw_test_..." \\
  -H "Idempotency-Key: siparis-1001" \\
  -d '{
    "amount": 15990,
    "currency": "TRY",
    "installment": 3,
    "card": { "number": "4543...", "expMonth": "12",
              "expYear": "2030", "cvv": "000" },
    "returnUrl": "https://magaza.com/odeme/sonuc"
  }'`;

const response = `{
  "id": "pay_01J8X3T6...",
  "status": "requires_action",
  "amount": 15990,
  "installment": 3,
  "provider": { "code": "garanti", "accountId": "acc_ana" },
  "routing": { "rule": "Kendi bankası, yoksa en ucuz" },
  "nextAction": { "type": "three_ds", "kind": "form", ... }
}`;

const modules: { n: string; title: string; body: string; href: string }[] = [
  {
    n: "01",
    title: "Yönlendirme",
    body: "Kartı çıkaran bankanın POS'u, en düşük komisyon, son 24 saatin onay oranı ya da ağırlıklı dağıtım. Kuralları siz yazarsınız; panelde bir BIN ve tutarla sonucu önceden görürsünüz.",
    href: "/docs/routing",
  },
  {
    n: "02",
    title: "Failover, ama çifte çekimsiz",
    body: "Bağlantı kurulamadıysa sıradaki POS denenir. Banka yanıt vermeden zaman aşımı olduysa geçilmez: işlem önce bankada sorgulanır, sonuç kesinleşmeden ikinci çekim yapılmaz.",
    href: "/docs/routing#failover",
  },
  {
    n: "03",
    title: "Risk kuralları",
    body: "BIN, IP, e-posta ve kart kaynağına göre engelleme; kart, IP ve e-posta başına hız sınırı; belirli ödemelerde 3D Secure zorunluluğu. Engellenen istek bankaya hiç gitmez.",
    href: "/docs/risk",
  },
  {
    n: "04",
    title: "Kart kasası ve tekrarlayan ödeme",
    body: "Kart numarası AES-256-GCM ile şifrelenip saklanır, size yalnızca bir kart kimliği döner. Abonelik ve taksitli tahsilatları kayıtlı kartla planlayın.",
    href: "/docs/cards",
  },
  {
    n: "05",
    title: "Ödeme sayfası, linkler, JS SDK",
    body: "Kart bilgisini hiç görmeden tahsilat: barındırılan ödeme sayfası, paylaşılabilir ödeme linki ya da sayfanıza gömülen kart formu. Taksit seçenekleri karta göre canlı hesaplanır.",
    href: "/docs/checkout",
  },
  {
    n: "06",
    title: "Mutabakat, raporlar, webhook",
    body: "Sonucu belirsiz kalan işlemler arka planda bankada sorgulanıp kapatılır. Komisyon ve net tutar her işlemde hesaplanır; durum değişiklikleri HMAC imzalı webhook olarak gelir.",
    href: "/docs/webhooks",
  },
];

const flow = [
  { k: "İstek", v: "POST /v1/payments" },
  { k: "Risk", v: "kara liste, hız sınırı, 3D kararı" },
  { k: "BIN", v: "banka, marka, kredi/banka kartı, yurt içi/dışı" },
  { k: "Kural", v: "öncelik sırasıyla ilk uyan kural" },
  { k: "Adaylar", v: "komisyon tablosu ve yeteneğe uyan POS'lar" },
  { k: "Sağlayıcı", v: "3D, satış, failover, sorgu" },
];

function Section({ id, label, title, lead, children, tone }: { id?: string; label: string; title: React.ReactNode; lead?: React.ReactNode; children: React.ReactNode; tone?: "alt" }) {
  return (
    <section id={id} className={tone === "alt" ? "border-y border-line bg-surface2/60" : ""}>
      <div className="wrap py-24">
        <div className="grid gap-8 lg:grid-cols-[260px_minmax(0,1fr)]">
          <div className="eyebrow pt-2">{label}</div>
          <div>
            <h2 className="display max-w-[22ch] text-[38px] leading-[1.08] sm:text-[48px]">{title}</h2>
            {lead && <p className="mt-5 max-w-[62ch] text-[17px] leading-relaxed text-muted">{lead}</p>}
          </div>
        </div>
        <div className="mt-14">{children}</div>
      </div>
    </section>
  );
}

function Providers({ providers }: { providers: Provider[] | null }) {
  if (!providers) {
    return (
      <p className="text-[15px] text-muted">
        Sağlayıcı listesi şu an yüklenemedi. Güncel liste için <Link href="/docs/providers" className="text-brand underline underline-offset-4">sağlayıcı matrisine</Link> bakın.
      </p>
    );
  }
  const groups = (["bank", "participation", "psp", "intl"] as const).map((g) => ({ g, list: providers.filter((p) => p.group === g) })).filter((x) => x.list.length);
  return (
    <div className="grid gap-x-10 gap-y-12 md:grid-cols-2 lg:grid-cols-4">
      {groups.map(({ g, list }) => (
        <div key={g}>
          <div className="flex items-baseline justify-between border-b border-ink pb-2" style={{ borderColor: "var(--line-strong)" }}>
            <h3 className="text-[15px] font-semibold">{groupLabels[g]}</h3>
            <span className="font-mono text-[12px] text-muted">{String(list.length).padStart(2, "0")}</span>
          </div>
          <ul>
            {list.map((p) => (
              <li key={p.code} className="flex items-baseline justify-between gap-3 border-b border-line py-2.5 text-[14.5px]">
                <span>{p.name}</span>
                <span className="shrink-0 font-mono text-[11.5px] text-muted">
                  {p.capabilities.includes("sale3d") ? "3D" : ""}
                  {p.capabilities.includes("preauth") || p.capabilities.includes("preauth3d") ? " · ön prov." : ""}
                  {p.capabilities.includes("pointsSale") ? " · puan" : ""}
                  {p.capabilities.includes("wallet") ? " · G Pay / Apple Pay" : ""}
                </span>
              </li>
            ))}
          </ul>
          {list.some((p) => p.capabilities.includes("wallet")) && (
            <p className="mt-3 text-[13px] leading-relaxed text-muted">
              Google Pay ve Apple Pay, bu hesaplar üzerinden ödeme sayfasında sunulur.{" "}
              <Link href="/docs/cuzdan" className="text-brand underline underline-offset-4">Ayrıntılar</Link>
            </p>
          )}
        </div>
      ))}
    </div>
  );
}

export default async function Home() {
  const [providers, plans] = await Promise.all([loadProviders(), loadPlans()]);
  const count = (g: Provider["group"]) => providers?.filter((p) => p.group === g).length ?? 0;
  const ops = Object.keys(capabilityLabels).length;

  return (
    <>
      {/* GİRİŞ */}
      <section className="wrap pb-20 pt-16 lg:pt-24">
        <div className="grid gap-14 lg:grid-cols-[minmax(0,1.05fr)_minmax(0,1fr)] lg:gap-16">
          <div className="reveal">
            <p className="eyebrow">Açık kaynak ödeme orkestrasyonu</p>
            <h1 className="display mt-6 text-[48px] leading-[1.02] sm:text-[68px]">
              Türkiye&apos;nin bütün sanal POS&apos;ları, <em className="pr-[0.12em] text-brand">tek API</em> arkasında.
            </h1>
            <p className="mt-7 max-w-[54ch] text-[18px] leading-relaxed text-muted">
              Kendi banka ve ödeme kuruluşu sözleşmelerinizi bağlayın. Hangi kartın hangi POS&apos;tan geçeceğine kurallarla karar verin; bir POS
              düştüğünde ödeme diğerinden devam etsin. paymentgateway.com.tr bulutunda kullanın ya da aynı kodu kendi sunucunuza kurun.
            </p>
            <div className="mt-9 flex flex-wrap items-center gap-3">
              <a href={urls.panel} className="btn btn-primary">
                Ücretsiz hesap aç <ArrowRight size={17} />
              </a>
              <Link href="/acik-kaynak" className="btn btn-ghost">
                Kendi sunucuma kurmak istiyorum
              </Link>
            </div>
            <dl className="mt-12 grid max-w-[560px] grid-cols-2 border-t sm:grid-cols-4" style={{ borderColor: "var(--line-strong)" }}>
              {[
                [String(count("bank") + count("participation") || "—"), "banka"],
                [String(count("psp") || "—"), "ödeme kuruluşu"],
                [String(ops), "işlem türü"],
                ["Apache 2.0", "lisans"],
              ].map(([v, k]) => (
                <div key={k} className="border-b border-line py-4 pr-4 sm:border-b-0">
                  <dt className="font-mono text-[11.5px] uppercase tracking-[0.06em] text-muted">{k}</dt>
                  <dd className="mt-1.5 text-[22px] font-semibold tracking-tight">{v}</dd>
                </div>
              ))}
            </dl>
          </div>
          <div className="reveal min-w-0 space-y-3 lg:pt-10" style={{ animationDelay: "100ms" }}>
            <CodeTabs title="İstek" snippets={[{ lang: "curl", label: "POST /v1/payments", code: request }]} />
            <CodeTabs title="Yanıt" snippets={[{ lang: "json", label: "201 Created", code: response }]} />
          </div>
        </div>
      </section>

      {/* AKIŞ */}
      <section className="border-y border-line bg-surface">
        <div className="wrap">
          <ol className="grid divide-line sm:grid-cols-3 lg:grid-cols-6 lg:divide-x">
            {flow.map((s, i) => (
              <li key={s.k} className="border-b border-line py-6 lg:border-b-0 lg:px-5 lg:first:pl-0">
                <span className="font-mono text-[11.5px] text-muted">{String(i + 1).padStart(2, "0")}</span>
                <div className="mt-1 text-[15px] font-semibold">{s.k}</div>
                <div className="mt-1 text-[13.5px] leading-snug text-muted">{s.v}</div>
              </li>
            ))}
          </ol>
        </div>
      </section>

      {/* MODÜLLER */}
      <Section
        id="urun"
        label="Ürün"
        title="Ödeme altyapısını parça parça kurmak zorunda değilsiniz."
        lead="Her modül aynı API'nin parçası. İhtiyacınız olanı kullanın; geri kalanı ödemenin yolunu uzatmaz."
      >
        <div className="grid border-t md:grid-cols-2" style={{ borderColor: "var(--line-strong)" }}>
          {modules.map((m, i) => (
            <Link
              key={m.n}
              href={m.href}
              className={`group grid grid-cols-[48px_minmax(0,1fr)] gap-2 border-b border-line py-8 pr-6 ${i % 2 === 0 ? "md:border-r md:pr-10" : "md:pl-10"}`}
            >
              <span className="font-mono text-[13px] text-muted">{m.n}</span>
              <div>
                <h3 className="flex items-center gap-2 text-[19px] font-semibold tracking-tight">
                  {m.title}
                  <ArrowUpRight size={16} className="text-muted transition group-hover:translate-x-0.5 group-hover:-translate-y-0.5 group-hover:text-brand" />
                </h3>
                <p className="mt-2.5 text-[15px] leading-relaxed text-muted">{m.body}</p>
              </div>
            </Link>
          ))}
        </div>
      </Section>

      {/* YÖNLENDİRME ÖRNEĞİ */}
      <Section
        tone="alt"
        label="Yönlendirme"
        title="Kural motoru, bir tablo kadar okunaklı."
        lead="Kurallar öncelik sırasıyla değerlendirilir. Koşulları tutan ilk kural, adımlarıyla bir aday listesi üretir; teknik hatada liste sırayla denenir, banka reddinde denenmez."
      >
        <div className="grid gap-10 lg:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)]">
          <div className="overflow-x-auto">
            <table className="w-full min-w-[520px] text-left text-[14.5px]">
              <thead>
                <tr className="border-b font-mono text-[11.5px] uppercase tracking-[0.06em] text-muted" style={{ borderColor: "var(--line-strong)" }}>
                  <th className="py-3 pr-4 font-normal">#</th>
                  <th className="py-3 pr-4 font-normal">Koşul</th>
                  <th className="py-3 font-normal">Adımlar</th>
                </tr>
              </thead>
              <tbody>
                {[
                  ["1", "Yurt dışı kart", "iyzico → Garanti (yedek)"],
                  ["2", "Kredi kartı, 2–12 taksit", "Kartın bankası → en düşük komisyon"],
                  ["3", "5.000 TL üzeri", "En yüksek onay oranı (son 24 saat)"],
                  ["4", "Diğer her şey", "Ağırlıklı dağıtım: %70 Akbank, %30 QNB"],
                ].map(([n, c, s]) => (
                  <tr key={n} className="border-b border-line align-top">
                    <td className="py-4 pr-4 font-mono text-[13px] text-muted">{n}</td>
                    <td className="py-4 pr-4 font-medium">{c}</td>
                    <td className="py-4 text-muted">{s}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="space-y-6 text-[15px] leading-relaxed text-muted">
            <p>
              <b className="font-semibold text-ink">Simülasyon.</b> Panelde bir BIN, tutar ve taksit girin; hangi kuralın tetiklendiğini, aday POS&apos;ları,
              her birinin komisyonunu ve onay oranını ödeme almadan görün.
            </p>
            <p>
              <b className="font-semibold text-ink">Komisyon tabloları.</b> Her POS için kredi/banka kartı, yurt içi/dışı ve 1–12 taksit oranları ayrı tutulur. Boş hücre o
              seçeneğin kapalı olduğu anlamına gelir; motor o POS&apos;u aday saymaz.
            </p>
            <Link href="/docs/routing" className="inline-flex items-center gap-1.5 font-medium text-brand">
              Yönlendirme rehberi <ArrowRight size={16} />
            </Link>
          </div>
        </div>
      </Section>

      {/* ENTEGRASYONLAR */}
      <Section
        id="entegrasyonlar"
        label="Entegrasyonlar"
        title={<>{providers ? providers.length : "Tüm"} sağlayıcı, aynı istek ve yanıt biçimi.</>}
        lead={
          <>
            NestPay, GVP, PosNet, PayFor, InterVPOS, PayFlex ve BOA protokolleri ile ödeme kuruluşlarının REST/SOAP API&apos;leri tek sözleşmeye çevrilir.
            Her sağlayıcının hangi işlemi desteklediği <Link href="/docs/providers" className="text-brand underline underline-offset-4">sağlayıcı matrisinde</Link> canlı listelenir.
          </>
        }
      >
        <Providers providers={providers} />
      </Section>

      {/* DAĞITIM */}
      <Section
        tone="alt"
        label="Dağıtım"
        title="Bulutta kullanın ya da kodu alıp kendiniz çalıştırın."
        lead="İki seçenekte de aynı kod çalışır. Fark, altyapıyı kimin işlettiği ve faturalandırmanın olup olmadığıdır."
      >
        <div className="grid border-t md:grid-cols-2" style={{ borderColor: "var(--line-strong)" }}>
          <div className="border-b border-line py-8 md:border-r md:pr-10">
            <h3 className="text-[22px] font-semibold tracking-tight">paymentgateway.com.tr</h3>
            <p className="mt-1 font-mono text-[12px] uppercase tracking-[0.06em] text-muted">Yönetilen bulut</p>
            <ul className="mt-6 space-y-3 text-[15px] text-muted">
              <li>Sunucu, yedekleme, güncelleme ve izleme bizde.</li>
              <li>Hesap açıp dakikalar içinde test ödemesi alın.</li>
              <li>Günlük işlem sayısına göre paketler; test modu sınırsız.</li>
            </ul>
            <a href={urls.panel} className="btn btn-primary mt-8">Hesap aç</a>
          </div>
          <div className="border-b border-line py-8 md:pl-10">
            <h3 className="text-[22px] font-semibold tracking-tight">Kendi sunucunuzda</h3>
            <p className="mt-1 font-mono text-[12px] uppercase tracking-[0.06em] text-muted">Açık kaynak · Apache 2.0</p>
            <ul className="mt-6 space-y-3 text-[15px] text-muted">
              <li>Docker Compose ile tek komutta ayağa kalkar.</li>
              <li>Kart verisi ve kayıtlar kendi altyapınızda kalır.</li>
              <li>İşlem sınırı, paket veya lisans ücreti yoktur.</li>
            </ul>
            <div className="mt-8 flex flex-wrap gap-3">
              <Link href="/docs/self-hosting" className="btn btn-ghost">Kurulum rehberi</Link>
              <a href={urls.github} className="btn btn-ghost" rel="noopener">GitHub <ArrowUpRight size={16} /></a>
            </div>
          </div>
        </div>
      </Section>

      {/* GÜVENLİK */}
      <Section label="Güvenlik" title="Kart verisinin nerede durduğunu her zaman bilirsiniz.">
        <div className="grid gap-x-10 gap-y-8 md:grid-cols-3">
          {[
            ["Kart verisi", "PAN ve CVV veritabanına düz yazılmaz, loglanmaz, webhook'a girmez. 3D dönüşünde kart isteyen sağlayıcılarda kart yalnızca o ödemeye özel anahtarla şifrelenir ve tek kullanımlıktır."],
            ["POS bilgileri", "Banka şifreleri ve API anahtarları sürümlü ana anahtarla AES-256-GCM ile şifrelenir. Panel yalnızca maskeli değeri gösterir; girilen sır bir daha okunamaz."],
            ["Hesaplar", "Ayrı bir OpenID Connect sunucusu: Argon2id parola özeti, TOTP ile iki adımlı doğrulama, oturum iptali, rol bazlı yetki ve denetim kaydı."],
          ].map(([t, d]) => (
            <div key={t} className="border-t pt-5" style={{ borderColor: "var(--line-strong)" }}>
              <h3 className="text-[16px] font-semibold">{t}</h3>
              <p className="mt-2.5 text-[14.5px] leading-relaxed text-muted">{d}</p>
            </div>
          ))}
        </div>
      </Section>

      {/* PAKETLER */}
      <Section
        tone="alt"
        id="paketler"
        label="Bulut fiyatları"
        title="Ücretsiz başlayın, hacminiz büyüdükçe paketi büyütün."
        lead="Her pakette tüm özellikler var; paketler yalnızca günlük canlı işlem sayısına göre ayrılır. Banka komisyonları sizinle bankanız arasındadır, araya girmeyiz."
      >
        {plans ? <PlanCards plans={plans} compact /> : <PlansUnavailable />}
        <div className="mt-6 flex flex-wrap items-center justify-between gap-4 text-[13.5px] text-muted">
          <span>Fiyatlar aylıktır, KDV hariçtir.</span>
          <Link href="/fiyatlandirma" className="inline-flex items-center gap-1.5 font-medium text-brand">Ayrıntılar ve sık sorulan sorular <ArrowRight size={15} /></Link>
        </div>
      </Section>

      {/* SON */}
      <section className="wrap pt-24">
        <div className="grid items-end gap-8 border-t pt-12 lg:grid-cols-[minmax(0,1fr)_auto]" style={{ borderColor: "var(--line-strong)" }}>
          <h2 className="display max-w-[20ch] text-[40px] leading-[1.05] sm:text-[56px]">İlk test ödemesi, bugün öğleden önce.</h2>
          <div className="flex flex-wrap gap-3">
            <a href={urls.panel} className="btn btn-primary">Hesap aç <ArrowRight size={17} /></a>
            <Link href="/docs" className="btn btn-ghost">Hızlı başlangıç</Link>
          </div>
        </div>
      </section>
    </>
  );
}
