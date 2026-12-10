"use client";

import { useId, useState } from "react";
import { Check, Copy } from "lucide-react";

export type Snippet = { lang: string; label: string; code: string };

/** Dil sekmeli, kopyalanabilir kod bloğu. Tek dilli kullanımda sekme çubuğu gizlenir. */
export function CodeTabs({ snippets, title }: { snippets: Snippet[]; title?: string }) {
  const id = useId();
  const [active, setActive] = useState(0);
  const [copied, setCopied] = useState(false);
  const cur = snippets[Math.min(active, snippets.length - 1)];

  async function copy() {
    try {
      await navigator.clipboard.writeText(cur.code);
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    } catch {
      /* pano erişimi yok: sessizce geç */
    }
  }

  return (
    <div className="code my-5">
      <div className="flex items-end justify-between pr-2">
        {snippets.length > 1 ? (
          <div className="code-tabs" role="tablist" aria-label={title ?? "Dil seçimi"}>
            {snippets.map((s, i) => (
              <button
                key={s.lang}
                type="button"
                role="tab"
                id={`${id}-${s.lang}`}
                aria-selected={i === active}
                className="code-tab"
                onClick={() => setActive(i)}
              >
                {s.label}
              </button>
            ))}
          </div>
        ) : (
          <div className="px-4 pt-3 text-[12.5px] font-semibold text-[#8b97b8]">{title ?? snippets[0].label}</div>
        )}
        <button
          type="button"
          onClick={copy}
          className="mb-1.5 inline-flex items-center gap-1.5 rounded-md px-2.5 py-1.5 text-[12px] font-medium text-[#8b97b8] hover:bg-white/10 hover:text-white"
          aria-label="Kodu kopyala"
        >
          {copied ? <Check size={14} /> : <Copy size={14} />}
          {copied ? "Kopyalandı" : "Kopyala"}
        </button>
      </div>
      <pre>
        <code>{cur.code}</code>
      </pre>
    </div>
  );
}

/** Yanıt/JSON gibi tek parça blok. */
export function Code({ children, title }: { children: string; title?: string }) {
  return <CodeTabs snippets={[{ lang: "text", label: title ?? "Yanıt", code: children.replace(/^\n/, "").trimEnd() }]} title={title} />;
}
