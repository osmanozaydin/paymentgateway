import type { Metadata } from "next";
import { DocsNav, DocsPager } from "@/components/docs-nav";

export const metadata: Metadata = {
  title: { default: "Geliştirici dokümantasyonu", template: "%s · PaymentGateway Docs" },
  description: "PaymentGateway API referansı ve kurulum rehberi: kimlik doğrulama, ödeme, 3D Secure, iade/iptal, webhook'lar, yönlendirme, risk kuralları ve kendi sunucunuzda çalıştırma.",
};

export default function DocsLayout({ children }: { children: React.ReactNode }) {
  return (
    <div className="wrap grid gap-12 py-12 lg:grid-cols-[220px_minmax(0,1fr)]">
      <aside className="lg:sticky lg:top-24 lg:self-start lg:max-h-[calc(100vh-7rem)] lg:overflow-y-auto">
        <DocsNav />
      </aside>
      <div className="doc min-w-0 max-w-[820px]">
        <article>{children}</article>
        <DocsPager />
      </div>
    </div>
  );
}
