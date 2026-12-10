import type { ReactNode } from "react";
import { AlertTriangle, Info, Lightbulb } from "lucide-react";

export function Endpoint({ method, path, note }: { method: "GET" | "POST" | "PUT" | "PATCH" | "DELETE"; path: string; note?: string }) {
  const cls = method === "GET" ? "m-get" : method === "PATCH" || method === "PUT" ? "m-patch" : "m-post";
  return (
    <div className="my-4 flex flex-wrap items-center gap-y-1 rounded border border-line bg-surface px-4 py-3">
      <span className={`method ${cls}`}>{method}</span>
      <code className="font-mono text-[14px] font-semibold text-ink">{path}</code>
      {note && <span className="ml-3 text-[13px] text-muted">{note}</span>}
    </div>
  );
}

export function Callout({ kind = "info", title, children }: { kind?: "info" | "warn" | "tip"; title?: string; children: ReactNode }) {
  const map = {
    info: { Icon: Info, cls: "border-brand bg-brandsoft/60" },
    warn: { Icon: AlertTriangle, cls: "border-warn bg-warnsoft/70" },
    tip: { Icon: Lightbulb, cls: "border-ok bg-oksoft/60" },
  }[kind];
  return (
    <div className={`my-5 flex gap-3 border-l-2 px-4 py-3.5 ${map.cls}`}>
      <map.Icon size={18} className="mt-0.5 shrink-0 text-ink" aria-hidden />
      <div className="min-w-0 text-[14.5px] leading-relaxed [&_p]:m-0 [&_p]:text-ink">
        {title && <p className="!mb-1 font-semibold">{title}</p>}
        {children}
      </div>
    </div>
  );
}

export function Table({ head, rows }: { head: string[]; rows: ReactNode[][] }) {
  return (
    <div className="tablewrap my-4">
      <table>
        <thead>
          <tr>
            {head.map((h) => (
              <th key={h}>{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i}>
              {r.map((c, j) => (
                <td key={j}>{c}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function PageHead({ eyebrow, title, lead }: { eyebrow: string; title: string; lead: string }) {
  return (
    <header className="mb-10">
      <span className="eyebrow">{eyebrow}</span>
      <h1 className="mt-4">{title}</h1>
      <p className="!mt-3 max-w-2xl !text-[17px]">{lead}</p>
    </header>
  );
}
