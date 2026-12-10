import type { Metadata } from "next";
import { Mail, MapPin, Scale } from "lucide-react";
import Link from "next/link";
import { loadCompany } from "@/lib/site";

export const dynamic = "force-dynamic";

export const metadata: Metadata = {
  title: "İletişim",
  description: "PaymentGateway ile iletişime geçin.",
  alternates: { canonical: "/iletisim" },
};

const Row = ({ icon, label, value }: { icon: React.ReactNode; label: string; value: React.ReactNode }) => (
  <div className="flex items-start gap-3 py-3">
    <div className="mt-0.5 text-muted">{icon}</div>
    <div>
      <div className="text-xs font-semibold uppercase tracking-wide text-muted">{label}</div>
      <div className="mt-0.5 text-[15px]">{value}</div>
    </div>
  </div>
);

export default async function Page() {
  const c = await loadCompany();
  const has = !!(c && (c.email || c.address || c.title));
  return (
    <div className="wrap max-w-3xl py-14">
      <div className="doc">
        <span className="eyebrow">İletişim</span>
        <h1 className="mt-4">Bize ulaşın</h1>
        <p className="!mt-3">
          Teknik destek için önce <Link href="/docs">dokümantasyonu</Link> incelemenizi öneririz; çözemediğiniz konularda aşağıdaki kanallardan bize ulaşabilirsiniz.
        </p>
      </div>

      <div className="mt-8 divide-y divide-line rounded-md border border-line bg-surface p-6">
        {!has && (
          <p className="py-3 text-sm text-muted">
            İletişim bilgileri henüz sistem yöneticisi tarafından girilmedi. Sunucu yapılandırmasına PGW_COMPANY_* değişkenleri eklendiğinde burada görünecektir.
          </p>
        )}
        {c?.title && <Row icon={<Scale className="h-[18px] w-[18px]" />} label="Ticari unvan" value={c.title} />}
        {c?.email && <Row icon={<Mail className="h-[18px] w-[18px]" />} label="E-posta" value={<a className="text-brand hover:underline" href={`mailto:${c.email}`}>{c.email}</a>} />}
        {c?.address && <Row icon={<MapPin className="h-[18px] w-[18px]" />} label="Adres" value={c.address} />}
        {(c?.taxOffice || c?.taxNumber) && <Row icon={<Scale className="h-[18px] w-[18px]" />} label="Vergi dairesi / no" value={`${c?.taxOffice || "—"} / ${c?.taxNumber || "—"}`} />}
        {c?.mersis && <Row icon={<Scale className="h-[18px] w-[18px]" />} label="MERSİS no" value={c.mersis} />}
      </div>

      <div className="doc mt-8">
        <p className="text-sm text-muted">
          KVKK kapsamındaki başvurular için <Link href="/kvkk">KVKK Aydınlatma Metni</Link>&apos;ndeki yöntemi kullanın. Abonelik ve fatura soruları için panelinizdeki
          Abonelik sayfasını, entegrasyon soruları için <Link href="/docs">dokümantasyonu</Link> ziyaret edin.
        </p>
      </div>
    </div>
  );
}
