"use client";
import { Activity, BarChart3, BellRing, Building2, ChevronDown, CreditCard, Database, FileText, GitBranch, Gauge, History, KeyRound, LayoutDashboard, Link2, LogOut, Menu, Network, Package, Radio, Receipt, RefreshCw, Repeat, ScrollText, Settings, ShieldAlert, ShieldCheck, UserCog, UserRound, Users, Wallet, Webhook, X, Landmark } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { useApi } from "@/lib/client";
import { Alert, cn, ToastProvider } from "./ui";

export interface ShellUser {
  name: string;
  email: string;
  tname: string;
  trole: string;
  roles: string[];
}

interface Nav {
  prefix: string; // "" (host tabanlı) ya da "/merchant" | "/admin"
  area: "merchant" | "admin";
  ssoUrl: string;
  docsUrl: string;
  /** API kapsam öneki: /api/v1/me  ya da  /api/v1/admin/merchants/{mid} */
  scope: string;
  /** Sayfa yolu tabanı: yönetici üye işyeri detayında "/merchants/{mid}" */
  base: string;
}
const NavCtx = createContext<Nav>({ prefix: "", area: "merchant", ssoUrl: "", docsUrl: "", scope: "/api/v1/me", base: "" });
export const useNav = () => useContext(NavCtx);
/** Alan öneki eklenmiş yol üretir: href("/payments") → "/merchant/payments" (dev) ya da "/payments" (host tabanlı). */
export function useHref() {
  const { prefix, base } = useNav();
  return (p: string) => prefix + base + (p === "/" ? "" : p) || "/";
}
/** Yönetici panelinde bir üye işyeri bağlamı: API kapsamı ve sayfa yolları o üye işyerine göre kurulur. */
export function ScopeProvider({ scope, base, children }: { scope: string; base?: string; children: ReactNode }) {
  const n = useNav();
  return <NavCtx.Provider value={{ ...n, scope, base: base ?? n.base }}>{children}</NavCtx.Provider>;
}

type Item = { href: string; label: string; icon: ReactNode; exact?: boolean };
type Group = { title?: string; items: Item[] };

const ic = "h-[18px] w-[18px]";
const CLOUD_ONLY = new Set(["/subscription", "/plans", "/billing"]);

const merchantNav = (docs: string): Group[] => [
  {
    items: [
      { href: "/", label: "Genel Bakış", icon: <LayoutDashboard className={ic} />, exact: true },
      { href: "/payments", label: "İşlemler", icon: <Receipt className={ic} /> },
      { href: "/reports", label: "Raporlar", icon: <BarChart3 className={ic} /> },
      { href: "/links", label: "Ödeme Linkleri", icon: <Link2 className={ic} /> },
      { href: "/recurring", label: "Tekrarlayan Ödemeler", icon: <Repeat className={ic} /> },
      { href: "/cards", label: "Kayıtlı Kartlar", icon: <Wallet className={ic} /> },
    ],
  },
  {
    title: "Ödeme Altyapısı",
    items: [
      { href: "/accounts", label: "Sanal POS Tanımları", icon: <CreditCard className={ic} /> },
      { href: "/routing", label: "Yönlendirme", icon: <GitBranch className={ic} /> },
      { href: "/risk", label: "Risk Kuralları", icon: <ShieldAlert className={ic} /> },
    ],
  },
  {
    title: "Geliştirici",
    items: [
      { href: "/developers/keys", label: "API Anahtarları", icon: <KeyRound className={ic} /> },
      { href: "/developers/webhooks", label: "Webhook'lar", icon: <Webhook className={ic} /> },
      { href: docs, label: "Dokümantasyon", icon: <FileText className={ic} /> },
    ],
  },
  {
    title: "Hesap",
    items: [
      { href: "/subscription", label: "Abonelik", icon: <Package className={ic} /> },
      { href: "/team", label: "Ekip ve Roller", icon: <Users className={ic} /> },
      { href: "/notifications", label: "Bildirim Tercihleri", icon: <BellRing className={ic} /> },
      { href: "/settings", label: "Firma Ayarları", icon: <Settings className={ic} /> },
    ],
  },
];

const adminNav: Group[] = [
  {
    items: [
      { href: "/", label: "Genel Bakış", icon: <LayoutDashboard className={ic} />, exact: true },
      { href: "/merchants", label: "Üye İşyerleri", icon: <Building2 className={ic} /> },
      { href: "/payments", label: "Tüm İşlemler", icon: <Receipt className={ic} /> },
      { href: "/plans", label: "Abonelik Paketleri", icon: <Package className={ic} /> },
      { href: "/billing", label: "Abonelik Tahsilatları", icon: <Landmark className={ic} /> },
    ],
  },
  {
    title: "Platform",
    items: [
      { href: "/providers", label: "Sağlayıcı Kataloğu", icon: <Network className={ic} /> },
      { href: "/bins", label: "BIN Veritabanı", icon: <Database className={ic} /> },
      { href: "/users", label: "Personel ve Roller", icon: <UserCog className={ic} /> },
      { href: "/audit", label: "Denetim Günlüğü", icon: <History className={ic} /> },
      { href: "/system", label: "Sistem", icon: <Activity className={ic} /> },
    ],
  },
  {
    title: "İzleme",
    items: [
      { href: "/monitoring", label: "Genel Durum", icon: <Gauge className={ic} /> },
      { href: "/monitoring/banks", label: "Banka Durumu", icon: <Radio className={ic} /> },
      { href: "/monitoring/logs", label: "Detaylı Loglar", icon: <ScrollText className={ic} /> },
    ],
  },
];

const ROLE_TR: Record<string, string> = { owner: "Hesap sahibi", admin: "Yönetici", developer: "Geliştirici", finance: "Finans", viewer: "Görüntüleyici" };

/** Sağ üst kullanıcı menüsü: profil, güvenlik, hesap değiştirme ve çıkış. */
function UserMenu({ area, user, ssoUrl, settingsHref }: { area: "merchant" | "admin"; user: ShellUser; ssoUrl: string; settingsHref: string | null }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);
  const initial = (user.name || user.email).slice(0, 1).toUpperCase();
  const role = area === "admin" ? user.roles.join(", ") : ROLE_TR[user.trole] ?? user.trole;
  const item = "flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-ink hover:bg-surface2";
  return (
    <div ref={ref} className="relative ml-auto">
      <button onClick={() => setOpen(!open)} aria-haspopup="menu" aria-expanded={open} className="flex items-center gap-2.5 rounded-xl py-1 pl-1 pr-2 hover:bg-surface2">
        <span className="grid h-9 w-9 place-items-center rounded-full bg-brandsoft text-sm font-bold text-brand">{initial}</span>
        <span className="hidden text-left sm:block">
          <span className="block max-w-[180px] truncate text-sm font-semibold leading-tight">{user.name || user.email}</span>
          <span className="block max-w-[180px] truncate text-xs text-muted">{role}</span>
        </span>
        <ChevronDown className="h-4 w-4 text-muted" />
      </button>
      {open && (
        <div role="menu" className="fade-in absolute right-0 top-12 z-50 w-64 rounded-2xl border border-line bg-surface p-1.5 shadow-xl">
          <div className="border-b border-line px-3 pb-2.5 pt-1.5">
            <div className="truncate text-sm font-semibold">{user.name || "—"}</div>
            <div className="truncate text-xs text-muted">{user.email}</div>
          </div>
          <div className="py-1">
            <a href={`${ssoUrl}/account`} className={item} role="menuitem"><UserRound className="h-4 w-4 text-muted" /> Profilim</a>
            <a href={`${ssoUrl}/account/password`} className={item} role="menuitem"><KeyRound className="h-4 w-4 text-muted" /> Parolayı değiştir</a>
            <a href={`${ssoUrl}/account/mfa`} className={item} role="menuitem"><ShieldCheck className="h-4 w-4 text-muted" /> İki adımlı doğrulama</a>
            {settingsHref && <Link href={settingsHref} onClick={() => setOpen(false)} className={item} role="menuitem"><Settings className="h-4 w-4 text-muted" /> Firma ayarları</Link>}
            {area === "merchant" && <a href="/auth/login?prompt=select_account" className={item} role="menuitem"><RefreshCw className="h-4 w-4 text-muted" /> Hesap değiştir</a>}
          </div>
          <div className="border-t border-line pt-1">
            <a href={`/auth/logout?area=${area}`} className={cn(item, "text-err hover:bg-errsoft")} role="menuitem"><LogOut className="h-4 w-4" /> Çıkış yap</a>
          </div>
        </div>
      )}
    </div>
  );
}

export function Shell({ area, prefix, user, ssoUrl, docsUrl, edition = "cloud", children }: { area: "merchant" | "admin"; prefix: string; user: ShellUser; ssoUrl: string; docsUrl: string; edition?: "cloud" | "selfhosted"; children: ReactNode }) {
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const nav: Nav = { prefix, area, ssoUrl, docsUrl, scope: "/api/v1/me", base: "" };
  const groups = (area === "admin" ? adminNav : merchantNav(docsUrl))
    .map((g) => ({ ...g, items: g.items.filter((i) => edition === "cloud" || !CLOUD_ONLY.has(i.href)) }))
    .filter((g) => g.items.length > 0);
  const me = useApi<{ merchant?: { status: string; liveEnabled: boolean; name: string } }>(area === "merchant" ? "/api/v1/me" : null);

  const link = (it: Item) => {
    const external = it.href.startsWith("http");
    const full = external ? it.href : prefix + (it.href === "/" ? "" : it.href) || "/";
    const active = !external && (it.exact ? pathname === (prefix || "/") || pathname === full : pathname === full || pathname.startsWith(full + "/"));
    const cls = cn("group flex items-center gap-3 rounded-xl px-3 py-2 text-sm font-medium transition", active ? "bg-brandsoft text-brand" : "text-muted hover:bg-surface2 hover:text-ink");
    return external ? (
      <a key={it.href} href={it.href} target="_blank" rel="noreferrer" className={cls}>
        {it.icon}
        {it.label}
      </a>
    ) : (
      <Link key={it.href} href={full} onClick={() => setOpen(false)} className={cls}>
        {it.icon}
        {it.label}
      </Link>
    );
  };

  const merchant = me.data?.merchant;
  return (
    <NavCtx.Provider value={nav}>
      <ToastProvider>
        <div className="min-h-screen lg:grid lg:grid-cols-[264px_1fr]">
          {/* Yan menü */}
          <aside className={cn("fixed inset-y-0 left-0 z-40 w-[264px] transform border-r border-line bg-surface transition lg:sticky lg:top-0 lg:h-screen lg:translate-x-0", open ? "translate-x-0" : "-translate-x-full")}>
            <div className="flex h-16 items-center justify-between px-5">
              <Link href={prefix || "/"} className="flex items-center gap-2.5 font-extrabold tracking-tight">
                <span className="grid h-8 w-8 place-items-center rounded-xl bg-gradient-to-br from-brand to-brand2 text-white">₺</span>
                <span>
                  PaymentGateway
                  {area === "admin" && <span className="ml-1.5 rounded-md bg-errsoft px-1.5 py-0.5 text-[10px] font-bold uppercase text-err">Admin</span>}
                </span>
              </Link>
              <button className="lg:hidden" onClick={() => setOpen(false)} aria-label="Menüyü kapat">
                <X className="h-5 w-5" />
              </button>
            </div>
            <nav className="scroll-thin h-[calc(100vh-4rem-72px)] overflow-y-auto px-3 pb-4">
              {groups.map((g, i) => (
                <div key={i} className="mb-3">
                  {g.title && <div className="px-3 pb-1 pt-3 text-[11px] font-bold uppercase tracking-wider text-muted/80">{g.title}</div>}
                  <div className="space-y-0.5">{g.items.map(link)}</div>
                </div>
              ))}
            </nav>
            <div className="absolute inset-x-0 bottom-0 border-t border-line bg-surface p-3">
              <div className="flex items-center gap-3 rounded-xl px-2 py-1.5">
                <div className="grid h-9 w-9 shrink-0 place-items-center rounded-full bg-brandsoft text-sm font-bold text-brand">{(user.name || user.email).slice(0, 1).toUpperCase()}</div>
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm font-semibold">{user.name || user.email}</div>
                  <div className="truncate text-xs text-muted">{area === "admin" ? user.roles.join(", ") : user.tname}</div>
                </div>
                <a href={`${ssoUrl}/account`} title="Hesabım" className="rounded-lg p-1.5 text-muted hover:bg-surface2">
                  <ShieldCheck className="h-4 w-4" />
                </a>
                {area === "merchant" && (
                  <a href="/auth/login?prompt=select_account" title="Hesap değiştir" className="rounded-lg p-1.5 text-muted hover:bg-surface2">
                    <RefreshCw className="h-4 w-4" />
                  </a>
                )}
                <a href={`/auth/logout?area=${area}`} title="Çıkış" className="rounded-lg p-1.5 text-muted hover:bg-surface2">
                  <LogOut className="h-4 w-4" />
                </a>
              </div>
            </div>
          </aside>
          {open && <div className="fixed inset-0 z-30 bg-slate-950/40 lg:hidden" onClick={() => setOpen(false)} />}

          {/* İçerik */}
          <div className="min-w-0">
            <header className="sticky top-0 z-20 flex h-16 items-center gap-3 border-b border-line bg-surface/80 px-4 backdrop-blur lg:px-8">
              <button className="rounded-lg p-2 hover:bg-surface2 lg:hidden" onClick={() => setOpen(true)} aria-label="Menü">
                <Menu className="h-5 w-5" />
              </button>
              <div className="min-w-0 truncate text-sm font-semibold text-muted">{area === "admin" ? "Yönetim Paneli" : user.tname || "Müşteri Paneli"}</div>
              <UserMenu area={area} user={user} ssoUrl={ssoUrl} settingsHref={area === "merchant" ? (prefix || "") + "/settings" : null} />
            </header>
            <main className="mx-auto max-w-[1280px] px-4 py-6 lg:px-8">
              {merchant && merchant.status === "pending" && (
                <div className="mb-5">
                  <Alert tone="warn" title="Hesabınız onay bekliyor">
                    Test modunda sanal POS tanımlayıp entegrasyonunuzu geliştirebilirsiniz. Canlı mod, hesabınız ekibimizce onaylandığında açılır.
                  </Alert>
                </div>
              )}
              {merchant && merchant.status === "suspended" && (
                <div className="mb-5">
                  <Alert tone="err" title="Hesabınız askıya alınmış">
                    Ödeme alma işlemleri durdurulmuştur. Lütfen destek ekibiyle iletişime geçin.
                  </Alert>
                </div>
              )}
              {children}
            </main>
          </div>
        </div>
      </ToastProvider>
    </NavCtx.Provider>
  );
}
