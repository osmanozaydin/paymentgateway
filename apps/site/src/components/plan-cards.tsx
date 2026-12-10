import Link from "next/link";
import { Check } from "lucide-react";
import { limitLabel, tl, urls, type Plan } from "@/lib/site";

/** Tüm paketlerde bulunan özellikler (paket farkı yalnızca günlük canlı işlem sınırıdır). */
export const included = [
  "Tüm banka ve ödeme kuruluşu entegrasyonları",
  "Akıllı yönlendirme ve failover",
  "3D Secure, ön provizyon, iptal, iade ve puan işlemleri (sağlayıcı desteğine göre)",
  "Hazır ödeme sayfası ve ödeme linkleri",
  "İmzalı webhook'lar ve raporlar",
  "Ekip, roller ve iki adımlı doğrulama",
  "Sınırsız test modu işlemi",
];

export function PlanCards({ plans, compact }: { plans: Plan[]; compact?: boolean }) {
  return (
    <div className={`grid gap-4 sm:grid-cols-2 lg:grid-cols-3 ${plans.length >= 5 ? "xl:grid-cols-5" : plans.length === 4 ? "xl:grid-cols-4" : ""}`}>
      {plans.map((p) => (
        <article
          key={p.code}
          className={`relative flex flex-col rounded-md border bg-surface p-6 ${p.highlighted ? "border-ink" : "border-line"}`}
          style={p.highlighted ? { borderColor: "var(--line-strong)" } : undefined}
        >
          {p.highlighted && (
            <span className="absolute -top-2.5 left-6 bg-ink px-2 py-0.5 font-mono text-[11px] uppercase tracking-[0.06em] text-bg">Çok tercih edilen</span>
          )}
          <h3 className="text-[17px] font-semibold">{p.name}</h3>
          <div className="mt-3">
            <div className="whitespace-nowrap text-[32px] font-semibold leading-none tracking-tight">{p.priceMonthly === 0 ? "0 ₺" : tl(p.priceMonthly)}</div>
            <div className="mt-1.5 text-[13px] text-muted">{p.priceMonthly === 0 ? "süresiz ücretsiz" : "aylık, KDV hariç"}</div>
          </div>
          <div className="mt-4 border-t border-line pt-3 text-[14px] font-medium text-ink">
            {limitLabel(p.dailyLimit)}
          </div>
          {!compact && p.description && <p className="mt-3 text-[14px] leading-relaxed text-muted">{p.description}</p>}
          {!compact && p.features.length > 0 && (
            <ul className="mt-4 space-y-2 text-[13.5px]">
              {p.features.map((f) => (
                <li key={f} className="flex gap-2">
                  <Check size={15} className="mt-0.5 shrink-0 text-brand" /> {f}
                </li>
              ))}
            </ul>
          )}
          <div className="mt-auto pt-6">
            <a href={urls.panel} className={`btn w-full ${p.highlighted ? "btn-primary" : "btn-ghost"}`}>
              {p.priceMonthly === 0 ? "Ücretsiz başla" : "Paketi seç"}
            </a>
          </div>
        </article>
      ))}
    </div>
  );
}

export function PlansUnavailable() {
  return (
    <p className="rounded-md border border-line bg-surface p-6 text-center text-[14.5px] text-muted">
      Paket bilgileri şu an yüklenemedi. Lütfen biraz sonra tekrar deneyin ya da <Link href="/docs" className="font-semibold text-brand">dokümantasyona</Link> göz atın.
    </p>
  );
}
