// Yetkili API yönlendirici (BFF): tarayıcı token görmez; oturumdaki access token sunucuda eklenir.
//   /bff/api/<yol>  → API   /<yol>
//   /bff/sso/<yol>  → SSO   /api/<yol>
import { NextRequest, NextResponse } from "next/server";
import { env } from "@/lib/env";
import { readSession } from "@/lib/session";

export const dynamic = "force-dynamic";

async function forward(req: NextRequest, ctx: { params: Promise<{ path: string[] }> }) {
  const { path } = await ctx.params;
  const [target, ...rest] = path;
  const method = req.method;
  // CSRF: çapraz-site formları özel başlığı gönderemez; çerezler ayrıca SameSite=Lax.
  if (method !== "GET" && method !== "HEAD" && req.headers.get("x-pgw-csrf") !== "1") {
    return NextResponse.json({ error: { code: "csrf", message: "Geçersiz istek kaynağı" } }, { status: 403 });
  }
  const session = await readSession(req.cookies);
  if (!session) return NextResponse.json({ error: { code: "unauthorized", message: "Oturum bulunamadı" } }, { status: 401 });

  let base: string;
  if (target === "api") base = env.apiInternalUrl + "/" + rest.join("/");
  else if (target === "sso") base = env.ssoInternalUrl + "/api/" + rest.join("/");
  else return NextResponse.json({ error: { code: "not_found", message: "Bilinmeyen hedef" } }, { status: 404 });

  const headers = new Headers();
  headers.set("Authorization", "Bearer " + session.at);
  for (const h of ["content-type", "idempotency-key", "accept", "x-forwarded-for", "user-agent"]) {
    const v = req.headers.get(h);
    if (v) headers.set(h, v);
  }
  const init: RequestInit & { duplex?: "half" } = { method, headers, cache: "no-store", redirect: "manual" };
  if (method !== "GET" && method !== "HEAD" && req.body) {
    init.body = req.body;
    init.duplex = "half";
  }
  const upstream = await fetch(base + req.nextUrl.search, init).catch(() => null);
  if (!upstream) return NextResponse.json({ error: { code: "upstream_unavailable", message: "Servise ulaşılamadı" } }, { status: 502 });
  const out = new Headers();
  for (const h of ["content-type", "content-disposition", "x-request-id"]) {
    const v = upstream.headers.get(h);
    if (v) out.set(h, v);
  }
  out.set("cache-control", "no-store");
  return new NextResponse(upstream.body, { status: upstream.status, headers: out });
}

export { forward as GET, forward as POST, forward as PUT, forward as PATCH, forward as DELETE };
