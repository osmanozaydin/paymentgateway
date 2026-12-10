"use client";
import { CheckCircle2, Circle, CreditCard, KeyRound, Receipt } from "lucide-react";
import Link from "next/link";
import { useMemo, useState } from "react";
import { isoDay, money, num, pct, useApi, dt } from "@/lib/client";
import type { Account, ApiKey, ListResp, Payment, Report } from "@/lib/types";
import { useHref, useNav } from "../shell";
import { UsageCard } from "./billing-views";
import { BarChart, Card, EmptyState, ErrorBox, Loading, ModeToggle, PageHeader, ProgressRow, Select, StatCard, StatusBadge, Table, Td, Th } from "../ui";

const RANGES = [
  { v: "7", l: "Son 7 gün" },
  { v: "30", l: "Son 30 gün" },
  { v: "90", l: "Son 90 gün" },
];

function useReport(base: string, days: string, mode: string) {
  const range = useMemo(() => {
    const to = new Date();
    const from = new Date(Date.now() - (Number(days) - 1) * 86400_000);
    return `from=${isoDay(from)}&to=${isoDay(to)}${mode ? `&mode=${mode}` : ""}`;
  }, [days, mode]);
  return useApi<Report>(`${base}/summary?${range}`);
}

export function BreakdownCard({ title, rows, labels, metric = "volume" }: { title: string; rows: Report["providers"]; labels?: Record<string, string>; metric?: "volume" | "count" }) {
  const max = Math.max(1, ...rows.map((r) => r[metric]));
  return (
    <Card>
      <h3 className="mb-2 text-sm font-bold">{title}</h3>
      {rows.length === 0 ? (
        <div className="py-6 text-center text-sm text-muted">Veri yok</div>
      ) : (
        rows.slice(0, 8).map((r) => (
          <ProgressRow key={r.key} label={labels?.[r.key] ?? r.key} value={r[metric]} max={max} right={`${metric === "volume" ? money(r.volume) : num(r.count)} · ${pct(r.successRate, 0)}`} />
        ))
      )}
    </Card>
  );
}

export const CARD_TYPE_LABELS = { credit: "Kredi kartı", debit: "Banka kartı", prepaid: "Ön ödemeli", "-": "Bilinmiyor" };
export const ORIGIN_LABELS = { domestic: "Yurt içi", foreign: "Yurt dışı", "-": "Bilinmiyor" };

export function DashboardView({ admin }: { admin?: boolean }) {
  const { scope } = useNav();
  const href = useHref();
  const [days, setDays] = useState("30");
  const [mode, setMode] = useState("");
  const base = admin ? "/api/v1/admin/reports" : `${scope}/reports`;
  const { data, error, isLoading, mutate } = useReport(base, days, mode);
  const recent = useApi<ListResp<Payment>>(admin ? "/api/v1/admin/payments?limit=8" : `${scope}/payments?limit=8`);
  const accounts = useApi<ListResp<Account>>(admin ? null : `${scope}/accounts`);
  const keys = useApi<ListResp<ApiKey>>(admin ? null : `${scope}/api-keys`);

  const s = data?.summary;
  const showOnboarding = !admin && accounts.data && keys.data && (accounts.data.data.length === 0 || keys.data.data.filter((k) => !k.revokedAt).length === 0 || (s && s.count === 0));

  return (
    <div>
      <PageHeader
        title={admin ? "Platform Genel Bakış" : "Genel Bakış"}
        desc={admin ? "Tüm üye işyerlerinin toplam işlem hacmi ve başarı oranları." : "İşlem hacminiz, başarı oranınız ve komisyon özetiniz."}
        actions={
          <>
            <ModeToggle value={mode} onChange={setMode} />
            <Select value={days} onChange={(e) => setDays(e.target.value)} className="!w-40">
              {RANGES.map((r) => (
                <option key={r.v} value={r.v}>
                  {r.l}
                </option>
              ))}
            </Select>
          </>
        }
      />

      {!admin && <UsageCard />}

      {showOnboarding && (
        <Card className="mb-6 !bg-gradient-to-br from-brandsoft to-surface">
          <h3 className="text-base font-bold">Başlarken</h3>
          <p className="mt-1 text-sm text-muted">Ödeme almaya başlamak için şu adımları tamamlayın.</p>
          <div className="mt-4 grid gap-3 md:grid-cols-3">
            <Step done={(accounts.data?.data.length ?? 0) > 0} icon={<CreditCard className="h-4 w-4" />} title="Sanal POS tanımlayın" desc="Bankanızın veya ödeme kuruluşunuzun üye işyeri bilgilerini girin." to={href("/accounts")} />
            <Step done={(keys.data?.data.filter((k) => !k.revokedAt).length ?? 0) > 0} icon={<KeyRound className="h-4 w-4" />} title="API anahtarı alın" desc="Test anahtarıyla entegrasyonunuzu geliştirin." to={href("/developers/keys")} />
            <Step done={(s?.count ?? 0) > 0} icon={<Receipt className="h-4 w-4" />} title="İlk işlemi yapın" desc="Test kartıyla bir ödeme oluşturun." to={href("/payments")} />
          </div>
        </Card>
      )}

      {isLoading && <Loading />}
      {error && <ErrorBox error={error} retry={() => mutate()} />}
      {s && data && (
        <div className="space-y-6">
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-4 xl:grid-cols-6">
            <StatCard label="Net ciro" value={money(s.netVolume)} sub={`Brüt ${money(s.grossVolume)}`} tone="brand" />
            <StatCard label="İşlem" value={num(s.count)} sub={`${num(s.successCount)} başarılı`} />
            <StatCard label="Başarı oranı" value={pct(s.successRate)} sub={`${num(s.failedCount)} başarısız`} tone={s.successRate >= 80 ? "ok" : s.count === 0 ? undefined : "err"} />
            <StatCard label="Komisyon" value={money(s.commission)} sub="tahmini işlem maliyeti" />
            <StatCard label="İade" value={money(s.refundedVolume)} sub={`${num(s.cancelledCount)} iptal`} />
            <StatCard label="Bekleyen" value={num(s.pendingCount)} sub="3D / mutabakat" />
          </div>

          <Card>
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-sm font-bold">Günlük ciro</h3>
              <span className="text-xs text-muted">{data.daily.length} gün</span>
            </div>
            {data.daily.length === 0 ? <div className="py-10 text-center text-sm text-muted">Bu dönemde işlem yok</div> : <BarChart data={data.daily.map((d) => ({ label: d.day.slice(5), value: d.volume }))} format={(v) => money(v)} />}
          </Card>

          <div className="grid gap-4 lg:grid-cols-2 xl:grid-cols-3">
            {admin && data.merchants && <BreakdownCard title="Üye işyerlerine göre" rows={data.merchants} />}
            <BreakdownCard title="Sanal POS'a göre" rows={data.providers} />
            <BreakdownCard title="Kart türüne göre" rows={data.cardTypes} labels={CARD_TYPE_LABELS} />
            <BreakdownCard title="Kart kökenine göre" rows={data.origins} labels={ORIGIN_LABELS} />
            <BreakdownCard title="Taksite göre" rows={data.installments} labels={{ "1": "Tek çekim" }} metric="count" />
            <BreakdownCard title="Kart çıkaran bankaya göre" rows={data.issuers} />
          </div>
        </div>
      )}

      <Card pad={false} className="mt-6 overflow-hidden">
        <div className="flex items-center justify-between px-5 py-4">
          <h3 className="text-sm font-bold">Son işlemler</h3>
          <Link href={href("/payments")} className="text-sm font-semibold text-brand">
            Tümünü gör →
          </Link>
        </div>
        {recent.data && recent.data.data.length === 0 ? (
          <EmptyState icon={<Receipt className="h-6 w-6" />} title="Henüz işlem yok" desc="İlk ödemeniz burada görünecek." />
        ) : (
          <Table>
            <thead>
              <tr>
                <Th>Tarih</Th>
                <Th>İşlem No</Th>
                <Th>Tutar</Th>
                <Th>Kart</Th>
                <Th>Durum</Th>
              </tr>
            </thead>
            <tbody>
              {recent.data?.data.map((p) => (
                <tr key={p.id} className="hover:bg-surface2">
                  <Td className="whitespace-nowrap text-muted">{dt(p.createdAt)}</Td>
                  <Td>
                    <Link href={admin ? href(`/merchants/${p.merchantId}/payments/${p.id}`) : href(`/payments/${p.id}`)} className="font-mono text-[13px] font-semibold text-brand">
                      {p.id.slice(0, 16)}…
                    </Link>
                  </Td>
                  <Td className="font-semibold">{money(p.amount, p.currency)}</Td>
                  <Td className="text-muted">{p.card ? `${p.card.brand ?? ""} •••• ${p.card.last4}` : "—"}</Td>
                  <Td>
                    <StatusBadge status={p.status} />
                  </Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
    </div>
  );
}

function Step({ done, icon, title, desc, to }: { done: boolean; icon: React.ReactNode; title: string; desc: string; to: string }) {
  return (
    <Link href={to} className="flex gap-3 rounded-xl border border-line bg-surface p-4 transition hover:border-brand">
      <div className={done ? "text-ok" : "text-muted"}>{done ? <CheckCircle2 className="h-5 w-5" /> : <Circle className="h-5 w-5" />}</div>
      <div>
        <div className="flex items-center gap-1.5 text-sm font-semibold">
          {icon}
          {title}
        </div>
        <div className="mt-0.5 text-xs text-muted">{desc}</div>
      </div>
    </Link>
  );
}
