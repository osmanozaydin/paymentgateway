// SSO ile OpenID Connect (authorization code + PKCE) — sunucu tarafı.
import { createRemoteJWKSet, jwtVerify, decodeJwt } from "jose";
import { createHash, randomBytes } from "node:crypto";
import { Area, clientFor, env } from "./env";
import type { Session } from "./session";

const b64u = (b: Buffer) => b.toString("base64url");

export function newPkce() {
  const verifier = b64u(randomBytes(48));
  const challenge = b64u(createHash("sha256").update(verifier).digest());
  return { verifier, challenge, state: b64u(randomBytes(16)), nonce: b64u(randomBytes(16)) };
}

export function authorizeUrl(area: Area, p: { challenge: string; state: string; nonce: string }, opts: { prompt?: string } = {}) {
  const c = clientFor(area);
  const u = new URL(env.ssoUrl + "/authorize");
  u.searchParams.set("response_type", "code");
  u.searchParams.set("client_id", c.id);
  u.searchParams.set("redirect_uri", c.base + "/auth/callback");
  u.searchParams.set("scope", "openid profile email offline_access");
  u.searchParams.set("state", p.state);
  u.searchParams.set("nonce", p.nonce);
  u.searchParams.set("code_challenge", p.challenge);
  u.searchParams.set("code_challenge_method", "S256");
  if (opts.prompt) u.searchParams.set("prompt", opts.prompt);
  return u.toString();
}

const jwks = createRemoteJWKSet(new URL(env.ssoInternalUrl + "/.well-known/jwks.json"), { cooldownDuration: 10_000 });

async function tokenRequest(area: Area, form: Record<string, string>) {
  const c = clientFor(area);
  const res = await fetch(env.ssoInternalUrl + "/token", {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded", Authorization: "Basic " + Buffer.from(`${encodeURIComponent(c.id)}:${encodeURIComponent(c.secret)}`).toString("base64") },
    body: new URLSearchParams(form),
    cache: "no-store",
  });
  const j = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(j.error_description || j.error || `token HTTP ${res.status}`);
  return j as { access_token: string; id_token: string; refresh_token: string; expires_in: number };
}

async function toSession(area: Area, t: Awaited<ReturnType<typeof tokenRequest>>, nonce?: string): Promise<Session> {
  const c = clientFor(area);
  const { payload } = await jwtVerify(t.id_token, jwks, { issuer: env.ssoUrl, audience: c.id, algorithms: ["ES256"] });
  if (nonce !== undefined && payload.nonce !== nonce) throw new Error("nonce uyuşmuyor");
  const at = decodeJwt(t.access_token);
  const p = payload as Record<string, unknown>;
  return {
    at: t.access_token,
    rt: t.refresh_token,
    idt: t.id_token,
    exp: (at.exp as number) ?? Math.floor(Date.now() / 1000) + t.expires_in,
    user: {
      sub: String(p.sub),
      email: String(p.email ?? ""),
      name: String(p.name ?? ""),
      roles: (p.roles as string[]) ?? [],
      tid: String(p.tid ?? ""),
      tname: String(p.tname ?? ""),
      trole: String(p.trole ?? ""),
    },
  };
}

export async function exchangeCode(area: Area, code: string, verifier: string, nonce: string): Promise<Session> {
  const c = clientFor(area);
  const t = await tokenRequest(area, { grant_type: "authorization_code", code, redirect_uri: c.base + "/auth/callback", code_verifier: verifier });
  return toSession(area, t, nonce);
}

export async function refreshSession(area: Area, rt: string): Promise<Session> {
  const t = await tokenRequest(area, { grant_type: "refresh_token", refresh_token: rt });
  return toSession(area, t);
}

export function logoutUrl(area: Area, idToken: string) {
  const c = clientFor(area);
  const u = new URL(env.ssoUrl + "/logout");
  if (idToken) u.searchParams.set("id_token_hint", idToken);
  u.searchParams.set("post_logout_redirect_uri", c.base + "/");
  return u.toString();
}
