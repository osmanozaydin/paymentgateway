export type DocPage = { href: string; title: string; desc: string; group: string };

export const docPages: DocPage[] = [
  { href: "/docs", title: "Hızlı başlangıç", desc: "İlk ödemenizi 5 dakikada alın", group: "Başlarken" },
  { href: "/docs/authentication", title: "Kimlik doğrulama", desc: "API anahtarları, test/canlı mod, idempotency", group: "Başlarken" },
  { href: "/docs/payments", title: "Ödeme oluşturma", desc: "Satış, ön provizyon, taksit, puan", group: "API" },
  { href: "/docs/3d-secure", title: "3D Secure akışı", desc: "nextAction ve bankaya yönlendirme", group: "API" },
  { href: "/docs/operations", title: "İşlemler", desc: "Kapama, iptal, iade, sorgu, puan sorgu", group: "API" },
  { href: "/docs/checkout", title: "Hazır ödeme sayfası", desc: "PCI kapsamı olmadan tahsilat", group: "API" },
  { href: "/docs/cuzdan", title: "Google Pay ve Apple Pay", desc: "Stripe ve Adyen hesaplarıyla cüzdan ödemesi", group: "API" },
  { href: "/docs/cards", title: "Kart saklama ve tekrarlayan ödeme", desc: "Kayıtlı kartla ödeme, abonelik tahsilatı", group: "API" },
  { href: "/docs/webhooks", title: "Webhook'lar", desc: "Olaylar, imza doğrulama, yeniden deneme", group: "Entegrasyon" },
  { href: "/docs/errors", title: "Hatalar ve durumlar", desc: "Hata zarfı, durum makinesi, hata türleri", group: "Entegrasyon" },
  { href: "/docs/sdk", title: "Sunucu SDK'ları", desc: "Node.js, PHP, Python, .NET istemcileri", group: "Entegrasyon" },
  { href: "/docs/js-sdk", title: "JS SDK ve kart formu", desc: "Kendi sayfanıza gömülü ödeme formu", group: "Entegrasyon" },
  { href: "/docs/mcp", title: "Yapay zekâ asistanları (MCP)", desc: "Claude, Cursor, VS Code ile dokümana bağlanın", group: "Entegrasyon" },
  { href: "/docs/eklentiler", title: "E-ticaret eklentileri", desc: "WooCommerce, OpenCart, PrestaShop, Magento", group: "Entegrasyon" },
  { href: "/docs/routing", title: "Yönlendirme ve komisyon", desc: "Kuralları, failover'ı ve tabloları anlayın", group: "Platform" },
  { href: "/docs/risk", title: "Risk kuralları", desc: "Engelleme, hız sınırı, 3D zorunluluğu", group: "Platform" },
  { href: "/docs/providers", title: "Sağlayıcı matrisi", desc: "Hangi banka hangi işlemi destekler", group: "Platform" },
  { href: "/docs/self-hosting", title: "Kurulum", desc: "Docker Compose ile kendi sunucunuzda", group: "Kendi sunucunuzda" },
  { href: "/docs/self-hosting/yapilandirma", title: "Yapılandırma", desc: "Ortam değişkenleri ve sürümler", group: "Kendi sunucunuzda" },
  { href: "/docs/self-hosting/isletim", title: "Güncelleme, yedek, anahtar", desc: "Günlük işletim", group: "Kendi sunucunuzda" },
];
