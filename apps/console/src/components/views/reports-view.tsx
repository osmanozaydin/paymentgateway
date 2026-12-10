"use client";
import { Download } from "lucide-react";
import { useMemo, useState } from "react";
import { isoDay, money, num, pct, useApi } from "@/lib/client";
import type { Breakdown, Report } from "@/lib/types";
import { useNav } from "../shell";
import { CARD_TYPE_LABELS, ORIGIN_LABELS } from "./dashboard-view";
import { BarChart, Card, ErrorBox, Field, Input, Loading, ModeToggle, PageHeader, Table, Td, Th } from "../ui";

function BreakdownTable({ title, rows, labels }: { title: string; rows: Breakdown[]; labels?: Record<string, string> }) {
  return (
    <Card pad={false} className="overflow-hidden">
      <div className="px-5 py-4 text-sm font-semibold">{title}</div>
      {rows.length === 0 ? (
        <div className="px-5 pb-6 text-sm text-muted">Veri yok</div>
      ) : (
        <Table>
          <thead>
            <tr>
              <Th />
              <Th>İşlem</Th>
              <Th>Başarılı</Th>
              <Th>Başarı %</Th>
              <Th>Ciro</Th>
              <Th>Komisyon</Th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.key}>
                <Td className="font-semibold">{labels?.[r.key] ?? r.key}</Td>
                <Td>{num(r.count)}</Td>
                <Td>{num(r.success)}</Td>
                <Td>{pct(r.successRate)}</Td>
                <Td>{money(r.volume)}</Td>
                <Td className="text-muted">{money(r.commission)}</Td>
              </tr>
            ))}
          </tbody>
        </Table>
      )}
    </Card>
  );
}

export function ReportsView() {
  const { scope } = useNav();
  const [from, setFrom] = useState(isoDay(new Date(Date.now() - 29 * 86400_000)));
  const [to, setTo] = useState(isoDay(new Date()));
  const [mode, setMode] = useState("");
  const qs = useMemo(() => `from=${from}&to=${to}${mode ? `&mode=${mode}` : ""}`, [from, to, mode]);
  const { data, error, isLoading, mutate } = useApi<Report>(`${scope}/reports/summary?${qs}`);

  return (
    <div>
      <PageHeader
        title="Raporlar"
        desc="Sanal POS, kart türü, taksit ve bankaya göre işlem dağılımı ile komisyon özeti. Tarihler Türkiye saatine göredir."
        actions={
          <a href={`/bff${scope}/reports/export.csv?${qs}`} className="inline-flex h-10 items-center gap-2 rounded-[4px] border border-linestrong px-4 text-sm font-semibold transition-colors hover:bg-ink hover:text-bg">
            <Download className="h-4 w-4" /> İşlemleri CSV indir
          </a>
        }
      />
      <Card className="mb-6">
        <div className="flex flex-wrap items-end gap-4">
          <Field label="Başlangıç"><Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
          <Field label="Bitiş"><Input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
          <ModeToggle value={mode} onChange={setMode} />
        </div>
      </Card>
      {isLoading && <Loading />}
      {error && <ErrorBox error={error} retry={() => mutate()} />}
      {data && (
        <div className="space-y-6">
          <div className="grid grid-cols-2 gap-4 md:grid-cols-4">
            <Card className="!p-4"><div className="eyebrow">Brüt ciro</div><div className="mt-1 font-mono text-[19px] font-medium tabular-nums">{money(data.summary.grossVolume)}</div></Card>
            <Card className="!p-4"><div className="eyebrow">İade</div><div className="mt-1 font-mono text-[19px] font-medium tabular-nums">{money(data.summary.refundedVolume)}</div></Card>
            <Card className="!p-4"><div className="eyebrow">Komisyon</div><div className="mt-1 font-mono text-[19px] font-medium tabular-nums">{money(data.summary.commission)}</div></Card>
            <Card className="!p-4"><div className="eyebrow">Net (komisyon sonrası)</div><div className="mt-1 font-mono text-[19px] font-medium tabular-nums text-brand">{money(data.summary.netVolume - data.summary.commission)}</div></Card>
          </div>
          <Card>
            <h3 className="mb-3 text-sm font-semibold">Günlük ciro</h3>
            {data.daily.length === 0 ? <div className="py-8 text-center text-sm text-muted">Bu aralıkta işlem yok</div> : <BarChart data={data.daily.map((d) => ({ label: d.day.slice(5), value: d.volume }))} format={(v) => money(v)} />}
          </Card>
          <BreakdownTable title="Sanal POS'a göre" rows={data.providers} />
          <div className="grid gap-6 lg:grid-cols-2">
            <BreakdownTable title="Kart türüne göre" rows={data.cardTypes} labels={CARD_TYPE_LABELS} />
            <BreakdownTable title="Kart kökenine göre" rows={data.origins} labels={ORIGIN_LABELS} />
          </div>
          <BreakdownTable title="Taksite göre" rows={data.installments} labels={{ "1": "Tek çekim" }} />
          <BreakdownTable title="Kart çıkaran bankaya göre" rows={data.issuers} />
        </div>
      )}
    </div>
  );
}
