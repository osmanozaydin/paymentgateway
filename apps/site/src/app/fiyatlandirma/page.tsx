import type { Metadata } from "next";
import Link from "next/link";
import { ArrowRight, BadgeCheck, Check, Infinity as InfinityIcon } from "lucide-react";
import { PlanCards, PlansUnavailable, included } from "@/components/plan-cards";
import { limitLabel, loadPlans, tl, urls } from "@/lib/site";

// Paketler yönetim panelinden düzenlenir; sayfa çalışma anında (1 dk önbellekle) okunur.
export const dynamic = "force-dynamic";

export const metadata: Metadata = {
  title: "Fiyatlandırma",
  description: "Günlük işlem hacminize göre abonelik paketleri. Günde 10 işleme kadar ücretsiz; tüm özellikler tüm paketlerde. Test modu sınırsız.",
  alternates: { canonical: "/fiyatlandirma" },
};

const faq: [string, string][] = [
  ["Hangi işlemler sayılır?", "Canlı modda başlattığınız her ödeme isteği — onaylanan ya da reddedilen — 1 işlem sayılır. Test modundaki istekler, iade, iptal, ön provizyon kapama ve sorgulama işlemleri sayılmaz. Aynı Idempotency-Key ile yapılan tekrar gönderimler de yeni işlem sayılmaz."],
  ["Günlük sınıra ulaşırsam ne olur?", "O gün için yeni canlı ödeme istekleri HTTP 429 ve daily_limit_exceeded koduyla reddedilir; mevcut ödemeleriniz, iade ve iptalleriniz etkilenmez. Sayaç Türkiye saatiyle gece 00:00'da sıfırlanır. Panelden anında üst pakete geçerek hemen devam edebilirsiniz."],
  ["Paketimi nasıl değiştiririm?", "Panelde Abonelik sayfasından istediğiniz paketi seçip abonelik sözleşmesini onaylamanız yeterli. Üst pakete geçişte yalnızca içinde bulunduğunuz ayın kalan günlerinin farkı alınır ve yeni sınır ödeme onaylanınca açılır; alt pakete geçişte yeni sınır hemen, yeni ücret sonraki aydan geçerli olur."],
  ["Banka komisyonları fiyata dahil mi?", "Hayır. PaymentGateway bir ödeme kuruluşu değildir; kendi banka ve ödeme kuruluşu sözleşmelerinizi bağlarsınız. Komisyonlar o sözleşmelere göre doğrudan bankanızla aranızdadır, tahsilatlar doğrudan hesabınıza geçer. Abonelik ücreti yalnızca yazılım kullanımı içindir."],
  ["Nasıl öderim?", "Ücretli pakete geçerken ilk ödemeyi 3D Secure korumalı ödeme sayfasında kartınızla yaparsınız. Sonraki aylarda ücret, KDV eklenerek kayıtlı kartınızdan otomatik tahsil edilir; kartınızı panelden istediğiniz zaman değiştirebilirsiniz. Fatura, Firma Ayarları'ndaki unvan ve vergi bilgilerinizle düzenlenir. Fiyatlara KDV dahil değildir."],
  ["Kartımdan çekim yapılamazsa ne olur?", "Tahsilat 24 saat arayla yeniden denenir ve panelde uyarı görürsünüz; bu sürede panelden başka bir kartla ödeyebilirsiniz. Ücret 15 gün içinde ödenmezse hesabınız ücretsiz pakete geçer, verileriniz ve ayarlarınız korunur."],
  ["Taahhüt var mı?", "Hayır. İstediğiniz zaman ücretsiz pakete geçebilir ya da paketinizi değiştirebilirsiniz. Ayrıntılar abonelik sözleşmesindedir."],
];

export default async function Page() {
  const plans = await loadPlans();
  return (
    <>
      <section>
        <div className="wrap pb-14 pt-16 lg:pt-20">
          <span className="eyebrow">Bulut fiyatları</span>
          <h1 className="display mt-6 max-w-[20ch] text-[44px] leading-[1.04] sm:text-[60px]">
            İşlem hacminiz kadar ödeyin. Özellikler her pakette aynı.
          </h1>
          <p className="mt-6 max-w-2xl text-[17.5px] leading-relaxed text-muted">
            Paketler yalnızca günlük canlı işlem sayısına göre ayrılır. Günde 10 işleme kadar ücretsiz başlayın; büyüdükçe tek tıkla üst pakete geçin. Test modu her pakette sınırsız.
          </p>
          <p className="mt-4 max-w-2xl text-[15px] text-muted">
            Kendi sunucunuza kurmak isterseniz paket yoktur; <Link href="/acik-kaynak" className="text-brand underline underline-offset-4">açık kaynak sürüm</Link> ücretsizdir.
          </p>
          <ul className="mt-6 flex flex-wrap gap-x-6 gap-y-2 text-[14px] text-muted">
            {["Kurulum ücreti yok", "Taahhüt yok", "İşlem başına ek ücret yok", "Anında paket değişikliği"].map((t) => (
              <li key={t} className="inline-flex items-center gap-1.5"><BadgeCheck size={16} className="text-brand" /> {t}</li>
            ))}
          </ul>
        </div>
      </section>

      <section className="wrap -mt-2 pb-16 pt-6">
        {plans ? <PlanCards plans={plans} /> : <PlansUnavailable />}
        <p className="mt-5 text-center text-[13px] text-muted">
          Fiyatlar aylıktır ve KDV hariçtir. Banka/ödeme kuruluşu komisyonları abonelik ücretine dahil değildir. Paket seçimi <Link href="/abonelik-sozlesmesi" className="font-semibold text-brand">abonelik sözleşmesi</Link> onayıyla yapılır.
        </p>
      </section>

      <section className="border-y border-line bg-surface2">
        <div className="wrap grid gap-10 py-16 lg:grid-cols-[1fr_1.2fr]">
          <div>
            <h2 className="display text-[36px] leading-tight">Tüm paketlerde dahil</h2>
            <p className="mt-3 text-[16px] leading-relaxed text-muted">Ücretsiz pakette bile platformun tamamını kullanırsınız. Paket yükseltmek yeni özellik açmaz, yalnızca günlük canlı işlem sınırınızı artırır.</p>
            <ul className="mt-6 space-y-3 text-[15px]">
              {included.map((t) => (
                <li key={t} className="flex gap-3"><Check size={19} className="mt-0.5 shrink-0 text-ok" /> {t}</li>
              ))}
            </ul>
          </div>
          {plans && (
            <div className="card min-w-0 overflow-hidden">
              <div className="overflow-x-auto">
                <table className="w-full min-w-[420px] text-left text-[14.5px]">
                  <thead>
                    <tr className="border-b border-line bg-surface2 text-[12.5px] uppercase tracking-wider text-muted">
                      <th className="px-5 py-3 font-semibold">Paket</th>
                      <th className="px-5 py-3 font-semibold">Günlük canlı işlem</th>
                      <th className="px-5 py-3 text-right font-semibold">Aylık</th>
                    </tr>
                  </thead>
                  <tbody>
                    {plans.map((p) => (
                      <tr key={p.code} className="border-b border-line last:border-0">
                        <td className="px-5 py-3.5 font-semibold">{p.name}</td>
                        <td className="px-5 py-3.5 text-muted">
                          <span className="inline-flex items-center gap-1.5">{p.dailyLimit === null && <InfinityIcon size={16} className="text-ok" />}{limitLabel(p.dailyLimit)}</span>
                        </td>
                        <td className="px-5 py-3.5 text-right font-semibold">{p.priceMonthly === 0 ? "Ücretsiz" : `${tl(p.priceMonthly)} + KDV`}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </div>
      </section>

      <section className="wrap py-16">
        <h2 className="display text-[36px] leading-tight">Sık sorulan sorular</h2>
        <div className="mt-8 grid gap-4 md:grid-cols-2">
          {faq.map(([q, a]) => (
            <details key={q} className="card group p-5 open:shadow-lg open:shadow-brand/5">
              <summary className="cursor-pointer list-none text-[16px] font-semibold marker:hidden">
                <span className="flex items-start justify-between gap-4">{q}<span className="font-mono text-muted transition group-open:rotate-45">+</span></span>
              </summary>
              <p className="mt-3 text-[14.5px] leading-relaxed text-muted">{a}</p>
            </details>
          ))}
        </div>
      </section>

      <section className="wrap pb-4">
        <div className="grid items-end gap-8 border-t pt-12 lg:grid-cols-[minmax(0,1fr)_auto]" style={{ borderColor: "var(--line-strong)" }}>
          <div>
            <h2 className="display text-[40px] leading-[1.05] sm:text-[52px]">Ücretsiz paketle başlayın.</h2>
            <p className="mt-3 max-w-xl text-[16px] text-muted">Kredi kartı gerekmez. Test anahtarınızı alın, entegrasyonu tamamlayın; hacminiz arttığında paketinizi panelden yükseltin.</p>
          </div>
          <div className="flex flex-wrap gap-3">
            <a href={urls.panel} className="btn btn-primary">Hesap aç <ArrowRight size={18} /></a>
            <Link href="/docs" className="btn btn-ghost">Dokümantasyon</Link>
          </div>
        </div>
      </section>
    </>
  );
}
