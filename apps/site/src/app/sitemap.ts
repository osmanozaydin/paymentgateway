import type { MetadataRoute } from "next";
import { urls } from "@/lib/site";
import { docPages } from "@/lib/docs-nav";

export default function sitemap(): MetadataRoute.Sitemap {
  const now = new Date();
  return [
    { url: urls.site, lastModified: now, priority: 1 },
    { url: `${urls.site}/fiyatlandirma`, lastModified: now, priority: 0.9 },
    { url: `${urls.site}/acik-kaynak`, lastModified: now, priority: 0.8 },
    { url: `${urls.site}/abonelik-sozlesmesi`, lastModified: now, priority: 0.3 },
    ...docPages.map((p) => ({ url: `${urls.site}${p.href}`, lastModified: now, priority: 0.7 })),
  ];
}
