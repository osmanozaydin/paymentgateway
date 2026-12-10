import { docPages } from "@/lib/docs-nav";
import { loadDocs, searchDocs } from "@/lib/mcp-docs";
import { continue3DS, createPayment, verifyWebhook } from "@/lib/samples";
import { capabilityLabels, groupLabels, loadProviders, urls, type Capability } from "@/lib/site";

/**
 * paymentgateway.com.tr geliştirici dokümanı için MCP sunucusu (Streamable HTTP, durumsuz).
 * Yalnızca herkese açık doküman ve sağlayıcı kataloğunu okur; kimlik doğrulama gerektirmez,
 * hiçbir ödeme işlemi yapmaz ve API anahtarı istemez.
 */
export const dynamic = "force-dynamic";

const PROTOCOL_VERSIONS = ["2025-06-18", "2025-03-26", "2024-11-05"];
const SERVER = { name: "paymentgateway-docs", title: "Payment Gateway geliştirici dokümanı", version: "1.0.0" };
const INSTRUCTIONS =
  "Payment Gateway (paymentgateway.com.tr) Türk bankaları ve ödeme kuruluşları için tek API sunan bir ödeme altyapısıdır. " +
  "Entegrasyon sorularında önce search_docs ile ilgili sayfayı bulun, ardından get_doc ile tam metni okuyun. " +
  "Hangi bankanın hangi işlemi desteklediği için list_providers, hazır istek kodu için get_code_sample kullanın. " +
  "API tabanı " + urls.api + ", test anahtarları pgw_test_ ile başlar. Kart verisi yalnızca sunucudan gönderilmelidir.";

const samples = { create_payment: createPayment, verify_webhook: verifyWebhook, continue_3ds: continue3DS } as const;

const tools = [
  {
    name: "search_docs",
    title: "Dokümanda ara",
    description: "Geliştirici dokümanında anahtar kelimeyle arar; en ilgili sayfaları kısa bağlam parçasıyla döndürür. Türkçe veya İngilizce terim kullanılabilir (ör. '3D Secure', 'webhook imza', 'taksit', 'iade').",
    inputSchema: {
      type: "object",
      properties: { query: { type: "string", description: "Aranacak ifade" }, limit: { type: "integer", minimum: 1, maximum: 10, default: 5 } },
      required: ["query"],
    },
    annotations: { readOnlyHint: true, openWorldHint: false },
  },
  {
    name: "get_doc",
    title: "Doküman sayfasını oku",
    description: "Bir doküman sayfasının tam içeriğini Markdown olarak döndürür. path, list_docs veya search_docs'tan gelen yoldur (ör. /docs/payments).",
    inputSchema: { type: "object", properties: { path: { type: "string", description: "Sayfa yolu, ör. /docs/webhooks" } }, required: ["path"] },
    annotations: { readOnlyHint: true, openWorldHint: false },
  },
  {
    name: "list_docs",
    title: "Doküman sayfalarını listele",
    description: "Tüm doküman sayfalarını grup, başlık ve kısa açıklamayla listeler.",
    inputSchema: { type: "object", properties: {} },
    annotations: { readOnlyHint: true, openWorldHint: false },
  },
  {
    name: "list_providers",
    title: "Banka ve ödeme kuruluşlarını listele",
    description: "Desteklenen sanal POS sağlayıcılarını, desteklediği işlemleri (3D satış, ön provizyon, iade, puan…), taksit üst sınırını ve para birimlerini döndürür. code alanı API'de sağlayıcı hesabı açarken kullanılır.",
    inputSchema: {
      type: "object",
      properties: {
        group: { type: "string", enum: ["bank", "participation", "psp", "intl"], description: "bank: banka, participation: katılım bankası, psp: ödeme kuruluşu, intl: uluslararası (Stripe, Adyen)" },
        capability: { type: "string", enum: Object.keys(capabilityLabels), description: "Yalnızca bu işlemi destekleyenler" },
      },
    },
    annotations: { readOnlyHint: true, openWorldHint: false },
  },
  {
    name: "get_code_sample",
    title: "Kod örneği al",
    description: "Hazır entegrasyon kodu döndürür. topic: create_payment (ödeme oluşturma), verify_webhook (webhook imza doğrulama), continue_3ds (3D yönlendirmesi). lang verilmezse tüm diller gelir.",
    inputSchema: {
      type: "object",
      properties: {
        topic: { type: "string", enum: Object.keys(samples) },
        lang: { type: "string", enum: ["curl", "node", "php", "python", "csharp", "go", "js"] },
      },
      required: ["topic"],
    },
    annotations: { readOnlyHint: true, openWorldHint: false },
  },
];

type RpcRequest = { jsonrpc?: string; id?: string | number | null; method?: string; params?: Record<string, unknown> };
type ToolResult = { content: { type: "text"; text: string }[]; isError?: boolean };

const text = (t: string, isError = false): ToolResult => ({ content: [{ type: "text", text: t }], ...(isError ? { isError: true } : {}) });

/** Doküman sayfaları bu sunucunun kendisinden okunur: üretimde döngü (loopback) adresi, geliştirmede istek kökü. */
function selfBase(req: Request): string {
  if (process.env.SITE_INTERNAL_URL) return process.env.SITE_INTERNAL_URL;
  if (process.env.NODE_ENV !== "production") return new URL(req.url).origin;
  return `http://127.0.0.1:${process.env.PORT ?? 3000}`;
}

async function callTool(req: Request, name: string, args: Record<string, unknown>): Promise<ToolResult> {
  switch (name) {
    case "list_docs": {
      let out = "";
      let group = "";
      for (const p of docPages) {
        if (p.group !== group) out += `\n## ${(group = p.group)}\n`;
        out += `- ${p.title} (${p.href}): ${p.desc}\n`;
      }
      return text(out.trim());
    }
    case "search_docs": {
      const q = String(args.query ?? "").trim();
      if (!q) return text("query boş olamaz", true);
      const limit = Math.min(10, Math.max(1, Number(args.limit) || 5));
      const hits = searchDocs(await loadDocs(selfBase(req)), q, limit);
      if (!hits.length) return text(`"${q}" için sonuç bulunamadı. list_docs ile sayfa listesine bakabilirsiniz.`);
      return text(hits.map((h, i) => `${i + 1}. ${h.title} — ${h.href}\n   ${h.snippet}`).join("\n\n"));
    }
    case "get_doc": {
      let path = String(args.path ?? "").trim();
      try {
        if (/^https?:\/\//.test(path)) path = new URL(path).pathname;
      } catch {
        /* yol olarak kullan */
      }
      path = "/" + path.replace(/^\/+|\/+$/g, "");
      if (!path.startsWith("/docs")) path = "/docs" + (path === "/" ? "" : path);
      const page = (await loadDocs(selfBase(req))).get(path);
      if (!page) return text(`Sayfa bulunamadı: ${path}. Geçerli yollar: ${docPages.map((p) => p.href).join(", ")}`, true);
      return text(`# ${page.title}\nKaynak: ${urls.site}${page.href}\n\n${page.markdown}`);
    }
    case "list_providers": {
      const all = await loadProviders();
      if (!all) return text("Sağlayıcı kataloğu şu an alınamadı; birazdan tekrar deneyin. Statik liste: " + urls.site + "/docs/providers", true);
      const cap = args.capability as Capability | undefined;
      const list = all.filter((p) => (!args.group || p.group === args.group) && (!cap || p.capabilities.includes(cap)));
      if (!list.length) return text("Filtreye uyan sağlayıcı yok.");
      const lines = list.map(
        (p) =>
          `- ${p.name} (code: ${p.code}, ${groupLabels[p.group]}): ${p.capabilities.map((c) => capabilityLabels[c] ?? c).join(", ")}; ` +
          `en fazla ${p.maxInstallment} taksit; ${p.currencies.join("/")}` +
          (p.threeDModels?.length ? `; 3D modelleri: ${p.threeDModels.join(", ")}` : ""),
      );
      return text(`${list.length} sağlayıcı:\n${lines.join("\n")}`);
    }
    case "get_code_sample": {
      const set = samples[String(args.topic) as keyof typeof samples];
      if (!set) return text(`Bilinmeyen konu. Seçenekler: ${Object.keys(samples).join(", ")}`, true);
      const chosen = args.lang ? set.filter((s) => s.lang === args.lang) : set;
      if (!chosen.length) return text(`Bu konu için ${String(args.lang)} örneği yok. Mevcut: ${set.map((s) => s.lang).join(", ")}`, true);
      return text(chosen.map((s) => `### ${s.label}\n\`\`\`${s.lang === "csharp" ? "cs" : s.lang === "curl" ? "bash" : s.lang}\n${s.code}\n\`\`\``).join("\n\n"));
    }
    default:
      throw Object.assign(new Error(`Bilinmeyen araç: ${name}`), { rpcCode: -32602 });
  }
}

async function handle(req: Request, msg: RpcRequest): Promise<object | null> {
  const id = msg.id ?? null;
  const ok = (result: object) => ({ jsonrpc: "2.0", id, result });
  const err = (code: number, message: string) => ({ jsonrpc: "2.0", id, error: { code, message } });
  if (msg.jsonrpc !== "2.0" || typeof msg.method !== "string") return err(-32600, "Geçersiz istek");
  // Bildirimlere (id yok) yanıt verilmez.
  if (msg.id === undefined) return null;
  switch (msg.method) {
    case "initialize": {
      const asked = String(msg.params?.protocolVersion ?? "");
      return ok({
        protocolVersion: PROTOCOL_VERSIONS.includes(asked) ? asked : PROTOCOL_VERSIONS[0],
        capabilities: { tools: { listChanged: false } },
        serverInfo: SERVER,
        instructions: INSTRUCTIONS,
      });
    }
    case "ping":
      return ok({});
    case "tools/list":
      return ok({ tools });
    case "tools/call": {
      const name = String(msg.params?.name ?? "");
      const args = (msg.params?.arguments ?? {}) as Record<string, unknown>;
      try {
        return ok(await callTool(req, name, args));
      } catch (e) {
        const code = (e as { rpcCode?: number }).rpcCode;
        if (code) return err(code, (e as Error).message);
        return ok(text("Araç çalışırken hata oluştu: " + (e as Error).message, true));
      }
    }
    default:
      return err(-32601, `Desteklenmeyen yöntem: ${msg.method}`);
  }
}

const cors = {
  "Access-Control-Allow-Origin": "*",
  "Access-Control-Allow-Methods": "POST, GET, OPTIONS, DELETE",
  "Access-Control-Allow-Headers": "Content-Type, Accept, Mcp-Session-Id, Mcp-Protocol-Version, Authorization",
  "Access-Control-Expose-Headers": "Mcp-Session-Id",
};

const json = (body: unknown, status = 200) =>
  new Response(body === null ? null : JSON.stringify(body), {
    status,
    headers: { ...cors, "Content-Type": "application/json", "Cache-Control": "no-store" },
  });

export async function POST(req: Request) {
  let body: unknown;
  try {
    body = await req.json();
  } catch {
    return json({ jsonrpc: "2.0", id: null, error: { code: -32700, message: "JSON ayrıştırılamadı" } }, 400);
  }
  if (Array.isArray(body)) {
    if (!body.length || body.length > 20) return json({ jsonrpc: "2.0", id: null, error: { code: -32600, message: "Geçersiz toplu istek" } }, 400);
    const out = (await Promise.all(body.map((m) => handle(req, m as RpcRequest)))).filter(Boolean);
    return out.length ? json(out) : new Response(null, { status: 202, headers: cors });
  }
  const res = await handle(req, body as RpcRequest);
  return res ? json(res) : new Response(null, { status: 202, headers: cors });
}

/** Durumsuz sunucu: sunucudan istemciye SSE akışı yoktur. Tarayıcıdan açılırsa kısa bir açıklama gösterilir. */
export function GET(req: Request) {
  if ((req.headers.get("accept") ?? "").includes("text/event-stream")) {
    return new Response(null, { status: 405, headers: { ...cors, Allow: "POST" } });
  }
  return new Response(
    `Payment Gateway MCP sunucusu (Streamable HTTP).\nBu adresi MCP istemcinize ekleyin: ${urls.site}/mcp\nKurulum: ${urls.site}/docs/mcp\n`,
    { headers: { ...cors, "Content-Type": "text/plain; charset=utf-8" } },
  );
}

export function DELETE() {
  return new Response(null, { status: 405, headers: { ...cors, Allow: "POST" } });
}

export function OPTIONS() {
  return new Response(null, { status: 204, headers: cors });
}
