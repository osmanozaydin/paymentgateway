"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { docPages } from "@/lib/docs-nav";
import { urls } from "@/lib/site";

export function DocsNav() {
  const path = usePathname();
  const groups = Array.from(new Set(docPages.map((p) => p.group)));
  return (
    <nav aria-label="Dokümantasyon" className="text-[14.5px]">
      {groups.map((g) => (
        <div key={g} className="mb-6">
          <div className="mb-2 font-mono text-[11px] uppercase tracking-[0.08em] text-muted">{g}</div>
          <ul className="border-l border-line">
            {docPages
              .filter((p) => p.group === g)
              .map((p) => {
                const active = path === p.href;
                return (
                  <li key={p.href}>
                    <Link
                      href={p.href}
                      aria-current={active ? "page" : undefined}
                      className={`-ml-px block border-l py-1.5 pl-4 transition-colors ${active ? "border-ink font-medium text-ink" : "border-transparent text-muted hover:border-line hover:text-ink"}`}
                      style={active ? { borderColor: "var(--line-strong)" } : undefined}
                    >
                      {p.title}
                    </Link>
                  </li>
                );
              })}
          </ul>
        </div>
      ))}
      <div className="mt-8 border-t border-line pt-5 text-[13.5px]">
        <a href={urls.github} className="text-muted hover:text-ink" rel="noopener">Kaynak kodu: GitHub ↗</a>
      </div>
    </nav>
  );
}

/** Sayfa sonunda önceki/sonraki bağlantıları. */
export function DocsPager() {
  const path = usePathname();
  const i = docPages.findIndex((p) => p.href === path);
  if (i < 0) return null;
  const prev = docPages[i - 1];
  const next = docPages[i + 1];
  return (
    <div className="mt-20 grid gap-6 sm:grid-cols-2">
      {prev ? (
        <Link href={prev.href} className="border-t border-line py-4 transition-colors hover:border-ink">
          <span className="text-[12.5px] text-muted">← Önceki</span>
          <span className="mt-1 block font-semibold">{prev.title}</span>
        </Link>
      ) : <span />}
      {next ? (
        <Link href={next.href} className="border-t border-line py-4 text-right transition-colors hover:border-ink">
          <span className="text-[12.5px] text-muted">Sonraki →</span>
          <span className="mt-1 block font-semibold">{next.title}</span>
        </Link>
      ) : null}
    </div>
  );
}
