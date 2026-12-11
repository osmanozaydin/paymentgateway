/**
 * PaymentGateway Node.js istemcisi.
 *
 *   import { PaymentGateway } from "@paymentgateway-tr/node";
 *   const pgw = new PaymentGateway(process.env.PGW_API_KEY!);
 *   const s = await pgw.checkoutSessions.create({ amount: 125000, currency: "TRY", returnUrl: "https://..." });
 *
 * Tutarlar kuruş (en küçük birim) cinsindendir. Bağımlılığı yoktur; Node 18+ yerleşik fetch ve crypto kullanılır.
 */
import { createHmac, randomUUID, timingSafeEqual } from "node:crypto";

export const VERSION = "0.1.0";
export const DEFAULT_BASE_URL = "https://api.paymentgateway.com.tr";

type Json = Record<string, unknown>;

export interface ClientOptions {
  /** Varsayılan: https://api.paymentgateway.com.tr */
  baseUrl?: string;
  /** İstek zaman aşımı (ms). Varsayılan 60000 — 3D başlatma ve banka çağrıları birkaç saniye sürebilir. */
  timeoutMs?: number;
  /** Ağ hatası ve 5xx/429 yanıtlarında yeniden deneme sayısı (yalnızca idempotent ya da Idempotency-Key taşıyan isteklerde). Varsayılan 2. */
  maxRetries?: number;
  /** Test için özel fetch. */
  fetch?: typeof fetch;
}

export interface RequestOptions {
  /** Aynı anahtarla tekrarlanan istek ikinci kez işlem yapmaz; ilk yanıt döner. Ödeme oluştururken önerilir. */
  idempotencyKey?: string;
  signal?: AbortSignal;
}

export type PaymentStatus =
  | "requires_action" | "processing" | "pending" | "authorized" | "captured"
  | "partially_refunded" | "refunded" | "cancelled" | "declined" | "failed";

export interface Card { number: string; expMonth: string; expYear: string; cvv: string; holder: string }
export interface Customer { name?: string; email?: string; phone?: string; ip?: string }

export interface PaymentCreateParams {
  amount: number;
  currency?: string;
  installment?: number;
  kind?: "sale" | "auth";
  secure?: boolean;
  card?: Card;
  cardId?: string;
  saveCard?: boolean;
  customerRef?: string;
  wallet?: { type: "google_pay" | "apple_pay"; token: string };
  accountId?: string;
  merchantOrderId?: string;
  description?: string;
  customer?: Customer;
  returnUrl?: string;
  metadata?: Json;
  [k: string]: unknown;
}

export interface NextAction { kind: "form" | "redirect" | "html"; url?: string; action?: string; method?: string; fields?: Record<string, string> }

export interface Payment {
  id: string; object: "payment"; mode: "test" | "live"; status: PaymentStatus; kind: string;
  amount: number; currency: string; installment: number; capturedAmount: number; refundedAmount: number;
  secure: boolean; merchantOrderId: string; description: string; wallet?: string; cardId?: string;
  nextAction?: NextAction; error?: { kind?: string; code?: string; message?: string };
  metadata?: Json; createdAt: string; [k: string]: unknown;
}

export interface CheckoutSessionCreateParams {
  amount: number; currency?: string; description?: string; merchantOrderId?: string; returnUrl?: string;
  customer?: Customer; metadata?: Json; expiresInMinutes?: number; maxInstallment?: number;
  saveCard?: boolean; customerRef?: string; embed?: boolean; [k: string]: unknown;
}
export interface CheckoutSession { id: string; url: string; status: string; amount: number; currency: string; expiresAt: string; [k: string]: unknown }

export interface RecurringCreateParams {
  cardId: string; amount: number; currency?: string; description?: string;
  interval: "day" | "week" | "month" | "year"; intervalCount?: number; startAt?: string;
  maxRuns?: number; maxRetries?: number; retryHours?: number; metadata?: Json;
}

export interface List<T> { data: T[]; total?: number }

/** API'nin döndüğü hata. `code` makine tarafından okunabilir; `details` alan bazlı doğrulama hatalarıdır. */
export class PaymentGatewayError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details?: Record<string, string>;
  readonly requestId?: string;
  constructor(status: number, code: string, message: string, details?: Record<string, string>, requestId?: string) {
    super(message);
    this.name = "PaymentGatewayError";
    this.status = status; this.code = code; this.details = details; this.requestId = requestId;
  }
}

/** Ağ hatası / zaman aşımı. İstek sunucuya ulaşmış olabilir: aynı Idempotency-Key ile tekrar deneyin. */
export class PaymentGatewayConnectionError extends Error {
  constructor(message: string, readonly cause?: unknown) { super(message); this.name = "PaymentGatewayConnectionError"; }
}

export class PaymentGateway {
  readonly payments: Payments;
  readonly checkoutSessions: CheckoutSessions;
  readonly cards: Cards;
  readonly recurring: Recurring;
  readonly bins: Bins;
  private readonly baseUrl: string;
  private readonly timeoutMs: number;
  private readonly maxRetries: number;
  private readonly fetchImpl: typeof fetch;

  constructor(private readonly apiKey: string, opts: ClientOptions = {}) {
    if (!apiKey) throw new Error("PaymentGateway: API anahtarı gerekli");
    this.baseUrl = (opts.baseUrl ?? DEFAULT_BASE_URL).replace(/\/+$/, "");
    this.timeoutMs = opts.timeoutMs ?? 60_000;
    this.maxRetries = opts.maxRetries ?? 2;
    this.fetchImpl = opts.fetch ?? globalThis.fetch;
    this.payments = new Payments(this);
    this.checkoutSessions = new CheckoutSessions(this);
    this.cards = new Cards(this);
    this.recurring = new Recurring(this);
    this.bins = new Bins(this);
  }

  /** Düşük seviyeli istek; kaynak sınıflarında olmayan uçlar için kullanılabilir. */
  async request<T>(method: string, path: string, body?: unknown, opts: RequestOptions = {}, query?: Record<string, unknown>): Promise<T> {
    let url = this.baseUrl + path;
    if (query) {
      const q = new URLSearchParams();
      for (const [k, v] of Object.entries(query)) if (v !== undefined && v !== null && v !== "") q.set(k, String(v));
      const s = q.toString();
      if (s) url += "?" + s;
    }
    const headers: Record<string, string> = {
      Authorization: `Bearer ${this.apiKey}`,
      Accept: "application/json",
      "User-Agent": `pgw-node/${VERSION}`,
    };
    if (body !== undefined) headers["Content-Type"] = "application/json";
    let idem = opts.idempotencyKey;
    if (!idem && method === "POST") idem = randomUUID(); // güvenli yeniden deneme için her POST'a anahtar
    if (idem) headers["Idempotency-Key"] = idem;

    for (let attempt = 0; ; attempt++) {
      const ctl = new AbortController();
      const timer = setTimeout(() => ctl.abort(), this.timeoutMs);
      opts.signal?.addEventListener("abort", () => ctl.abort(), { once: true });
      let res: Response;
      try {
        res = await this.fetchImpl(url, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal: ctl.signal });
      } catch (e) {
        clearTimeout(timer);
        if (attempt < this.maxRetries && !opts.signal?.aborted) { await sleep(backoff(attempt)); continue; }
        throw new PaymentGatewayConnectionError("PaymentGateway API'ye ulaşılamadı", e);
      }
      clearTimeout(timer);
      if ((res.status >= 500 || res.status === 429) && attempt < this.maxRetries) { await sleep(backoff(attempt)); continue; }
      const text = await res.text();
      let data: any = undefined;
      try { data = text ? JSON.parse(text) : undefined; } catch { /* JSON olmayan yanıt */ }
      if (!res.ok) {
        const err = data?.error ?? {};
        throw new PaymentGatewayError(res.status, err.code ?? `http_${res.status}`, err.message ?? (text || res.statusText), err.details, res.headers.get("X-Request-Id") ?? undefined);
      }
      return data as T;
    }
  }
}

function backoff(attempt: number) { return Math.min(2000, 300 * 2 ** attempt) + Math.floor(Math.random() * 100); }
function sleep(ms: number) { return new Promise((r) => setTimeout(r, ms)); }
const enc = encodeURIComponent;

class Resource { constructor(protected readonly c: PaymentGateway) {} }

export class Payments extends Resource {
  /** Ödeme oluşturur. 3D'de `status: "requires_action"` ve `nextAction` döner; müşteriyi oraya yönlendirin. */
  create(params: PaymentCreateParams, opts?: RequestOptions) { return this.c.request<Payment>("POST", "/v1/payments", params, opts); }
  retrieve(id: string) { return this.c.request<Payment>("GET", `/v1/payments/${enc(id)}`); }
  list(params: { status?: string; q?: string; from?: string; to?: string; limit?: number; offset?: number } = {}) {
    return this.c.request<List<Payment>>("GET", "/v1/payments", undefined, {}, params);
  }
  capture(id: string, amount?: number, opts?: RequestOptions) { return this.c.request<Json>("POST", `/v1/payments/${enc(id)}/capture`, amount === undefined ? {} : { amount }, opts); }
  cancel(id: string, opts?: RequestOptions) { return this.c.request<Json>("POST", `/v1/payments/${enc(id)}/cancel`, {}, opts); }
  refund(id: string, amount?: number, opts?: RequestOptions) { return this.c.request<Json>("POST", `/v1/payments/${enc(id)}/refund`, amount === undefined ? {} : { amount }, opts); }
  /** Bankadan güncel durumu sorgular. */
  query(id: string) { return this.c.request<{ payment: Payment; bank: Json }>("POST", `/v1/payments/${enc(id)}/query`, {}); }
}

export class CheckoutSessions extends Resource {
  /** Barındırılan ödeme sayfası oluşturur; müşteriyi `url` adresine yönlendirin. */
  create(params: CheckoutSessionCreateParams, opts?: RequestOptions) { return this.c.request<CheckoutSession>("POST", "/v1/checkout/sessions", params, opts); }
  retrieve(id: string) { return this.c.request<CheckoutSession>("GET", `/v1/checkout/sessions/${enc(id)}`); }
}

export class Cards extends Resource {
  create(params: { card: Card; customerRef: string; [k: string]: unknown }, opts?: RequestOptions) { return this.c.request<Json>("POST", "/v1/cards", params, opts); }
  list(params: { customerRef?: string; limit?: number } = {}) { return this.c.request<List<Json>>("GET", "/v1/cards", undefined, {}, params); }
  retrieve(id: string) { return this.c.request<Json>("GET", `/v1/cards/${enc(id)}`); }
  delete(id: string) { return this.c.request<Json>("DELETE", `/v1/cards/${enc(id)}`); }
}

export class Recurring extends Resource {
  create(params: RecurringCreateParams, opts?: RequestOptions) { return this.c.request<Json>("POST", "/v1/recurring", params, opts); }
  list(params: { status?: string; customerRef?: string; cardId?: string } = {}) { return this.c.request<List<Json>>("GET", "/v1/recurring", undefined, {}, params); }
  retrieve(id: string) { return this.c.request<Json>("GET", `/v1/recurring/${enc(id)}`); }
  update(id: string, params: Partial<Pick<RecurringCreateParams, "amount" | "description" | "cardId" | "maxRuns">>) { return this.c.request<Json>("PATCH", `/v1/recurring/${enc(id)}`, params); }
  pause(id: string) { return this.c.request<Json>("POST", `/v1/recurring/${enc(id)}/pause`, {}); }
  resume(id: string) { return this.c.request<Json>("POST", `/v1/recurring/${enc(id)}/resume`, {}); }
  cancel(id: string) { return this.c.request<Json>("POST", `/v1/recurring/${enc(id)}/cancel`, {}); }
}

export class Bins extends Resource {
  /** Kartın ilk 6–8 hanesinden banka, kart türü ve program bilgisi. */
  retrieve(bin: string) { return this.c.request<Json>("GET", `/v1/bins/${enc(bin)}`); }
}

export interface WebhookEvent<T = Payment> { id: string; type: string; createdAt: string; data: T; [k: string]: unknown }

export class WebhookSignatureError extends Error { constructor(m: string) { super(m); this.name = "WebhookSignatureError"; } }

/**
 * `X-Pgw-Signature` başlığını (t=<unix>,v1=<hex>) doğrular ve olayı döner. Gövdeyi JSON'a çevirmeden, ham haliyle verin
 * (Express: `express.raw({ type: "application/json" })`). Varsayılan zaman toleransı 300 sn.
 */
export function constructEvent<T = Payment>(rawBody: string | Uint8Array, signatureHeader: string | null | undefined, secret: string, toleranceSec = 300, nowSec = Math.floor(Date.now() / 1000)): WebhookEvent<T> {
  const body = typeof rawBody === "string" ? rawBody : new TextDecoder().decode(rawBody);
  if (!signatureHeader) throw new WebhookSignatureError("imza başlığı yok");
  let t = "", sigs: string[] = [];
  for (const part of signatureHeader.split(",")) {
    const [k, v] = part.trim().split("=", 2);
    if (k === "t") t = v ?? "";
    else if (k === "v1" && v) sigs.push(v);
  }
  const ts = Number(t);
  if (!t || !Number.isFinite(ts) || !sigs.length) throw new WebhookSignatureError("imza başlığı hatalı");
  if (Math.abs(nowSec - ts) > toleranceSec) throw new WebhookSignatureError("imza zaman aşımına uğramış");
  const want = Buffer.from(createHmac("sha256", secret).update(`${t}.${body}`).digest("hex"));
  const ok = sigs.some((s) => { const b = Buffer.from(s); return b.length === want.length && timingSafeEqual(b, want); });
  if (!ok) throw new WebhookSignatureError("imza doğrulanamadı");
  return JSON.parse(body) as WebhookEvent<T>;
}

export const webhooks = { constructEvent };
export default PaymentGateway;
