import type { Metadata, Viewport } from "next";
import { Instrument_Serif, Inter, JetBrains_Mono } from "next/font/google";
import "./globals.css";
import { Header } from "@/components/header";
import { Footer } from "@/components/footer";
import { urls } from "@/lib/site";

export const metadata: Metadata = {
  metadataBase: new URL(urls.site),
  title: { default: "PaymentGateway — açık kaynak ödeme orkestrasyonu", template: "%s · PaymentGateway" },
  description:
    "Türkiye'deki bankaların ve ödeme kuruluşlarının sanal POS'larını tek API'de birleştiren açık kaynak ödeme orkestrasyonu. Bulutta kullanın ya da kendi sunucunuza kurun.",
  openGraph: {
    type: "website",
    siteName: "PaymentGateway",
    locale: "tr_TR",
    title: "PaymentGateway — Türkiye sanal POS ödeme orkestrasyonu",
    description: "Kendi sanal POS hesaplarınızı bağlayın; yönlendirme, komisyon ve tüm işlem türleri tek API'de.",
  },
  alternates: { canonical: "/" },
};

const serif = Instrument_Serif({ weight: "400", subsets: ["latin", "latin-ext"], variable: "--font-serif", display: "swap" });
const text = Inter({ subsets: ["latin", "latin-ext"], variable: "--font-text", display: "swap" });
const code = JetBrains_Mono({ subsets: ["latin", "latin-ext"], variable: "--font-code", display: "swap" });

export const viewport: Viewport = { width: "device-width", initialScale: 1, themeColor: "#f4f2ec" };

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="tr" className={`${serif.variable} ${text.variable} ${code.variable}`}>
      <body className="min-h-screen antialiased">
        <a href="#icerik" className="sr-only focus:not-sr-only focus:absolute focus:left-4 focus:top-4 focus:z-50 focus:rounded focus:bg-ink focus:text-bg focus:px-4 focus:py-2 focus:text-white">
          İçeriğe geç
        </a>
        <Header />
        <main id="icerik">{children}</main>
        <Footer />
      </body>
    </html>
  );
}
