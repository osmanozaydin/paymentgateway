import type { Metadata, Viewport } from "next";
import { Instrument_Serif, Inter, JetBrains_Mono } from "next/font/google";
import "./globals.css";

export const metadata: Metadata = {
  title: { default: "PaymentGateway Panel", template: "%s · PaymentGateway" },
  description: "Sanal POS ödeme orkestrasyon paneli",
  robots: { index: false, follow: false },
};

const serif = Instrument_Serif({ weight: "400", subsets: ["latin", "latin-ext"], variable: "--font-serif", display: "swap" });
const text = Inter({ subsets: ["latin", "latin-ext"], variable: "--font-text", display: "swap" });
const code = JetBrains_Mono({ subsets: ["latin", "latin-ext"], variable: "--font-code", display: "swap" });

export const viewport: Viewport = {
  width: "device-width",
  initialScale: 1,
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: "#f4f2ec" },
    { media: "(prefers-color-scheme: dark)", color: "#151411" },
  ],
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="tr" className={`${serif.variable} ${text.variable} ${code.variable}`}>
      <body className="min-h-screen antialiased">{children}</body>
    </html>
  );
}
