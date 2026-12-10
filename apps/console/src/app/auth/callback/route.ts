import { NextRequest, NextResponse } from "next/server";
import { areaFromHost, clientFor, type Area } from "@/lib/env";
import { exchangeCode } from "@/lib/oidc";
import { SESSION_MAX_AGE, cookieOpts, openAny, sessionCookies } from "@/lib/session";
import { safePath } from "@/lib/util";

export const dynamic = "force-dynamic";

interface Flow {
  v: string;
  s: string;
  n: string;
  r: string;
  a: Area;
  t: number;
}

function page(title: string, msg: string, href: string, status = 400) {
  const html = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>${title}</title>
<style>:root{--bg:#f4f2ec;--s:#fbfaf6;--l:#d6d1c4;--i:#1c1b17;--m:#5d594f;--b:#145c45}@media(prefers-color-scheme:dark){:root{--bg:#151411;--s:#1c1b17;--l:#37342d;--i:#ece8dc;--m:#a39e92;--b:#6fc2a0}}
body{font-family:Inter,ui-sans-serif,system-ui,sans-serif;display:grid;place-items:center;min-height:100vh;margin:0;padding:16px;background:var(--bg);color:var(--i)}
.c{max-width:440px;background:var(--s);border:1px solid var(--l);border-radius:6px;padding:32px}h2{font:400 30px/1.1 Georgia,serif;margin:0 0 10px;letter-spacing:-.015em}p{color:var(--m);line-height:1.6;margin:0}
a{display:inline-flex;margin-top:20px;background:var(--i);color:var(--bg);border:1px solid var(--i);padding:11px 18px;border-radius:4px;text-decoration:none;font-weight:600}a:hover{background:var(--b);border-color:var(--b);color:#fff}</style>
<body><div class="c"><h2>${title}</h2><p>${msg}</p><a href="${href}">Tekrar dene</a></div>`;
  return new NextResponse(html, { status, headers: { "content-type": "text/html; charset=utf-8" } });
}

export async function GET(req: NextRequest) {
  const q = req.nextUrl.searchParams;
  const flow = await openAny<Flow>(req.cookies.get("pgw_oidc")?.value ?? "");
  const area: Area = flow?.a ?? areaFromHost(req.headers.get("host"), "") ?? "merchant";
  const retry = "/auth/login?area=" + area;
  if (q.get("error")) return page("Giriş tamamlanamadı", q.get("error_description") || q.get("error") || "", retry, 400);
  if (!flow || Date.now() - flow.t > 10 * 60_000) return page("Oturum süresi doldu", "Giriş işlemi zaman aşımına uğradı.", retry);
  if (!q.get("code") || q.get("state") !== flow.s) return page("Geçersiz istek", "Durum (state) doğrulaması başarısız.", retry);
  try {
    const session = await exchangeCode(area, q.get("code")!, flow.v, flow.n);
    const home = area === "admin" ? "/admin" : "/merchant";
    const base = clientFor(area).base;
    // Host tabanlı dağıtımda ("/" panel köküne yazılır) yönlendirme yolu önek içermeyebilir.
    const hostBased = areaFromHost(req.headers.get("host"), "") !== null;
    const target = safePath(flow.r) || (hostBased ? "/" : home);
    const res = NextResponse.redirect(new URL(target, base));
    for (const c of await sessionCookies(session)) res.cookies.set(c.name, c.value, cookieOpts(SESSION_MAX_AGE));
    res.cookies.set("pgw_oidc", "", { ...cookieOpts(0), maxAge: 0 });
    return res;
  } catch (e) {
    return page("Giriş tamamlanamadı", e instanceof Error ? e.message : "Bilinmeyen hata", retry, 502);
  }
}
