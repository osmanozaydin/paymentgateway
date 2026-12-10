"use client";
import clsx from "clsx";
import { AlertTriangle, Check, CheckCircle2, ChevronLeft, ChevronRight, Copy, Info, Loader2, X, XCircle } from "lucide-react";
import Link from "next/link";
import { createContext, useCallback, useContext, useEffect, useId, useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes, type TextareaHTMLAttributes } from "react";
import { ApiError } from "@/lib/client";

export const cn = clsx;

// ---------- Button ----------
type BtnProps = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: "primary" | "secondary" | "ghost" | "danger"; size?: "sm" | "md"; loading?: boolean };
export function Button({ variant = "primary", size = "md", loading, className, children, disabled, ...p }: BtnProps) {
  const base = "inline-flex items-center justify-center gap-2 rounded-[4px] font-semibold transition-colors disabled:opacity-50 disabled:cursor-not-allowed whitespace-nowrap focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-brand";
  const sizes = { sm: "h-8 px-3 text-[13px]", md: "h-10 px-4 text-[14px]" };
  const variants = {
    primary: "border border-ink bg-ink text-bg hover:border-brand hover:bg-brand hover:text-onbrand",
    secondary: "border border-linestrong bg-transparent text-ink hover:bg-ink hover:text-bg",
    ghost: "text-muted hover:bg-surface2 hover:text-ink",
    danger: "border border-err bg-err text-white hover:brightness-110",
  };
  return (
    <button className={cn(base, sizes[size], variants[variant], className)} disabled={disabled || loading} {...p}>
      {loading && <Loader2 className="h-4 w-4 animate-spin" />}
      {children}
    </button>
  );
}

export function LinkButton({ href, children, variant = "secondary", size = "md", className }: { href: string; children: ReactNode; variant?: "primary" | "secondary" | "ghost"; size?: "sm" | "md"; className?: string }) {
  const base = "inline-flex items-center justify-center gap-2 rounded-[4px] font-semibold transition-colors whitespace-nowrap focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-brand";
  const sizes = { sm: "h-8 px-3 text-[13px]", md: "h-10 px-4 text-[14px]" };
  const variants = {
    primary: "border border-ink bg-ink text-bg hover:border-brand hover:bg-brand hover:text-onbrand",
    secondary: "border border-linestrong bg-transparent text-ink hover:bg-ink hover:text-bg",
    ghost: "text-muted hover:bg-surface2 hover:text-ink",
  };
  return (
    <Link href={href} className={cn(base, sizes[size], variants[variant], className)}>
      {children}
    </Link>
  );
}

// ---------- Layout blocks ----------
export function Card({ children, className, pad = true }: { children: ReactNode; className?: string; pad?: boolean }) {
  return <div className={cn("rounded-[6px] border border-line bg-surface", pad && "p-5", className)}>{children}</div>;
}

export function PageHeader({ title, desc, actions }: { title: string; desc?: string; actions?: ReactNode }) {
  return (
    <div className="mb-7 flex flex-wrap items-end justify-between gap-3 border-b border-line pb-5">
      <div>
        <h1 className="display text-[34px] leading-[1.1] text-ink">{title}</h1>
        {desc && <p className="mt-2 max-w-2xl text-[14.5px] leading-relaxed text-muted">{desc}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

export function StatCard({ label, value, sub, tone }: { label: string; value: ReactNode; sub?: ReactNode; tone?: "ok" | "err" | "brand" }) {
  return (
    <Card className="!p-4">
      <div className="eyebrow">{label}</div>
      <div className={cn("mt-2.5 font-mono text-[24px] font-medium tracking-tight tabular-nums", tone === "ok" && "text-ok", tone === "err" && "text-err", tone === "brand" && "text-brand")}>{value}</div>
      {sub && <div className="mt-0.5 text-xs text-muted">{sub}</div>}
    </Card>
  );
}

// ---------- Badge ----------
type Tone = "neutral" | "ok" | "warn" | "err" | "info" | "brand";
const tones: Record<Tone, string> = {
  neutral: "bg-surface2 text-muted border-line",
  ok: "bg-oksoft text-ok border-transparent",
  warn: "bg-warnsoft text-warn border-transparent",
  err: "bg-errsoft text-err border-transparent",
  info: "bg-infosoft text-info border-transparent",
  brand: "bg-brandsoft text-brand border-transparent",
};
export function Badge({ tone = "neutral", children, className }: { tone?: Tone; children: ReactNode; className?: string }) {
  return <span className={cn("inline-flex items-center gap-1 rounded-[3px] border px-1.5 py-0.5 text-[12px] font-medium", tones[tone], className)}>{children}</span>;
}

const PAYMENT_STATUS: Record<string, [string, Tone]> = {
  captured: ["Tahsil edildi", "ok"],
  authorized: ["Ön provizyon", "info"],
  pending: ["Bekliyor", "warn"],
  requires_action: ["3D bekleniyor", "warn"],
  declined: ["Reddedildi", "err"],
  failed: ["Başarısız", "err"],
  cancelled: ["İptal", "neutral"],
  refunded: ["İade edildi", "neutral"],
  partially_refunded: ["Kısmi iade", "info"],
};
export function StatusBadge({ status }: { status: string }) {
  const [label, tone] = PAYMENT_STATUS[status] ?? [status, "neutral"];
  return <Badge tone={tone}>{label}</Badge>;
}

// ---------- Form ----------
export function Field({ label, hint, error, children, className }: { label?: string; hint?: string; error?: string; children: ReactNode; className?: string }) {
  return (
    <label className={cn("block", className)}>
      {label && <span className="mb-1.5 block text-[13px] font-medium text-ink">{label}</span>}
      {children}
      {error ? <span className="mt-1 block text-xs text-err">{error}</span> : hint ? <span className="mt-1 block text-xs text-muted">{hint}</span> : null}
    </label>
  );
}

const inputCls = "h-10 w-full rounded-[4px] border border-line bg-surface px-3 text-[14px] outline-none transition-colors placeholder:text-muted/60 focus:border-ink focus:ring-1 focus:ring-ink disabled:opacity-60";
export function Input({ className, invalid, ...p }: InputHTMLAttributes<HTMLInputElement> & { invalid?: boolean }) {
  return <input className={cn(inputCls, invalid && "!border-err", className)} {...p} />;
}
export function Select({ className, children, ...p }: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select className={cn(inputCls, "pr-8", className)} {...p}>
      {children}
    </select>
  );
}
export function Textarea({ className, ...p }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea className={cn(inputCls, "h-auto min-h-24 py-2", className)} {...p} />;
}

export function Switch({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label?: string; disabled?: boolean }) {
  return (
    <button type="button" role="switch" aria-checked={checked} disabled={disabled} onClick={() => onChange(!checked)} className="inline-flex items-center gap-2.5 disabled:opacity-50">
      <span className={cn("relative h-6 w-11 rounded-full transition-colors", checked ? "bg-brand" : "bg-line")}>
        <span className={cn("absolute top-0.5 h-5 w-5 rounded-full bg-surface transition-all", checked ? "left-[22px]" : "left-0.5")} />
      </span>
      {label && <span className="text-sm">{label}</span>}
    </button>
  );
}

export function Checkbox({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label: ReactNode }) {
  return (
    <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} className="h-4 w-4 accent-[var(--brand)]" />
      {label}
    </label>
  );
}

/** Çoklu seçim çipleri (koşul oluşturucu). */
export function ChipSelect({ options, value, onChange }: { options: { value: string; label: string }[]; value: string[]; onChange: (v: string[]) => void }) {
  return (
    <div className="flex flex-wrap gap-1.5">
      {options.map((o) => {
        const on = value.includes(o.value);
        return (
          <button key={o.value} type="button" onClick={() => onChange(on ? value.filter((x) => x !== o.value) : [...value, o.value])} className={cn("rounded-[3px] border px-2.5 py-1 text-[12.5px] font-medium transition-colors", on ? "border-ink bg-ink text-bg" : "border-line text-muted hover:border-ink hover:text-ink")}>
            {o.label}
          </button>
        );
      })}
    </div>
  );
}

// ---------- Modal ----------
export function Modal({ open, onClose, title, children, footer, wide }: { open: boolean; onClose: () => void; title: string; children: ReactNode; footer?: ReactNode; wide?: boolean }) {
  useEffect(() => {
    if (!open) return;
    const h = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [open, onClose]);
  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 grid place-items-center p-4">
      <div className="absolute inset-0 bg-ink/40" onClick={onClose} />
      <div className={cn("fade-in relative flex max-h-[90vh] w-full flex-col rounded-[6px] border border-linestrong bg-surface", wide ? "max-w-3xl" : "max-w-lg")} role="dialog" aria-modal="true" aria-label={title}>
        <div className="flex items-center justify-between border-b border-line px-5 py-4">
          <h2 className="text-[16px] font-semibold">{title}</h2>
          <button onClick={onClose} className="rounded-[4px] p-1 text-muted hover:bg-surface2 hover:text-ink" aria-label="Kapat">
            <X className="h-5 w-5" />
          </button>
        </div>
        <div className="scroll-thin overflow-y-auto px-5 py-4">{children}</div>
        {footer && <div className="flex items-center justify-end gap-2 border-t border-line px-5 py-3">{footer}</div>}
      </div>
    </div>
  );
}

// ---------- Toast ----------
type Toast = { id: number; tone: "ok" | "err" | "info"; text: string };
const ToastCtx = createContext<(tone: Toast["tone"], text: string) => void>(() => {});
export const useToast = () => useContext(ToastCtx);
export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<Toast[]>([]);
  const push = useCallback((tone: Toast["tone"], text: string) => {
    const id = Date.now() + Math.random();
    setItems((s) => [...s, { id, tone, text }]);
    setTimeout(() => setItems((s) => s.filter((t) => t.id !== id)), 5000);
  }, []);
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div className="fixed bottom-4 right-4 z-[60] flex w-80 flex-col gap-2">
        {items.map((t) => (
          <div key={t.id} role="status" className="fade-in flex items-start gap-2.5 rounded-[4px] border border-linestrong bg-surface p-3 text-sm">
            {t.tone === "ok" ? <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-ok" /> : t.tone === "err" ? <XCircle className="mt-0.5 h-4 w-4 shrink-0 text-err" /> : <Info className="mt-0.5 h-4 w-4 shrink-0 text-info" />}
            <span>{t.text}</span>
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}

/** ApiError'dan kullanıcıya gösterilecek mesaj. */
export function errText(e: unknown): string {
  if (e instanceof ApiError) {
    const f = Object.values(e.fields);
    return f.length && e.status === 422 ? `${e.message}: ${f.slice(0, 2).join("; ")}` : e.message;
  }
  return e instanceof Error ? e.message : "Beklenmeyen hata";
}

// ---------- Alert / boş / yükleniyor ----------
export function Alert({ tone = "info", title, children }: { tone?: "info" | "warn" | "err" | "ok"; title?: string; children?: ReactNode }) {
  const map = { info: ["border-info bg-infosoft/70", Info], warn: ["border-warn bg-warnsoft/70", AlertTriangle], err: ["border-err bg-errsoft/70", XCircle], ok: ["border-ok bg-oksoft/70", CheckCircle2] } as const;
  const [cls, Icon] = map[tone];
  return (
    <div className={cn("flex gap-3 border-l-2 px-4 py-3 text-sm text-ink", cls)}>
      <Icon className="mt-0.5 h-4 w-4 shrink-0" />
      <div>
        {title && <div className="font-semibold">{title}</div>}
        {children && <div className={cn(title && "mt-0.5 text-muted")}>{children}</div>}
      </div>
    </div>
  );
}

export function Spinner({ className }: { className?: string }) {
  return <Loader2 className={cn("h-5 w-5 animate-spin text-muted", className)} />;
}

export function Loading({ label = "Yükleniyor..." }: { label?: string }) {
  return (
    <div className="flex items-center justify-center gap-2 py-16 text-sm text-muted">
      <Spinner /> {label}
    </div>
  );
}

export function EmptyState({ icon, title, desc, action }: { icon?: ReactNode; title: string; desc?: string; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-2 px-4 py-14 text-center">
      {icon && <div className="mb-1 grid h-11 w-11 place-items-center rounded-[4px] border border-line text-muted">{icon}</div>}
      <div className="text-[16px] font-semibold">{title}</div>
      {desc && <div className="max-w-sm text-sm text-muted">{desc}</div>}
      {action && <div className="mt-2">{action}</div>}
    </div>
  );
}

export function ErrorBox({ error, retry }: { error: unknown; retry?: () => void }) {
  return (
    <div className="p-6">
      <Alert tone="err" title="Veri alınamadı">
        {errText(error)} {retry && <button onClick={retry} className="ml-1 font-semibold underline">Tekrar dene</button>}
      </Alert>
    </div>
  );
}

// ---------- Tablo ----------
export function Table({ children }: { children: ReactNode }) {
  return (
    <div className="scroll-thin overflow-x-auto">
      <table className="w-full min-w-[720px] text-left text-sm">{children}</table>
    </div>
  );
}
export const Th = ({ children, className }: { children?: ReactNode; className?: string }) => (
  <th className={cn("whitespace-nowrap border-b border-linestrong px-4 py-2.5 text-[12.5px] font-semibold text-ink", className)}>{children}</th>
);
export const Td = ({ children, className, colSpan }: { children?: ReactNode; className?: string; colSpan?: number }) => (
  <td colSpan={colSpan} className={cn("border-b border-line px-4 py-3 align-middle", className)}>
    {children}
  </td>
);

export function Pagination({ total, limit, offset, onChange }: { total: number; limit: number; offset: number; onChange: (offset: number) => void }) {
  if (total <= limit) return null;
  const page = Math.floor(offset / limit) + 1;
  const pages = Math.ceil(total / limit);
  return (
    <div className="flex items-center justify-between px-4 py-3 text-sm text-muted">
      <span>
        {offset + 1}–{Math.min(offset + limit, total)} / {total.toLocaleString("tr-TR")}
      </span>
      <div className="flex items-center gap-1">
        <Button variant="secondary" size="sm" disabled={page <= 1} onClick={() => onChange(Math.max(0, offset - limit))}>
          <ChevronLeft className="h-4 w-4" />
        </Button>
        <span className="px-2">
          {page} / {pages}
        </span>
        <Button variant="secondary" size="sm" disabled={page >= pages} onClick={() => onChange(offset + limit)}>
          <ChevronRight className="h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}

// ---------- Yardımcılar ----------
export function CopyButton({ text, label = "Kopyala" }: { text: string; label?: string }) {
  const [ok, setOk] = useState(false);
  return (
    <Button
      variant="secondary"
      size="sm"
      type="button"
      onClick={async () => {
        await navigator.clipboard.writeText(text);
        setOk(true);
        setTimeout(() => setOk(false), 1500);
      }}
    >
      {ok ? <Check className="h-3.5 w-3.5 text-ok" /> : <Copy className="h-3.5 w-3.5" />}
      {ok ? "Kopyalandı" : label}
    </Button>
  );
}

export function Code({ children, className }: { children: ReactNode; className?: string }) {
  return <code className={cn("rounded-[3px] bg-surface2 px-1.5 py-0.5 font-mono text-[12.5px]", className)}>{children}</code>;
}

export function ModeToggle({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const opts = [
    { v: "", l: "Tümü" },
    { v: "live", l: "Canlı" },
    { v: "test", l: "Test" },
  ];
  return (
    <div className="inline-flex rounded-[4px] border border-line bg-surface p-0.5">
      {opts.map((o) => (
        <button key={o.v} onClick={() => onChange(o.v)} className={cn("rounded-[3px] px-3 py-1.5 text-[12.5px] font-medium transition-colors", value === o.v ? "bg-ink text-bg" : "text-muted hover:text-ink")}>
          {o.l}
        </button>
      ))}
    </div>
  );
}

export function Tabs({ items, current }: { items: { href: string; label: string; key: string }[]; current: string }) {
  return (
    <div className="mb-6 flex gap-1 overflow-x-auto border-b border-line [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      {items.map((t) => (
        <Link key={t.key} href={t.href} className={cn("-mb-px whitespace-nowrap border-b-2 px-4 py-2.5 text-[14px] font-medium transition-colors", current === t.key ? "border-ink text-ink" : "border-transparent text-muted hover:text-ink")}>
          {t.label}
        </Link>
      ))}
    </div>
  );
}

export function KV({ items }: { items: [string, ReactNode][] }) {
  return (
    <dl className="grid grid-cols-[150px_1fr] gap-x-4 gap-y-2.5 text-sm">
      {items.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-muted">{k}</dt>
          <dd className="min-w-0 break-words">{v ?? "—"}</dd>
        </div>
      ))}
    </dl>
  );
}

export function useId2() {
  return useId();
}

/** Basit SVG çubuk grafik (günlük ciro / işlem). */
export function BarChart({ data, height = 180, format }: { data: { label: string; value: number; sub?: number }[]; height?: number; format?: (v: number) => string }) {
  const max = Math.max(1, ...data.map((d) => d.value));
  const W = 100;
  const bw = data.length ? W / data.length : W;
  return (
    <div>
      <svg viewBox={`0 0 ${W} 50`} preserveAspectRatio="none" style={{ height, width: "100%" }} role="img" aria-label="Grafik">
        {[0.25, 0.5, 0.75].map((g) => (
          <line key={g} x1="0" x2={W} y1={50 - g * 46} y2={50 - g * 46} stroke="var(--line)" strokeWidth="0.15" vectorEffect="non-scaling-stroke" />
        ))}
        {data.map((d, i) => {
          const h = (d.value / max) * 46;
          return (
            <g key={i}>
              <rect x={i * bw + bw * 0.15} y={50 - h} width={bw * 0.7} height={Math.max(h, d.value > 0 ? 0.6 : 0)} rx="0.3" fill="var(--brand)">
                <title>{`${d.label}: ${format ? format(d.value) : d.value}`}</title>
              </rect>
            </g>
          );
        })}
      </svg>
      <div className="mt-1 flex justify-between font-mono text-[11px] text-muted">
        <span>{data[0]?.label}</span>
        <span>{data[data.length - 1]?.label}</span>
      </div>
    </div>
  );
}

export function ProgressRow({ label, value, max, right, tone = "brand" }: { label: string; value: number; max: number; right?: ReactNode; tone?: "brand" | "ok" }) {
  const w = max > 0 ? Math.max(2, (value / max) * 100) : 0;
  return (
    <div className="py-1.5">
      <div className="mb-1 flex items-center justify-between text-sm">
        <span className="truncate font-medium">{label}</span>
        <span className="ml-3 shrink-0 text-muted">{right}</span>
      </div>
      <div className="h-1.5 rounded-[2px] bg-surface2">
        <div className={cn("h-1.5 rounded-[2px]", tone === "ok" ? "bg-ok" : "bg-brand")} style={{ width: `${w}%` }} />
      </div>
    </div>
  );
}
