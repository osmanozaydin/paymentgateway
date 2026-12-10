import Link from "next/link";

export default function NotFound() {
  return (
    <div className="wrap py-32 text-center">
      <p className="display text-[96px] leading-none text-ink">404</p>
      <h1 className="mt-2 text-2xl font-bold">Aradığınız sayfa bulunamadı</h1>
      <p className="mt-2 text-muted">Bağlantı değişmiş ya da kaldırılmış olabilir.</p>
      <div className="mt-8 flex justify-center gap-3">
        <Link href="/" className="btn btn-primary">Ana sayfa</Link>
        <Link href="/docs" className="btn btn-ghost">Dokümantasyon</Link>
      </div>
    </div>
  );
}
