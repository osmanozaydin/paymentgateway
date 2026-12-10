import { NextResponse, type NextRequest } from "next/server";
import { areaFromHost, env, type Area } from "@/lib/env";
import { refreshSession } from "@/lib/oidc";
import { SESSION_COOKIE_PREFIX, SESSION_MAX_AGE, cookieOpts, readSession, sessionCookies, type Session } from "@/lib/session";

/**
 * Konsol proxy'si (Next 16 "proxy"):
 *  1) host'a göre panel/admin alanına yeniden yazar (panel.* → /merchant/*, admin.* → /admin/*)
 *  2) oturumsuz istekleri SSO girişine yönlendirir
 *  3) access token süresi dolmak üzereyse refresh token ile yeniler (çerezi ve istek çerezini günceller)
 */

// Aynı anda gelen istekler aynı refresh token'ı çift kullanıp rotasyonu bozmasın diye tek uçuşta paylaşılır.
const inflight = new Map<string, Promise<Session>>();

function refresh(area: Area, s: Session): Promise<Session> {
  let p = inflight.get(s.rt);
  if (!p) {
    p = refreshSession(area, s.rt).finally(() => setTimeout(() => inflight.delete(s.rt), 15_000));
    inflight.set(s.rt, p);
  }
  return p;
}

const PUBLIC_PREFIXES = ["/_next", "/auth/", "/healthz", "/favicon", "/robots.txt"];

export async function proxy(req: NextRequest) {
  const { pathname, search } = req.nextUrl;
  const host = req.headers.get("host");
  if (pathname === "/healthz" || pathname.startsWith("/_next") || pathname.startsWith("/favicon")) return NextResponse.next();

  const hostArea = areaFromHost(host, "");
  const area: Area | null = hostArea ?? areaFromHost(host, pathname);

  // Yol yeniden yazma (yalnızca host tabanlı dağıtımda)
  let rewriteTo: string | null = null;
  if (hostArea) {
    const isInfra = pathname.startsWith("/auth/") || pathname.startsWith("/bff/");
    if (!isInfra) rewriteTo = `/${hostArea}${pathname === "/" ? "" : pathname}`;
  } else if (pathname === "/") {
    return NextResponse.redirect(new URL("/merchant", req.url));
  }

  if (PUBLIC_PREFIXES.some((p) => pathname.startsWith(p))) return NextResponse.next();

  // Oturum denetimi
  const session = await readSession(req.cookies);
  const isBff = pathname.startsWith("/bff/");
  const effArea: Area = area ?? "merchant";
  if (!session) {
    if (isBff) return NextResponse.json({ error: { code: "unauthorized", message: "Oturum bulunamadı" } }, { status: 401 });
    const u = new URL("/auth/login", req.url);
    u.searchParams.set("returnTo", pathname + search);
    u.searchParams.set("area", effArea);
    return NextResponse.redirect(u);
  }
  if (effArea === "admin" && session.user.roles.length === 0) {
    return new NextResponse("Bu alana erişim yetkiniz yok", { status: 403 });
  }

  const passHeaders = new Headers(req.headers);
  const respond = (headers: Headers) =>
    rewriteTo ? NextResponse.rewrite(new URL(rewriteTo + search, req.url), { request: { headers } }) : NextResponse.next({ request: { headers } });

  // Süresi dolmak üzere: yenile
  const now = Math.floor(Date.now() / 1000);
  if (session.exp - now < 60) {
    try {
      const fresh = await refresh(effArea, session);
      const cookies = await sessionCookies(fresh);
      const kept = req.cookies.getAll().filter((c) => !c.name.startsWith(SESSION_COOKIE_PREFIX));
      passHeaders.set("cookie", [...kept, ...cookies].map((c) => `${c.name}=${c.value}`).join("; "));
      const res = respond(passHeaders);
      for (const c of cookies) res.cookies.set(c.name, c.value, cookieOpts(SESSION_MAX_AGE));
      // artık kullanılmayan eski parçaları temizle
      for (const c of req.cookies.getAll()) {
        if (c.name.startsWith(SESSION_COOKIE_PREFIX) && !cookies.some((n) => n.name === c.name)) res.cookies.set(c.name, "", { ...cookieOpts(0), maxAge: 0 });
      }
      return res;
    } catch {
      if (isBff) return NextResponse.json({ error: { code: "unauthorized", message: "Oturum süresi doldu" } }, { status: 401 });
      const u = new URL("/auth/login", req.url);
      u.searchParams.set("returnTo", pathname + search);
      u.searchParams.set("area", effArea);
      const res = NextResponse.redirect(u);
      for (const c of req.cookies.getAll()) if (c.name.startsWith(SESSION_COOKIE_PREFIX)) res.cookies.set(c.name, "", { ...cookieOpts(0), maxAge: 0 });
      return res;
    }
  }
  return respond(passHeaders);
}

export const config = { matcher: ["/((?!_next/static|_next/image|favicon.ico).*)"] };

// env dosyasının import edildiğinden emin olmak için (tree-shaking'e karşı)
void env;
