import Link from "next/link";
import { urls } from "@/lib/site";
import { Logo } from "./header";

const cols: { title: string; links: { href: string; label: string; ext?: boolean }[] }[] = [
  {
    title: "Ürün",
    links: [
      { href: "/#urun", label: "Modüller" },
      { href: "/#entegrasyonlar", label: "Bankalar ve ödeme kuruluşları" },
      { href: "/fiyatlandirma", label: "Bulut fiyatları" },
      { href: "/acik-kaynak", label: "Kendi sunucunuzda" },
    ],
  },
  {
    title: "Geliştiriciler",
    links: [
      { href: "/docs", label: "Hızlı başlangıç" },
      { href: "/docs/payments", label: "API referansı" },
      { href: "/docs/self-hosting", label: "Kurulum (self-hosted)" },
      { href: "/docs/providers", label: "Sağlayıcı matrisi" },
      { href: urls.github, label: "GitHub", ext: true },
    ],
  },
  {
    title: "Hesap",
    links: [
      { href: urls.panel, label: "Panele giriş", ext: true },
      { href: urls.sso, label: "Hesap güvenliği", ext: true },
      { href: "/abonelik-sozlesmesi", label: "Abonelik sözleşmesi" },
      { href: "/iletisim", label: "İletişim" },
    ],
  },
  {
    title: "Yasal",
    links: [
      { href: "/kvkk", label: "KVKK aydınlatma metni" },
      { href: "/gizlilik-politikasi", label: "Gizlilik politikası" },
      { href: "/cerez-politikasi", label: "Çerez politikası" },
    ],
  },
];

export function Footer() {
  const year = new Date().getFullYear();
  return (
    <footer className="mt-28 border-t border-line-strong" style={{ borderColor: "var(--line-strong)" }}>
      <div className="wrap grid gap-10 py-14 md:grid-cols-[1.3fr_1fr_1fr_1fr_1fr]">
        <div>
          <Logo />
          <p className="mt-4 max-w-[30ch] text-[14px] leading-relaxed text-muted">
            Türkiye&apos;deki bankalar ve ödeme kuruluşları için açık kaynak ödeme orkestrasyonu.
          </p>
        </div>
        {cols.map((c) => (
          <div key={c.title}>
            <h4 className="font-mono text-[11.5px] uppercase tracking-[0.08em] text-muted">{c.title}</h4>
            <ul className="mt-4 space-y-2.5 text-[14px]">
              {c.links.map((l) => (
                <li key={l.label}>
                  {l.ext ? (
                    <a href={l.href} className="hover:text-brand">{l.label}</a>
                  ) : (
                    <Link href={l.href} className="hover:text-brand">{l.label}</Link>
                  )}
                </li>
              ))}
            </ul>
          </div>
        ))}
      </div>
      <div className="border-t border-line">
        <div className="wrap flex flex-col justify-between gap-2 py-5 text-[13px] text-muted sm:flex-row">
          <span>© {year} PaymentGateway · Kaynak kodu Apache 2.0 lisanslıdır.</span>
          <span>Kart numarası ve CVV kalıcı olarak saklanmaz ve loglanmaz.</span>
        </div>
      </div>
    </footer>
  );
}
