// Şifreli (JWE) oturum çerezi: access/refresh/id token'lar tarayıcı JavaScript'ine asla ulaşmaz.
// Çerez 4KB sınırını aşmasın diye parçalı (chunk) yazılır: pgw_session.0, pgw_session.1 ...
import { CompactEncrypt, compactDecrypt } from "jose";
import { env } from "./env";

export interface SessionUser {
  sub: string;
  email: string;
  name: string;
  roles: string[];
  tid: string;
  tname: string;
  trole: string;
}

export interface Session {
  at: string; // access token
  rt: string; // refresh token
  idt: string; // id token (logout için)
  exp: number; // access token bitişi (unix sn)
  user: SessionUser;
}

const COOKIE = "pgw_session";
const CHUNK = 3400;
const enc = new TextEncoder();
const dec = new TextDecoder();

function key(): Uint8Array {
  if (!env.sessionSecret) throw new Error("SESSION_SECRET tanımlı değil");
  const raw = Buffer.from(env.sessionSecret, "base64");
  if (raw.length < 32) throw new Error("SESSION_SECRET en az 32 bayt (base64) olmalı");
  return new Uint8Array(raw.subarray(0, 32));
}

export async function sealAny(v: unknown): Promise<string> {
  return new CompactEncrypt(enc.encode(JSON.stringify(v))).setProtectedHeader({ alg: "dir", enc: "A256GCM" }).encrypt(key());
}

export async function openAny<T>(token: string): Promise<T | null> {
  try {
    const { plaintext } = await compactDecrypt(token, key());
    return JSON.parse(dec.decode(plaintext)) as T;
  } catch {
    return null;
  }
}

export const seal = (s: Session) => sealAny(s);
export const open = (token: string) => openAny<Session>(token);

type CookieReader = { getAll(): { name: string; value: string }[] };

/** Parçalı çerezleri birleştirip oturumu çözer. */
export async function readSession(cookies: CookieReader): Promise<Session | null> {
  const parts = cookies
    .getAll()
    .filter((c) => c.name.startsWith(COOKIE + "."))
    .sort((a, b) => Number(a.name.split(".")[1]) - Number(b.name.split(".")[1]));
  if (parts.length === 0) return null;
  return open(parts.map((p) => p.value).join(""));
}

export interface CookieOpts {
  httpOnly: boolean;
  secure: boolean;
  sameSite: "lax";
  path: string;
  maxAge?: number;
}

export function cookieOpts(maxAge?: number): CookieOpts {
  return { httpOnly: true, secure: env.secureCookies, sameSite: "lax", path: "/", maxAge };
}

/** Oturumu parçalayarak {name,value} listesi üretir. */
export async function sessionCookies(s: Session): Promise<{ name: string; value: string }[]> {
  const token = await seal(s);
  const out: { name: string; value: string }[] = [];
  for (let i = 0, n = 0; i < token.length; i += CHUNK, n++) out.push({ name: `${COOKIE}.${n}`, value: token.slice(i, i + CHUNK) });
  return out;
}

export const SESSION_COOKIE_PREFIX = COOKIE + ".";
export const SESSION_MAX_AGE = 14 * 24 * 3600;
