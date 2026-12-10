"use client";
// Tarayıcı tarafı API istemcisi: tüm istekler /bff üzerinden gider (token sunucuda eklenir).
import useSWR, { type SWRConfiguration } from "swr";

export class ApiError extends Error {
  status: number;
  code: string;
  details?: Record<string, string> | unknown;
  constructor(status: number, code: string, message: string, details?: unknown) {
    super(message);
    this.status = status;
    this.code = code;
    this.details = details;
  }
  /** Alan bazlı doğrulama hataları (422). */
  get fields(): Record<string, string> {
    return this.details && typeof this.details === "object" ? (this.details as Record<string, string>) : {};
  }
}

export async function api<T = unknown>(path: string, opts: { method?: string; body?: unknown; headers?: Record<string, string>; raw?: boolean } = {}): Promise<T> {
  const method = opts.method ?? "GET";
  const headers: Record<string, string> = { Accept: "application/json", ...(opts.headers ?? {}) };
  if (method !== "GET") headers["x-pgw-csrf"] = "1";
  let body: BodyInit | undefined;
  if (opts.body !== undefined) {
    if (typeof opts.body === "string" || opts.body instanceof Blob) body = opts.body as BodyInit;
    else {
      headers["Content-Type"] = "application/json";
      body = JSON.stringify(opts.body);
    }
  }
  const res = await fetch("/bff" + path, { method, headers, body, cache: "no-store" });
  if (res.status === 401 && typeof window !== "undefined") {
    // Yeniden girişten hemen sonra yine 401 geliyorsa (token API tarafından reddediliyor) sonsuz yönlendirme döngüsüne girme.
    let last = 0;
    try {
      last = Number(sessionStorage.getItem("pgw-relogin") || 0);
    } catch {
      /* depolama yok */
    }
    if (Date.now() - last > 10_000) {
      try {
        sessionStorage.setItem("pgw-relogin", String(Date.now()));
      } catch {
        /* depolama yok */
      }
      window.location.href = "/auth/login?returnTo=" + encodeURIComponent(window.location.pathname + window.location.search);
      throw new ApiError(401, "unauthorized", "Oturum süresi doldu");
    }
    throw new ApiError(401, "unauthorized", "Oturum doğrulanamadı. Çıkış yapıp yeniden giriş yapın; sorun sürerse sistem yöneticisine bildirin.");
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  let json: unknown = undefined;
  try {
    json = text ? JSON.parse(text) : undefined;
  } catch {
    /* JSON olmayan yanıt */
  }
  if (!res.ok) {
    const e = (json as { error?: { code?: string; message?: string; details?: unknown } } | undefined)?.error;
    throw new ApiError(res.status, e?.code ?? "error", e?.message ?? `İstek başarısız (HTTP ${res.status})`, e?.details);
  }
  return (json ?? (text as unknown)) as T;
}

const fetcher = (path: string) => api(path);

/** SWR sarmalayıcısı: path null ise istek yapılmaz. */
export function useApi<T = unknown>(path: string | null, cfg?: SWRConfiguration) {
  return useSWR<T, ApiError>(path, fetcher as (p: string) => Promise<T>, { revalidateOnFocus: false, shouldRetryOnError: false, ...cfg });
}

// ---- Biçimlendiriciler ----
const SYMBOLS: Record<string, string> = { TRY: "₺", USD: "$", EUR: "€", GBP: "£" };

export function money(minor: number | undefined | null, currency = "TRY"): string {
  const v = (minor ?? 0) / 100;
  return v.toLocaleString("tr-TR", { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + " " + (SYMBOLS[currency] ?? currency);
}

export function num(n: number | undefined | null): string {
  return (n ?? 0).toLocaleString("tr-TR");
}

export function dt(iso?: string | null, withSeconds = false): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (isNaN(d.getTime())) return "—";
  return d.toLocaleString("tr-TR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", second: withSeconds ? "2-digit" : undefined, timeZone: "Europe/Istanbul" });
}

export function pct(n: number | undefined | null, digits = 1): string {
  return (n ?? 0).toLocaleString("tr-TR", { minimumFractionDigits: digits, maximumFractionDigits: digits }) + "%";
}

/** "125,50" veya "125.50" → 12550 (kuruş). Geçersizse NaN. */
export function parseMoney(s: string): number {
  const t = s.trim().replace(/\s/g, "");
  if (!t) return NaN;
  const norm = t.includes(",") ? t.replace(/\./g, "").replace(",", ".") : t;
  const n = Number(norm);
  return Number.isFinite(n) ? Math.round(n * 100) : NaN;
}

export const isoDay = (d: Date) => d.toISOString().slice(0, 10);
