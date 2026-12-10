/** Yalnızca site içi göreli yolları kabul eder (open redirect koruması). */
export function safePath(p: string | null | undefined): string {
  if (!p || !p.startsWith("/") || p.startsWith("//") || p.includes("\\")) return "";
  return p;
}
