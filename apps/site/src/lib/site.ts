// Sabit adresler ve canlı sağlayıcı kataloğu. Katalog API'den okunur (sahte veri yok);
// API erişilemezse çağıran taraf "null" alır ve uygun bir bilgi metni gösterir.

const domain = process.env.SITE_DOMAIN ?? "paymentgateway.com.tr";

export const urls = {
  site: process.env.SITE_URL ?? `https://${domain}`,
  api: process.env.API_URL ?? `https://api.${domain}`,
  panel: process.env.PANEL_URL ?? `https://panel.${domain}`,
  sso: process.env.SSO_URL ?? `https://sso.${domain}`,
  pay: `https://pay.${domain}`,
  github: process.env.GITHUB_URL ?? "https://github.com/osmanozaydin/paymentgateway",
};

export type Capability =
  | "sale" | "sale3d" | "preauth" | "preauth3d" | "postauth" | "cancel" | "refund" | "search"
  | "pointsSale" | "pointsRefund" | "pointsInquiry" | "insuranceSale" | "wallet";

export type Provider = {
  code: string;
  name: string;
  group: "bank" | "participation" | "psp" | "intl";
  family: string;
  capabilities: Capability[];
  threeDModels?: string[];
  maxInstallment: number;
  currencies: string[];
  color?: string;
};

export const capabilityLabels: Record<Capability, string> = {
  sale: "Nonsecure satış",
  sale3d: "3D satış",
  preauth: "Ön provizyon",
  preauth3d: "3D ön provizyon",
  postauth: "Ön provizyon kapama",
  cancel: "İptal",
  refund: "İade",
  search: "Sorgulama",
  pointsSale: "Puan satış",
  pointsRefund: "Puan iade",
  pointsInquiry: "Puan sorgulama",
  insuranceSale: "Sigorta (ilk 8 / son 4 + kimlik)",
  wallet: "Google Pay / Apple Pay",
};

export const groupLabels: Record<Provider["group"], string> = {
  bank: "Banka",
  participation: "Katılım bankası",
  psp: "Ödeme kuruluşu",
  intl: "Uluslararası",
};

export type Plan = {
  code: string;
  name: string;
  description: string;
  /** kuruş, KDV hariç */
  priceMonthly: number;
  /** null = sınırsız */
  dailyLimit: number | null;
  features: string[];
  highlighted: boolean;
};

/** Abonelik paketlerini API'den okur (1 dk önbellek; yönetim panelindeki değişiklikler kısa sürede yansır). Başarısızlıkta null. */
export async function loadPlans(): Promise<Plan[] | null> {
  const base = process.env.API_INTERNAL_URL ?? urls.api;
  try {
    const res = await fetch(`${base}/v1/catalog/plans`, { next: { revalidate: 60 }, signal: AbortSignal.timeout(4000) });
    if (!res.ok) return null;
    const body = (await res.json()) as { data?: Plan[] };
    return body.data && body.data.length ? body.data : null;
  } catch {
    return null;
  }
}

/** Genel abonelik sözleşmesi metni (API'de tek kaynaktan üretilir). */
export async function loadAgreement(): Promise<{ version: string; title: string; text: string } | null> {
  const base = process.env.API_INTERNAL_URL ?? urls.api;
  try {
    const res = await fetch(`${base}/v1/catalog/agreements/subscription`, { next: { revalidate: 300 }, signal: AbortSignal.timeout(4000) });
    if (!res.ok) return null;
    return (await res.json()) as { version: string; title: string; text: string };
  } catch {
    return null;
  }
}

/** 150000 kuruş → "1.500 ₺" (kuruş varsa gösterilir). */
export function tl(kurus: number): string {
  const v = kurus / 100;
  return v.toLocaleString("tr-TR", { minimumFractionDigits: Number.isInteger(v) ? 0 : 2, maximumFractionDigits: 2 }) + " ₺";
}

export const limitLabel = (l: number | null) => (l === null ? "Sınırsız işlem" : `Günde ${l.toLocaleString("tr-TR")} işleme kadar`);

export type Company = {
  title: string;
  address: string;
  taxOffice: string;
  taxNumber: string;
  mersis: string;
  email: string;
  jurisdiction: string;
};

/** Hizmet sağlayıcı (bizim) tescil/iletişim bilgileri — yasal sayfalarda gösterilir. Boş alanlar henüz .env'de girilmemiştir. */
export async function loadCompany(): Promise<Company | null> {
  const base = process.env.API_INTERNAL_URL ?? urls.api;
  try {
    const res = await fetch(`${base}/v1/catalog/company`, { next: { revalidate: 300 }, signal: AbortSignal.timeout(4000) });
    if (!res.ok) return null;
    return (await res.json()) as Company;
  } catch {
    return null;
  }
}

/** Sağlayıcı kataloğunu API'den okur (5 dk önbellek). Başarısızlıkta null. */
export async function loadProviders(): Promise<Provider[] | null> {
  const base = process.env.API_INTERNAL_URL ?? urls.api;
  try {
    const res = await fetch(`${base}/v1/catalog/providers`, { next: { revalidate: 300 }, signal: AbortSignal.timeout(4000) });
    if (!res.ok) return null;
    const body = (await res.json()) as { data?: Provider[] };
    return body.data && body.data.length ? body.data : null;
  } catch {
    return null;
  }
}
