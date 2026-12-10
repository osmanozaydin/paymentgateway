import { docPages, type DocPage } from "@/lib/docs-nav";

/**
 * MCP sunucusu için doküman metni. Kaynak, sitenin kendi doküman sayfalarıdır: sayfa sunucu tarafında
 * render edilir, <article> içeriği sade Markdown'a çevrilir. Böylece MCP'nin verdiği bilgi her zaman
 * yayındaki dokümanla aynıdır; ayrı bir içerik kopyası tutulmaz.
 */

export type DocText = DocPage & { markdown: string };

const TTL_MS = 10 * 60 * 1000;
let cache: { at: number; base: string; pages: Map<string, DocText> } | null = null;

const entities: Record<string, string> = { amp: "&", lt: "<", gt: ">", quot: '"', apos: "'", nbsp: " ", "#39": "'", "#x27": "'", "#x2F": "/" };

function decode(s: string): string {
  return s.replace(/&(#x[0-9a-f]+|#\d+|[a-z]+\d*);/gi, (m, e: string) => {
    if (entities[e] !== undefined) return entities[e];
    if (e[0] === "#") {
      const n = e[1] === "x" || e[1] === "X" ? parseInt(e.slice(2), 16) : parseInt(e.slice(1), 10);
      return Number.isFinite(n) ? String.fromCodePoint(n) : m;
    }
    return m;
  });
}

const strip = (s: string) => decode(s.replace(/<[^>]+>/g, "")).replace(/[ \t]+/g, " ").trim();

/** Doküman sayfasının HTML'indeki <article> içeriğini Markdown'a çevirir (başlık, paragraf, liste, tablo, kod). */
export function htmlToMarkdown(html: string): string {
  const m = html.match(/<article[^>]*>([\s\S]*?)<\/article>/i);
  let s = m ? m[1] : html;
  s = s.replace(/<(script|style|svg|button|noscript)[\s\S]*?<\/\1>/gi, "");
  // Kod blokları: içerik korunur, sonra yer tutucuyla geri konur.
  const blocks: string[] = [];
  s = s.replace(/<pre[^>]*>([\s\S]*?)<\/pre>/gi, (_, body: string) => {
    blocks.push("```\n" + decode(body.replace(/<[^>]+>/g, "")).replace(/\n+$/, "") + "\n```");
    return `\n\n@@BLOCK${blocks.length - 1}@@\n\n`;
  });
  // Tablolar
  s = s.replace(/<table[^>]*>([\s\S]*?)<\/table>/gi, (_, body: string) => {
    const rows = [...body.matchAll(/<tr[^>]*>([\s\S]*?)<\/tr>/gi)].map((r) => [...r[1].matchAll(/<t[hd][^>]*>([\s\S]*?)<\/t[hd]>/gi)].map((c) => strip(c[1]).replace(/\|/g, "\\|")));
    if (!rows.length) return "";
    const width = Math.max(...rows.map((r) => r.length));
    const line = (r: string[]) => "| " + Array.from({ length: width }, (_, i) => r[i] ?? "").join(" | ") + " |";
    const out = [line(rows[0]), "|" + " --- |".repeat(width), ...rows.slice(1).map(line)];
    blocks.push(out.join("\n"));
    return `\n\n@@BLOCK${blocks.length - 1}@@\n\n`;
  });
  s = s
    .replace(/<h1[^>]*>([\s\S]*?)<\/h1>/gi, (_, t) => `\n\n# ${strip(t)}\n\n`)
    .replace(/<h2[^>]*>([\s\S]*?)<\/h2>/gi, (_, t) => `\n\n## ${strip(t)}\n\n`)
    .replace(/<h3[^>]*>([\s\S]*?)<\/h3>/gi, (_, t) => `\n\n### ${strip(t)}\n\n`)
    .replace(/<code[^>]*>([\s\S]*?)<\/code>/gi, (_, t) => "`" + strip(t) + "`")
    .replace(/<(b|strong)[^>]*>([\s\S]*?)<\/\1>/gi, (_, __, t) => `**${strip(t)}**`)
    .replace(/<a [^>]*href="([^"]+)"[^>]*>([\s\S]*?)<\/a>/gi, (_, h: string, t) => {
      const href = decode(h);
      return `[${strip(t)}](${href.startsWith("/") ? "https://paymentgateway.com.tr" + href : href})`;
    })
    .replace(/<li[^>]*>/gi, "\n- ")
    .replace(/<\/(p|div|li|ul|ol|header|section)>/gi, "\n")
    .replace(/<br\s*\/?>/gi, "\n")
    .replace(/<\/span>/gi, "</span> ");
  s = decode(s.replace(/<[^>]+>/g, ""));
  s = s
    .split("\n")
    .map((l) => l.replace(/[ \t]+/g, " ").trimEnd())
    .join("\n")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
  return s.replace(/@@BLOCK(\d+)@@/g, (_, i) => blocks[Number(i)]);
}

async function fetchPage(base: string, page: DocPage): Promise<DocText> {
  try {
    const res = await fetch(base + page.href, { signal: AbortSignal.timeout(8000), headers: { "x-pgw-mcp": "1" } });
    const md = res.ok ? htmlToMarkdown(await res.text()) : "";
    return { ...page, markdown: md || page.desc };
  } catch {
    return { ...page, markdown: page.desc };
  }
}

/** Tüm doküman sayfalarını (önbellekten) döndürür. */
export async function loadDocs(base: string): Promise<Map<string, DocText>> {
  if (cache && cache.base === base && Date.now() - cache.at < TTL_MS) return cache.pages;
  const pages = new Map<string, DocText>();
  const list = await Promise.all(docPages.map((p) => fetchPage(base, p)));
  for (const p of list) pages.set(p.href, p);
  cache = { at: Date.now(), base, pages };
  return pages;
}

const fold = (s: string) =>
  s
    .toLocaleLowerCase("tr")
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .replace(/ı/g, "i");

/** Basit terim puanlaması: başlık > açıklama > gövde. En iyi eşleşmeleri ve bağlam parçasını döndürür. */
export function searchDocs(pages: Map<string, DocText>, query: string, limit = 5) {
  const terms = fold(query)
    .split(/[^a-z0-9_]+/)
    .filter((t) => t.length > 1);
  if (!terms.length) return [];
  const out: { href: string; title: string; score: number; snippet: string }[] = [];
  for (const p of pages.values()) {
    const title = fold(p.title);
    const desc = fold(p.desc);
    const body = fold(p.markdown);
    let score = 0;
    for (const t of terms) {
      if (title.includes(t)) score += 8;
      if (desc.includes(t)) score += 4;
      let i = body.indexOf(t);
      let n = 0;
      while (i >= 0 && n < 20) {
        n++;
        i = body.indexOf(t, i + t.length);
      }
      score += n;
    }
    if (score === 0) continue;
    const at = Math.max(0, body.indexOf(terms.find((t) => body.includes(t)) ?? terms[0]));
    const start = Math.max(0, at - 160);
    const snippet = (start > 0 ? "…" : "") + p.markdown.slice(start, at + 340).replace(/\s+/g, " ").trim() + "…";
    out.push({ href: p.href, title: p.title, score, snippet });
  }
  return out.sort((a, b) => b.score - a.score).slice(0, limit);
}
