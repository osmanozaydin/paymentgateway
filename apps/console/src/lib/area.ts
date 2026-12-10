// Sunucu tarafı: layout'lar için alan bilgisi (host tabanlı mı, önek gerekli mi) ve oturum kullanıcısı.
import { cookies, headers } from "next/headers";
import { redirect } from "next/navigation";
import { areaFromHost, env, type Area } from "./env";
import { readSession } from "./session";

export async function areaContext(area: Area) {
  const h = await headers();
  const hostBased = areaFromHost(h.get("host"), "") !== null;
  const session = await readSession(await cookies());
  if (!session) redirect(`/auth/login?area=${area}`);
  // Site (pazarlama + doküman) adresi: panel alan adından türetilir.
  const docsUrl = process.env.SITE_URL ? process.env.SITE_URL.replace(/\/+$/, "") + "/docs" : "/docs";
  return {
    prefix: hostBased ? "" : `/${area}`,
    user: session.user,
    ssoUrl: env.ssoUrl,
    docsUrl,
    edition: env.edition,
  };
}
