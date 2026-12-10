import { NextRequest, NextResponse } from "next/server";
import { areaFromHost, type Area } from "@/lib/env";
import { logoutUrl } from "@/lib/oidc";
import { SESSION_COOKIE_PREFIX, cookieOpts, readSession } from "@/lib/session";

export const dynamic = "force-dynamic";

export async function GET(req: NextRequest) {
  const area: Area = areaFromHost(req.headers.get("host"), "") ?? (req.nextUrl.searchParams.get("area") === "admin" ? "admin" : "merchant");
  const session = await readSession(req.cookies);
  const res = NextResponse.redirect(logoutUrl(area, session?.idt ?? ""));
  for (const c of req.cookies.getAll()) if (c.name.startsWith(SESSION_COOKIE_PREFIX)) res.cookies.set(c.name, "", { ...cookieOpts(0), maxAge: 0 });
  return res;
}
