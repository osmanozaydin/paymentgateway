"use client";
import { AlertTriangle, CheckCircle2, Clock, MinusCircle, Search, XCircle } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { dt, num, useApi } from "@/lib/client";
import type { MonitoringLog, MonitoringOverview, MonitoringPoint, ProviderHealth } from "@/lib/types";
import { useHref } from "../shell";
import { BarChart, Badge, Card, EmptyState, ErrorBox, Field, Input, Loading, Modal, PageHeader, Select, StatCard, Table, Td, Th } from "../ui";

const STATUS_TONE = { ok: "ok", degraded: "warn", down: "err", idle: "neutral" } as const;
const STATUS_LABEL = { ok: "Sağlıklı", degraded: "Yavaş / kısmi hata", down: "Arızalı görünüyor", idle: "Trafik yok" } as const;
const STATUS_ICON = { ok: CheckCircle2, degraded: AlertTriangle, down: XCircle, idle: MinusCircle } as const;

const ms = (v: number | null) => (v === null ? "—" : `${Math.round(v)} ms`);
const pct = (a: number, b: number) => (b === 0 ? "—" : `%${Math.round((a / b) * 100)}`);

// ---------------------------------------------------------------- Genel Durum

export function MonitoringOverviewView() {
  const { data, error, isLoading, mutate } = useApi<MonitoringOverview>("/api/v1/admin/monitoring/overview");
  if (isLoading) return <Loading />;
  if (error || !data) return <ErrorBox error={error} retry={() => mutate()} />;
  const statusRow = Object.entries(data.paymentsByStatus24h).sort((a, b) => b[1] - a[1]);
  return (
    <div>
      <PageHeader title="Genel Durum" desc="Son 24 saatteki işlem hacmi ve sistemin arka plan işlerinin (webhook teslimatı, tekrarlayan ödeme, mutabakat) kuyruk derinliği. 60 saniyede bir tazelenir." />
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <StatCard label="Canlı işlem (24s)" value={num(data.livePayments24h)} />
        <StatCard label="Test işlemi (24s)" value={num(data.testPayments24h)} />
        <StatCard label="Onay bekleyen üye işyeri" value={num(data.merchantsPendingApproval)} tone={data.merchantsPendingApproval > 0 ? "brand" : undefined} />
        <StatCard label="Aktif üye işyeri" value={num(data.merchantsActive)} />
      </div>

      <div className="mt-6 grid gap-4 lg:grid-cols-2">
        <Card>
          <h3 className="mb-3 text-sm font-semibold">Son 24 saat: ödeme durumları</h3>
          {statusRow.length === 0 ? <p className="text-sm text-muted">Son 24 saatte ödeme yok.</p> : (
            <div className="space-y-2">
              {statusRow.map(([s, n]) => (
                <div key={s} className="flex items-center justify-between text-sm">
                  <span className="capitalize text-muted">{s}</span>
                  <span className="font-semibold">{num(n)}</span>
                </div>
              ))}
            </div>
          )}
        </Card>
        <Card>
          <h3 className="mb-3 text-sm font-semibold">Kuyruklar ve gecikmeler</h3>
          <div className="space-y-3 text-sm">
            <Row label="15 dk'dan uzun süredir sonuçlanmamış ödeme" value={data.stuckPending} warnAbove={0} hint="Mutabakat işçisi bunları kısa sürede almalı; sürekli artıyorsa işçiyi kontrol edin." />
            <Row label="Gönderilmeyi bekleyen webhook" value={data.webhookPending} warnAbove={50} />
            <Row label="Son 24 saatte başarısız webhook" value={data.webhookFailed24h} warnAbove={0} />
            <Row label="Vadesi gelen tekrarlayan ödeme" value={data.recurringDue} warnAbove={20} hint="İşçi dakikada bir çalışır; bu sayı normalde düşük olmalı." />
            <Row label="Gecikmede tekrarlayan ödeme planı" value={data.recurringPastDue} warnAbove={0} />
            <Row label="Tahsilatı gecikmiş abonelik" value={data.subscriptionsPastDue} warnAbove={0} />
          </div>
        </Card>
      </div>
    </div>
  );
}

function Row({ label, value, warnAbove, hint }: { label: string; value: number; warnAbove: number; hint?: string }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <div>
        <div className="text-muted">{label}</div>
        {hint && <div className="text-xs text-muted/70">{hint}</div>}
      </div>
      <Badge tone={value > warnAbove ? "warn" : "ok"}>{num(value)}</Badge>
    </div>
  );
}

// ---------------------------------------------------------------- Banka Durumu

export function MonitoringBanksView() {
  const { data, error, isLoading, mutate } = useApi<{ data: ProviderHealth[] }>("/api/v1/admin/monitoring/providers");
  const [selected, setSelected] = useState<ProviderHealth | null>(null);
  if (isLoading) return <Loading />;
  if (error || !data) return <ErrorBox error={error} retry={() => mutate()} />;
  const list = [...data.data].sort((a, b) => b.attempts1h - a.attempts1h || b.attempts24h - a.attempts24h);
  const trouble = list.filter((p) => p.status === "down" || p.status === "degraded");
  return (
    <div>
      <PageHeader title="Banka Durumu" desc="Ayrı bir nabız kontrolü yapılmaz; gerçek işlem trafiğinden (son 1 ve 24 saat) canlı olarak hesaplanır. Trafiği olmayan bankalar 'trafik yok' görünür, bu arızalı olduğu anlamına gelmez." />
      {trouble.length > 0 && (
        <div className="mb-4 flex flex-wrap gap-2">
          {trouble.map((p) => (
            <Badge key={p.code} tone={STATUS_TONE[p.status]}><AlertTriangle className="mr-1 h-3 w-3" />{p.name}: {STATUS_LABEL[p.status]}</Badge>
          ))}
        </div>
      )}
      <Card pad={false} className="overflow-hidden">
        <Table>
          <thead><tr><Th>Sağlayıcı</Th><Th>Durum</Th><Th>Son 1 saat</Th><Th>Onay oranı (1s)</Th><Th>Ort. / p95 gecikme</Th><Th>Son 24 saat</Th><Th>Aktif hesap</Th><Th>Son işlem</Th></tr></thead>
          <tbody>
            {list.map((p) => {
              const Icon = STATUS_ICON[p.status];
              return (
                <tr key={p.code} className="cursor-pointer hover:bg-surface2" onClick={() => setSelected(p)}>
                  <Td><div className="font-semibold">{p.name}</div><div className="font-mono text-xs text-muted">{p.code}</div></Td>
                  <Td><Badge tone={STATUS_TONE[p.status]}><Icon className="mr-1 h-3 w-3" />{STATUS_LABEL[p.status]}</Badge></Td>
                  <Td>{num(p.attempts1h)} deneme{p.errors1h > 0 && <span className="ml-1.5 text-xs text-err">({p.errors1h} hata)</span>}</Td>
                  <Td>{pct(p.approved1h, p.attempts1h)}</Td>
                  <Td className="whitespace-nowrap text-xs">{ms(p.avgLatencyMs1h)} / {ms(p.p95LatencyMs1h)}</Td>
                  <Td>{num(p.attempts24h)}{p.errors24h > 0 && <span className="ml-1.5 text-xs text-err">({p.errors24h} hata)</span>}</Td>
                  <Td>{num(p.activeAccounts)}</Td>
                  <Td className="text-xs text-muted">{p.lastAttemptAt ? dt(p.lastAttemptAt) : "—"}</Td>
                </tr>
              );
            })}
          </tbody>
        </Table>
      </Card>
      {selected && <ProviderDetailModal provider={selected} onClose={() => setSelected(null)} />}
    </div>
  );
}

function ProviderDetailModal({ provider, onClose }: { provider: ProviderHealth; onClose: () => void }) {
  const [hours, setHours] = useState(24);
  const { data, isLoading } = useApi<{ data: MonitoringPoint[] }>(`/api/v1/admin/monitoring/providers/${provider.code}/timeseries?hours=${hours}`);
  const href = useHref();
  const Icon = STATUS_ICON[provider.status];
  return (
    <Modal open wide onClose={onClose} title={provider.name} footer={<Link href={href(`/monitoring/logs?provider=${provider.code}`)} className="text-sm font-semibold text-brand">Bu sağlayıcının loglarını gör →</Link>}>
      <div className="space-y-5">
        <div className="flex flex-wrap items-center gap-3">
          <Badge tone={STATUS_TONE[provider.status]}><Icon className="mr-1 h-3 w-3" />{STATUS_LABEL[provider.status]}</Badge>
          <span className="text-sm text-muted">{provider.activeAccounts} aktif hesap · son işlem {provider.lastAttemptAt ? dt(provider.lastAttemptAt) : "—"}</span>
        </div>
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          <StatCard label="1s onay oranı" value={pct(provider.approved1h, provider.attempts1h)} />
          <StatCard label="1s ort. gecikme" value={ms(provider.avgLatencyMs1h)} />
          <StatCard label="1s p95 gecikme" value={ms(provider.p95LatencyMs1h)} />
          <StatCard label="24s deneme" value={num(provider.attempts24h)} />
        </div>
        <div className="flex items-center justify-between">
          <h4 className="text-sm font-semibold">İşlem hacmi</h4>
          <Select className="!h-8 !w-32" value={hours} onChange={(e) => setHours(Number(e.target.value))}>
            <option value={1}>Son 1 saat</option>
            <option value={24}>Son 24 saat</option>
            <option value={168}>Son 7 gün</option>
          </Select>
        </div>
        {isLoading && <Loading />}
        {data && data.data.length === 0 && <p className="text-sm text-muted">Bu aralıkta trafik yok.</p>}
        {data && data.data.length > 0 && (
          <BarChart height={140} data={data.data.map((p) => ({ label: shortTime(p.bucket, hours), value: p.attempts, sub: p.errors }))} />
        )}
      </div>
    </Modal>
  );
}

function shortTime(iso: string, hours: number): string {
  const d = new Date(iso);
  return hours > 48 ? d.toLocaleDateString("tr-TR", { day: "2-digit", month: "2-digit" }) : d.toLocaleTimeString("tr-TR", { hour: "2-digit", minute: "2-digit" });
}

// ---------------------------------------------------------------- Detaylı Loglar

const STATUS_OPTIONS = ["", "approved", "declined", "error", "pending", "requires_action"];
const OP_LABEL: Record<string, string> = { sale: "Satış", begin3ds: "3D başlat", complete3ds: "3D tamamla", postauth: "Kapama", cancel: "İptal", refund: "İade", search: "Sorgu", pointsinquiry: "Puan sorgu" };
const LOG_STATUS_TONE: Record<string, "ok" | "err" | "warn" | "neutral"> = { approved: "ok", declined: "err", error: "err", pending: "warn", requires_action: "warn" };

export function MonitoringLogsView({ initialProvider }: { initialProvider?: string }) {
  const [f, setF] = useState({ provider: initialProvider ?? "", status: "", merchantId: "", hours: "24" });
  const providers = useApi<{ data: ProviderHealth[] }>("/api/v1/admin/monitoring/providers");
  const qs = new URLSearchParams({ hours: f.hours, limit: "200", ...(f.provider && { provider: f.provider }), ...(f.status && { status: f.status }), ...(f.merchantId && { merchantId: f.merchantId }) });
  const { data, error, isLoading, mutate } = useApi<{ data: MonitoringLog[] }>(`/api/v1/admin/monitoring/logs?${qs.toString()}`);
  const href = useHref();

  return (
    <div>
      <PageHeader title="Detaylı Loglar" desc="Sağlayıcılara giden her isteğin sonucu (kart verisi içermez). İzleme ekibi hata ayıklama için kullanır." />
      <Card className="mb-4">
        <div className="flex flex-wrap items-end gap-3">
          <Field label="Sağlayıcı"><Select className="!w-44" value={f.provider} onChange={(e) => setF({ ...f, provider: e.target.value })}><option value="">Tümü</option>{providers.data?.data.map((p) => <option key={p.code} value={p.code}>{p.name}</option>)}</Select></Field>
          <Field label="Sonuç"><Select className="!w-40" value={f.status} onChange={(e) => setF({ ...f, status: e.target.value })}>{STATUS_OPTIONS.map((s) => <option key={s} value={s}>{s || "Tümü"}</option>)}</Select></Field>
          <Field label="Üye işyeri kimliği"><Input className="!w-48" value={f.merchantId} onChange={(e) => setF({ ...f, merchantId: e.target.value })} placeholder="mer_..." /></Field>
          <Field label="Aralık"><Select className="!w-32" value={f.hours} onChange={(e) => setF({ ...f, hours: e.target.value })}><option value="1">Son 1 saat</option><option value="24">Son 24 saat</option><option value="168">Son 7 gün</option></Select></Field>
        </div>
      </Card>
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && <EmptyState icon={<Search className="h-6 w-6" />} title="Kayıt bulunamadı" desc="Filtreleri genişletmeyi deneyin." />}
        {data && data.data.length > 0 && (
          <Table>
            <thead><tr><Th>Zaman</Th><Th>Sağlayıcı</Th><Th>İşlem</Th><Th>Sonuç</Th><Th>Kod / mesaj</Th><Th>Gecikme</Th><Th>Üye işyeri</Th></tr></thead>
            <tbody>
              {data.data.map((l) => (
                <tr key={l.id} className="hover:bg-surface2">
                  <Td className="whitespace-nowrap text-xs text-muted"><Clock className="mr-1 inline h-3 w-3" />{dt(l.createdAt, true)}</Td>
                  <Td className="font-mono text-xs">{l.providerCode}<div className="text-muted">{l.accountName}</div></Td>
                  <Td className="text-xs">{OP_LABEL[l.op] ?? l.op}</Td>
                  <Td><Badge tone={LOG_STATUS_TONE[l.status] ?? "neutral"}>{l.status}</Badge></Td>
                  <Td className="max-w-[280px]"><div className="font-mono text-xs">{l.code || "—"}</div><div className="truncate text-xs text-muted" title={l.message}>{l.message}</div></Td>
                  <Td className="whitespace-nowrap text-xs">{l.latencyMs} ms</Td>
                  <Td className="text-xs">
                    {l.merchantId ? <Link className="hover:text-brand" href={href(`/merchants/${l.merchantId}`)}>{l.merchantName || l.merchantId}</Link> : "—"}
                    {l.paymentId && <div className="font-mono text-muted">{l.paymentId}</div>}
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
