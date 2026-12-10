import type { Metadata } from "next";
import { Code } from "@/components/code-tabs";
import { PageHead, Table } from "@/components/doc-ui";

export const metadata: Metadata = { title: "Hatalar ve durumlar", alternates: { canonical: "/docs/errors" } };

export default function Page() {
  return (
    <>
      <PageHead eyebrow="Entegrasyon" title="Hatalar ve durumlar" lead="Tüm API hataları aynı zarfı kullanır. Ödemenin kendi hata bilgisi ise ödeme nesnesindeki error alanındadır." />

      <h2 id="zarf">Hata zarfı</h2>
      <Code title="422 Unprocessable Entity">{`{
  "error": {
    "code": "validation_failed",
    "message": "İstek doğrulanamadı",
    "request_id": "01J8X...",
    "details": { "card.number": "geçersiz kart numarası", "installment": "1-12 arasında olmalı" }
  }
}`}</Code>
      <p>Destek talebinde <code>request_id</code> değerini paylaşın; isteğin tüm izine buradan ulaşılır.</p>

      <h2 id="kodlar">HTTP durumları ve kodlar</h2>
      <Table
        head={["HTTP", "code", "Açıklama"]}
        rows={[
          ["400", <code key="1">invalid_json / invalid_body</code>, "Gövde boş ya da geçerli JSON değil."],
          ["401", <code key="2">unauthorized</code>, "Kimlik doğrulama başarısız."],
          ["402", <code key="3">—</code>, <>Ödeme oluşturuldu ancak <code>declined</code>/<code>failed</code>; gövde ödeme nesnesidir.</>],
          ["403", <code key="4">forbidden</code>, "Yetki yok."],
          ["404", <code key="5">not_found</code>, "Kaynak yok ya da bu üye işyerine ait değil."],
          ["409", <code key="6">invalid_state / unsupported</code>, "Ödeme bu işlem için uygun durumda değil / sağlayıcı işlemi desteklemiyor."],
          ["422", <code key="7">validation_failed</code>, <><code>details</code> alan → mesaj haritasıdır.</>],
          ["422", <code key="8">provider_declined / provider_error</code>, "Kapama/iptal/iade işlemi bankada reddedildi ya da teknik hata verdi."],
          ["429", <code key="9">rate_limited</code>, "İstek sınırı aşıldı."],
          ["429", <code key="11">daily_limit_exceeded</code>, <>Abonelik paketinizin günlük canlı işlem sınırına ulaşıldı. Sayaç Türkiye saatiyle 00:00&apos;da sıfırlanır; <code>details</code> içinde <code>limit</code>, <code>used</code> ve <code>resetsAt</code> döner. Panelden paket yükseltebilirsiniz (<a href="/fiyatlandirma">paketler</a>).</>],
          ["500", <code key="10">internal_error</code>, "Beklenmeyen hata; aynı Idempotency-Key ile yeniden deneyin."],
        ]}
      />

      <h2 id="odeme-hatasi">Ödeme hata türleri</h2>
      <p>Başarısız ödemelerde <code>error.kind</code> nedeni sınıflandırır:</p>
      <Table
        head={["kind", "Anlamı", "Ne yapmalı"]}
        rows={[
          [<code key="1">declined</code>, "Banka reddetti (yetersiz bakiye, kart kısıtı…). Failover yapılmaz.", "Müşteriye başka kart önerin. error.message banka mesajıdır."],
          [<code key="2">3ds_failed</code>, "3D doğrulama başarısız ya da iptal edildi.", "Müşteri yeniden denesin."],
          [<code key="3">technical</code>, "Bağlantı/zaman aşımı gibi geçici hata; tüm adaylar denendi.", "Kısa süre sonra yeniden deneyin."],
          [<code key="4">config</code>, "POS kimlik bilgisi/yetki hatası.", "Panelde hesabı doğrulayın (Doğrula düğmesi)."],
          [<code key="5">no_route</code>, "Uygun POS yok: hesap, taksit, kart türü, limit ya da komisyon tanımı eşleşmedi.", "Panelde yönlendirme simülasyonu ile nedenini görün."],
          [<code key="6">unsupported</code>, "Sağlayıcı bu işlemi desteklemiyor.", "Sağlayıcı matrisine bakın."],
          [<code key="7">expired</code>, "3D adımı 30 dakika içinde tamamlanmadı.", "Yeni ödeme başlatın."],
        ]}
      />

      <h2 id="durum">Ödeme durum makinesi</h2>
      <Table
        head={["Durum", "Son mu?", "Açıklama"]}
        rows={[
          [<code key="1">pending</code>, "Hayır", "İşleniyor ya da banka yanıtı doğrulanıyor."],
          [<code key="2">requires_action</code>, "Hayır", "3D doğrulaması bekleniyor."],
          [<code key="3">authorized</code>, "Hayır", "Ön provizyon alındı; kapatılabilir/iptal edilebilir."],
          [<code key="4">captured</code>, "Hayır", "Tahsil edildi; iade edilebilir."],
          [<code key="5">partially_refunded</code>, "Hayır", "Kısmen iade edildi."],
          [<code key="6">refunded</code>, "Evet", "Tamamen iade edildi."],
          [<code key="7">cancelled</code>, "Evet", "İptal edildi."],
          [<code key="8">declined</code>, "Evet", "Reddedildi."],
          [<code key="9">failed</code>, "Evet", "Teknik nedenle tamamlanamadı."],
        ]}
      />
    </>
  );
}
