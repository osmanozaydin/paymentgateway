import type { Metadata } from "next";
import Link from "next/link";
import { loadAgreement } from "@/lib/site";

// Metin API'de tek kaynaktan üretilir (panelde onaylanan metinle aynı şablon).
export const dynamic = "force-dynamic";

export const metadata: Metadata = {
  title: "Abonelik Sözleşmesi",
  description: "PaymentGateway abonelik paketleri için geçerli abonelik sözleşmesi.",
  alternates: { canonical: "/abonelik-sozlesmesi" },
};

export default async function Page() {
  const ag = await loadAgreement();
  return (
    <div className="wrap max-w-3xl py-14">
      <div className="doc">
        <span className="eyebrow">Yasal</span>
        <h1 className="mt-4">{ag?.title ?? "Abonelik Sözleşmesi"}</h1>
        <p className="!mt-3">
          Bu metin sözleşmenin genel halidir. Panelde paket seçerken firma bilgileriniz ve seçtiğiniz paketle doldurulmuş hali gösterilir ve onayınız o metin üzerinden alınır.
          Paketler ve fiyatlar için <Link href="/fiyatlandirma">fiyatlandırma</Link> sayfasına bakın.
        </p>
        {!ag && <p>Sözleşme metni şu an yüklenemedi. Lütfen biraz sonra tekrar deneyin.</p>}
        {ag &&
          ag.text.split(/\n\s*\n/).map((block, i) => {
            const t = block.trim();
            if (t.startsWith("## ")) return <h2 key={i}>{t.slice(3)}</h2>;
            const lines = t.split("\n");
            if (lines.every((l) => l.startsWith("- "))) return <ul key={i}>{lines.map((l, j) => <li key={j}>{l.slice(2)}</li>)}</ul>;
            return lines.map((l, j) => <p key={`${i}-${j}`}>{l}</p>);
          })}
      </div>
    </div>
  );
}
