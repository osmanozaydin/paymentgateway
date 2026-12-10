import type { Metadata } from "next";
import { Code } from "@/components/code-tabs";
import { Callout, PageHead, Table } from "@/components/doc-ui";
import { urls } from "@/lib/site";

export const metadata: Metadata = { title: "Yapay zekâ asistanları için MCP", alternates: { canonical: "/docs/mcp" } };

export default function Page() {
  const mcp = `${urls.site}/mcp`;
  return (
    <>
      <PageHead
        eyebrow="Entegrasyon"
        title="Yapay zekâ asistanları için MCP"
        lead="Kod yazarken kullandığınız asistan (Claude, Cursor, VS Code, Windsurf) bu dokümanı MCP üzerinden doğrudan okuyabilir: doğru uç noktayı, alan adlarını ve hazır kodu kendisi bulur."
      />

      <p>
        Model Context Protocol (MCP), asistanların dış kaynaklara standart bir yoldan bağlanmasını sağlar. Sunucumuz yalnızca herkese açık dokümanı ve sağlayıcı
        kataloğunu okur. Anahtar istemez, hesabınıza erişmez, ödeme yapmaz.
      </p>
      <Table head={["Adres", "Taşıma", "Kimlik doğrulama"]} rows={[[<code key="u">{mcp}</code>, "Streamable HTTP", "Yok"]]} />

      <h2 id="kurulum">Kurulum</h2>
      <h3>Claude Code</h3>
      <Code>{`claude mcp add --transport http paymentgateway ${mcp}`}</Code>
      <h3>Claude (masaüstü ve web)</h3>
      <p>
        Ayarlar → Bağlayıcılar → <b>Özel bağlayıcı ekle</b> adımında adı <code>Payment Gateway</code>, adresi <code>{mcp}</code> olarak girin.
      </p>
      <h3>Cursor</h3>
      <Code title=".cursor/mcp.json">{`{
  "mcpServers": {
    "paymentgateway": { "url": "${mcp}" }
  }
}`}</Code>
      <h3>VS Code (GitHub Copilot)</h3>
      <Code title=".vscode/mcp.json">{`{
  "servers": {
    "paymentgateway": { "type": "http", "url": "${mcp}" }
  }
}`}</Code>
      <h3>Windsurf ve diğerleri</h3>
      <p>Uzak (HTTP) MCP sunucusu destekleyen her istemciye aynı adres eklenir. Yalnızca stdio destekleyen eski istemcilerde köprü kullanın:</p>
      <Code>{`npx -y mcp-remote ${mcp}`}</Code>

      <h2 id="araclar">Araçlar</h2>
      <Table
        head={["Araç", "Ne yapar"]}
        rows={[
          [<code key="1">search_docs</code>, "Dokümanda anahtar kelimeyle arar, en ilgili sayfaları bağlam parçasıyla döndürür."],
          [<code key="2">get_doc</code>, "Bir sayfanın tamamını Markdown olarak verir (ör. /docs/3d-secure)."],
          [<code key="3">list_docs</code>, "Tüm sayfaların başlık ve açıklamaları."],
          [<code key="4">list_providers</code>, "Banka ve ödeme kuruluşlarını desteklenen işlemlere göre süzer (ör. yalnızca puan satış yapanlar)."],
          [<code key="5">get_code_sample</code>, "Ödeme oluşturma, webhook doğrulama ve 3D yönlendirme kodu; cURL, Node.js, PHP, Python, C#, Go."],
        ]}
      />
      <p>İçerik bu sitedeki sayfalardan üretilir; dokümanda yaptığımız her düzeltme asistanınıza da aynı anda yansır.</p>

      <h2 id="ornek">Örnek istemler</h2>
      <ul>
        <li>&ldquo;Laravel projeme Payment Gateway ile 3D Secure ödeme ekle, webhook imzasını da doğrula.&rdquo;</li>
        <li>&ldquo;Hangi bankalarda puanla ödeme yapabilirim? Vakıfbank için istek nasıl olmalı?&rdquo;</li>
        <li>&ldquo;Express sunucumda payment.succeeded olayını işleyen bir uç nokta yaz.&rdquo;</li>
      </ul>

      <Callout kind="warn" title="Anahtarlarınızı asistana yapıştırmayın">
        MCP sunucusu anahtar istemez. Üretilen kodda API anahtarını ortam değişkeninden okuyun; canlı (<code>pgw_live_</code>) anahtarı sohbete, depoya veya
        istemci tarafı koda koymayın.
      </Callout>

      <h2 id="elle">Elle deneme</h2>
      <Code>{`curl -s ${mcp} \\
  -H "Content-Type: application/json" \\
  -H "Accept: application/json, text/event-stream" \\
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_docs","arguments":{"query":"iade"}}}'`}</Code>
    </>
  );
}
