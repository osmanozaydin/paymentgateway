// Sunucu tarafı yapılandırma (ortam değişkenleri). İstemciye asla gönderilmez.
export type Area = "merchant" | "admin";

const trim = (s: string) => s.replace(/\/+$/, "");

export const env = {
  ssoUrl: trim(process.env.SSO_URL ?? "http://localhost:8081"), // tarayıcının eriştiği SSO adresi
  ssoInternalUrl: trim(process.env.SSO_INTERNAL_URL ?? process.env.SSO_URL ?? "http://localhost:8081"), // sunucudan sunucuya
  apiUrl: trim(process.env.API_URL ?? "http://localhost:8080"),
  apiInternalUrl: trim(process.env.API_INTERNAL_URL ?? process.env.API_URL ?? "http://localhost:8080"),
  panelHost: (process.env.PANEL_HOST ?? "").toLowerCase(),
  adminHost: (process.env.ADMIN_HOST ?? "").toLowerCase(),
  panelUrl: trim(process.env.PANEL_URL ?? "http://localhost:3000"),
  adminUrl: trim(process.env.ADMIN_URL ?? "http://localhost:3000"),
  panelClientSecret: process.env.CONSOLE_PANEL_SECRET ?? "",
  adminClientSecret: process.env.CONSOLE_ADMIN_SECRET ?? "",
  sessionSecret: process.env.SESSION_SECRET ?? "",
  /** "cloud" (paymentgateway.com.tr) ya da "selfhosted" (açık kaynak kurulum: abonelik ve ücretlendirme ekranları gizlenir). */
  edition: (process.env.PGW_EDITION === "cloud" ? "cloud" : "selfhosted") as "cloud" | "selfhosted",
  secureCookies: (process.env.PANEL_URL ?? "").startsWith("https://"),
};

export const clientFor = (area: Area) =>
  area === "admin"
    ? { id: "console-admin", secret: env.adminClientSecret, base: env.adminUrl }
    : { id: "console-panel", secret: env.panelClientSecret, base: env.panelUrl };

/** İstek host'una göre alan (panel / admin) belirler; geliştirmede (localhost) yol öneki belirler. */
export function areaFromHost(host: string | null, pathname: string): Area | null {
  const h = (host ?? "").toLowerCase().split(":")[0];
  if (env.adminHost && h === env.adminHost.split(":")[0]) return "admin";
  if (env.panelHost && h === env.panelHost.split(":")[0]) return "merchant";
  if (pathname === "/admin" || pathname.startsWith("/admin/")) return "admin";
  if (pathname === "/merchant" || pathname.startsWith("/merchant/")) return "merchant";
  return null;
}
