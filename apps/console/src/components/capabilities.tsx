"use client";
import { Check, Minus } from "lucide-react";
import type { Capability } from "@/lib/types";

export const CAP_LABELS: Record<Capability, string> = {
  sale: "Nonsecure Satış",
  sale3d: "3D Satış",
  preauth: "Ön Provizyon",
  preauth3d: "3D Ön Provizyon",
  postauth: "Ön Provizyon Kapama",
  cancel: "İptal",
  refund: "İade",
  search: "Sorgulama (Search)",
  pointsSale: "Puan Satış",
  pointsRefund: "Puan İade",
  pointsInquiry: "Puan Sorgulama",
  insuranceSale: "Sigorta (İlk 8 / Son 4)",
  wallet: "Google Pay / Apple Pay",
};

export const ALL_CAPS = Object.keys(CAP_LABELS) as Capability[];

export const GROUP_LABELS: Record<string, string> = { bank: "Banka", participation: "Katılım Bankası", psp: "Ödeme Kuruluşu", intl: "Uluslararası" };

/** Sağlayıcının hangi işlemleri desteklediğini gösteren ızgara. */
export function CapabilityGrid({ caps }: { caps: Capability[] }) {
  return (
    <div className="grid gap-x-6 gap-y-1.5 sm:grid-cols-2">
      {ALL_CAPS.map((c) => {
        const on = caps.includes(c);
        return (
          <div key={c} className={`flex items-center gap-2 text-sm ${on ? "" : "text-muted/60"}`}>
            {on ? <Check className="h-4 w-4 text-ok" /> : <Minus className="h-4 w-4" />}
            {CAP_LABELS[c]}
          </div>
        );
      })}
    </div>
  );
}

export function ProviderAvatar({ name, color, size = 40 }: { name: string; color?: string; size?: number }) {
  return (
    <div className="grid shrink-0 place-items-center rounded-[4px] font-semibold text-white" style={{ width: size, height: size, background: color || "var(--muted)", fontSize: size * 0.42 }}>
      {name.trim().slice(0, 1).toUpperCase()}
    </div>
  );
}
