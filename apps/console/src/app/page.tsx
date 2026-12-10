import { redirect } from "next/navigation";

// Geliştirme ortamında (tek host) kök adres müşteri paneline gider. Üretimde host tabanlı yeniden yazma proxy'de yapılır.
export default function Home() {
  redirect("/merchant");
}
