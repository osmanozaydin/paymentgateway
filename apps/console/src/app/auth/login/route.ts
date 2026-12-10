import { NextRequest, NextResponse } from "next/server";
import { areaFromHost, type Area } from "@/lib/env";
import { authorizeUrl, newPkce } from "@/lib/oidc";
import { cookieOpts, sealAny } from "@/lib/session";
import { safePath } from "@/lib/util";

export const dynamic = "force-dynamic";

export async function GET(req: NextRequest) {
  const q = req.nextUrl.searchParams;
  const host = req.headers.get("host");
  const area: Area = areaFromHost(host, "") ?? (q.get("area") === "admin" ? "admin" : "merchant");
  const pkce = newPkce();
  const prompt = q.get("prompt") ?? undefined;
  const url = authorizeUrl(area, pkce, { prompt });
  const res = NextResponse.redirect(url);
  const flow = await sealAny({ v: pkce.verifier, s: pkce.state, n: pkce.nonce, r: safePath(q.get("returnTo")), a: area, t: Date.now() });
  res.cookies.set("pgw_oidc", flow, cookieOpts(600));
  return res;
}
