import Link from "next/link";
import { urls } from "@/lib/site";

/** Kelime işareti: iki hat bir noktada birleşir (iki POS, tek giriş). */
export function Logo({ size = 22 }: { size?: number }) {
  return (
    <span className="inline-flex items-center gap-2.5">
      <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden>
        <rect x="0.5" y="0.5" width="23" height="23" rx="3" fill="currentColor" />
        <path d="M5 7h6.5a3 3 0 0 1 3 3v0a3 3 0 0 0 3 3H19M5 17h6.5a3 3 0 0 0 3-3" fill="none" stroke="var(--bg)" strokeWidth="1.8" strokeLinecap="round" />
        <circle cx="19" cy="13" r="1.6" fill="var(--bg)" />
      </svg>
      <span className="text-[16px] font-semibold tracking-[-0.01em]">paymentgateway</span>
    </span>
  );
}

const links = [
  { href: "/#urun", label: "Ürün" },
  { href: "/#entegrasyonlar", label: "Entegrasyonlar" },
  { href: "/docs", label: "Geliştiriciler" },
  { href: "/acik-kaynak", label: "Açık kaynak" },
  { href: "/fiyatlandirma", label: "Fiyatlar" },
];

export function Header() {
  return (
    <header className="sticky top-0 z-40 border-b border-line bg-bg/95 backdrop-blur">
      <div className="wrap flex h-[60px] items-center justify-between gap-6">
        <Link href="/" aria-label="PaymentGateway ana sayfa" className="text-ink">
          <Logo />
        </Link>
        <nav className="hidden items-center gap-7 md:flex" aria-label="Ana menü">
          {links.map((l) => (
            <Link key={l.href} href={l.href} className="text-[14.5px] text-muted transition-colors hover:text-ink">
              {l.label}
            </Link>
          ))}
        </nav>
        <div className="flex items-center gap-5">
          <a href={urls.github} className="hidden text-[14.5px] text-muted hover:text-ink lg:inline" rel="noopener">
            GitHub
          </a>
          <a href={urls.panel} className="hidden text-[14.5px] text-muted hover:text-ink sm:inline">
            Giriş
          </a>
          <a href={urls.panel} className="btn btn-primary !h-9 !px-3.5 !text-[14px]">
            Hesap aç
          </a>
        </div>
      </div>
      <nav className="wrap flex gap-5 overflow-x-auto pb-2.5 md:hidden" aria-label="Mobil menü">
        {links.map((l) => (
          <Link key={l.href} href={l.href} className="whitespace-nowrap text-[13.5px] text-muted hover:text-ink">
            {l.label}
          </Link>
        ))}
      </nav>
    </header>
  );
}
