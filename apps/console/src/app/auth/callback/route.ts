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
<body style="font-family:system-ui;display:grid;place-items:center;min-height:100vh;margin:0;background:#f5f6fa;color:#0f172a"><div style="max-width:440px;background:#fff;padding:36px;border-radius:18px;box-shadow:0 12px 40px #0001;text-align:center">
<h2 style="margin:0 0 8px">${title}</h2><p style="color:#64748b;line-height:1.5">${msg}</p><a href="${href}" style="display:inline-block;margin-top:12px;background:#4f46e5;color:#fff;padding:12px 22px;border-radius:12px;text-decoration:none;font-weight:600">Tekrar dene</a></div>`;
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
