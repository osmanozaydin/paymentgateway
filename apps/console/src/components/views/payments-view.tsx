"use client";
import { Download, RefreshCw, Search } from "lucide-react";
import Link from "next/link";
import { useMemo, useState } from "react";
import { ApiError, api, dt, isoDay, money, parseMoney, useApi } from "@/lib/client";
import type { Payment } from "@/lib/types";
import { useHref, useNav } from "../shell";
import { Alert, Badge, Button, Card, Code, EmptyState, ErrorBox, Field, Input, KV, Loading, ModeToggle, Modal, PageHeader, Pagination, Select, StatusBadge, Table, Td, Th, errText, useToast } from "../ui";

const STATUSES = [
  ["", "Tüm durumlar"],
  ["captured", "Tahsil edildi"],
  ["authorized", "Ön provizyon"],
  ["pending", "Bekliyor"],
  ["requires_action", "3D bekleniyor"],
  ["declined", "Reddedildi"],
  ["failed", "Başarısız"],
  ["cancelled", "İptal"],
  ["refunded", "İade edildi"],
  ["partially_refunded", "Kısmi iade"],
];
const LIMIT = 25;

export function PaymentsView({ admin }: { admin?: boolean }) {
  const { scope } = useNav();
  const href = useHref();
  const [q, setQ] = useState("");
  const [status, setStatus] = useState("");
  const [mode, setMode] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [offset, setOffset] = useState(0);
  const [applied, setApplied] = useState("");

  const qs = useMemo(() => {
    const p = new URLSearchParams({ limit: String(LIMIT), offset: String(offset) });
    if (applied) p.set("q", applied);
    if (status) p.set("status", status);
    if (mode) p.set("mode", mode);
    if (from) p.set("from", from);
    if (to) p.set("to", to);
    return p.toString();
  }, [applied, status, mode, from, to, offset]);

  const base = admin ? "/api/v1/admin/payments" : `${scope}/payments`;
  const { data, error, isLoading, mutate } = useApi<{ data: Payment[]; total: number }>(`${base}?${qs}`);
  const exportUrl = !admin ? `/bff${scope}/reports/export.csv?${new URLSearchParams({ from: from || isoDay(new Date(Date.now() - 29 * 86400_000)), to: to || isoDay(new Date()), ...(mode ? { mode } : {}) })}` : null;

  return (
    <div>
      <PageHeader
        title={admin ? "Tüm İşlemler" : "İşlemler"}
        desc="Ödemeleri arayın, filtreleyin; iade, iptal ve kapama işlemlerini detay sayfasından yapın."
        actions={
          <>
            <Button variant="secondary" onClick={() => mutate()}>
              <RefreshCw className="h-4 w-4" /> Yenile
            </Button>
            {exportUrl && (
              <a href={exportUrl} className="inline-flex h-10 items-center gap-2 rounded-[4px] border border-linestrong px-4 text-sm font-semibold transition-colors hover:bg-ink hover:text-bg">
                <Download className="h-4 w-4" /> CSV
              </a>
            )}
          </>
        }
      />
      <Card className="mb-4">
        <form
          className="grid gap-3 md:grid-cols-[1.4fr_1fr_1fr_1fr_auto]"
          onSubmit={(e) => {
            e.preventDefault();
            setOffset(0);
            setApplied(q.trim());
          }}
        >
          <Field label="Ara">
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-3 h-4 w-4 text-muted" />
              <Input className="!pl-9" placeholder="İşlem no, sipariş no, son 4 hane, auth/RRN" value={q} onChange={(e) => setQ(e.target.value)} />
            </div>
          </Field>
          <Field label="Durum">
            <Select
              value={status}
              onChange={(e) => {
                setStatus(e.target.value);
                setOffset(0);
              }}
            >
              {STATUSES.map(([v, l]) => (
                <option key={v} value={v}>
                  {l}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Başlangıç">
            <Input type="date" value={from} onChange={(e) => (setFrom(e.target.value), setOffset(0))} />
          </Field>
          <Field label="Bitiş">
            <Input type="date" value={to} onChange={(e) => (setTo(e.target.value), setOffset(0))} />
          </Field>
          <div className="flex items-end gap-2">
            <Button type="submit">Filtrele</Button>
          </div>
        </form>
        <div className="mt-3">
          <ModeToggle
            value={mode}
            onChange={(v) => {
              setMode(v);
              setOffset(0);
            }}
          />
        </div>
      </Card>

      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && <EmptyState title="İşlem bulunamadı" desc="Filtreleri değiştirin veya ilk ödemenizi oluşturun." />}
        {data && data.data.length > 0 && (
          <>
            <Table>
              <thead>
                <tr>
                  <Th>Tarih</Th>
                  <Th>İşlem No</Th>
                  <Th>Sipariş</Th>
                  <Th>Tutar</Th>
                  <Th>Taksit</Th>
                  <Th>Kart</Th>
                  <Th>Sanal POS</Th>
                  <Th>Mod</Th>
                  <Th>Durum</Th>
                </tr>
              </thead>
              <tbody>
                {data.data.map((p) => (
                  <tr key={p.id} className="hover:bg-surface2">
                    <Td className="whitespace-nowrap text-muted">{dt(p.createdAt)}</Td>
                    <Td>
                      <Link href={admin ? href(`/merchants/${p.merchantId}/payments/${p.id}`) : href(`/payments/${p.id}`)} className="font-mono text-[13px] font-semibold text-brand">
                        {p.id.slice(0, 18)}…
                      </Link>
                    </Td>
                    <Td className="max-w-[140px] truncate text-muted">{p.merchantOrderId || "—"}</Td>
                    <Td className="whitespace-nowrap font-semibold">{money(p.amount, p.currency)}</Td>
                    <Td className="text-muted">{p.installment > 1 ? `${p.installment}x` : "Tek"}</Td>
                    <Td className="whitespace-nowrap text-muted">{p.card ? `${p.card.brand ?? ""} •••• ${p.card.last4}` : "—"}</Td>
                    <Td className="text-muted">{p.provider?.code ?? "—"}</Td>
                    <Td>{p.mode === "live" ? <Badge tone="ok">Canlı</Badge> : <Badge tone="warn">Test</Badge>}</Td>
                    <Td>
                      <StatusBadge status={p.status} />
                    </Td>
                  </tr>
                ))}
              </tbody>
            </Table>
            <Pagination total={data.total} limit={LIMIT} offset={offset} onChange={setOffset} />
          </>
        )}
      </Card>
    </div>
  );
}

// ---------------------------------------------------------------- Detay

type OpKind = "capture" | "cancel" | "refund";
const OP_LABEL: Record<OpKind, string> = { capture: "Ön provizyonu kapat", cancel: "İptal et", refund: "İade et" };
const TXN_LABEL = { capture: "Kapama", cancel: "İptal", refund: "İade" };

export function PaymentDetail({ id }: { id: string }) {
  const { scope } = useNav();
  const href = useHref();
  const toast = useToast();
  const { data: p, error, isLoading, mutate } = useApi<Payment>(`${scope}/payments/${id}`);
  const [op, setOp] = useState<OpKind | null>(null);
  const [amount, setAmount] = useState("");
  const [busy, setBusy] = useState(false);
  const [bank, setBank] = useState<null | { state: string; found: boolean; message?: string; authCode?: string; rrn?: string; amount?: number }>(null);
  const [querying, setQuerying] = useState(false);

  if (isLoading) return <Loading />;
  if (error || !p) return <ErrorBox error={error} retry={() => mutate()} />;

  const remaining = p.capturedAmount - p.refundedAmount;
  const canCapture = p.status === "authorized";
  const canCancel = (p.status === "authorized" || p.status === "captured") && p.refundedAmount === 0;
  const canRefund = (p.status === "captured" || p.status === "partially_refunded") && remaining > 0;

  const openOp = (k: OpKind) => {
    setOp(k);
    setAmount(k === "capture" ? (p.amount / 100).toFixed(2).replace(".", ",") : k === "refund" ? (remaining / 100).toFixed(2).replace(".", ",") : "");
  };

  const run = async () => {
    if (!op) return;
    const body: { amount?: number } = {};
    if (op !== "cancel") {
      const m = parseMoney(amount);
      if (Number.isNaN(m) || m <= 0) return toast("err", "Geçerli bir tutar girin");
      body.amount = m;
    }
    setBusy(true);
    try {
      await api(`${scope}/payments/${id}/${op}`, { method: "POST", body });
      toast("ok", `${OP_LABEL[op]} işlemi başarılı`);
      setOp(null);
      await mutate();
    } catch (e) {
      if (e instanceof ApiError && e.code.startsWith("provider_")) toast("err", `Banka işlemi reddetti: ${e.message}`);
      else toast("err", errText(e));
      await mutate();
    } finally {
      setBusy(false);
    }
  };

  const query = async () => {
    setQuerying(true);
    try {
      const r = await api<{ bank: NonNullable<typeof bank> }>(`${scope}/payments/${id}/query`, { method: "POST" });
      setBank(r.bank);
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setQuerying(false);
    }
  };

  return (
    <div>
      <div className="mb-4 text-sm">
        <Link href={href("/payments")} className="eyebrow hover:text-ink">
          ← İşlemler
        </Link>
      </div>
      <PageHeader
        title={money(p.amount, p.currency)}
        desc={`${p.id} · ${dt(p.createdAt, true)}`}
        actions={
          <>
            <StatusBadge status={p.status} />
            {p.mode === "live" ? <Badge tone="ok">Canlı</Badge> : <Badge tone="warn">Test</Badge>}
            <Button variant="secondary" loading={querying} onClick={query} disabled={!p.provider}>
              <RefreshCw className="h-4 w-4" /> Bankada sorgula
            </Button>
            {canCapture && <Button onClick={() => openOp("capture")}>Kapat</Button>}
            {canRefund && (
              <Button variant="secondary" onClick={() => openOp("refund")}>
                İade
              </Button>
            )}
            {canCancel && (
              <Button variant="danger" onClick={() => openOp("cancel")}>
                İptal
              </Button>
            )}
          </>
        }
      />

      {p.status === "pending" && p.error?.kind === "unknown_outcome" && (
        <div className="mb-4">
          <Alert tone="warn" title="Sonuç doğrulanıyor">
            Sanal POS&apos;tan yanıt alınamadı. Çifte çekimi önlemek için başka POS&apos;a yönlendirme yapılmadı; sistem sonucu otomatik sorgulayıp kesinleştirecek. &quot;Bankada sorgula&quot; ile hemen kontrol edebilirsiniz.
          </Alert>
        </div>
      )}
      {p.error && p.status !== "pending" && (
        <div className="mb-4">
          <Alert tone="err" title={`Hata: ${p.error.kind}${p.error.code ? ` (${p.error.code})` : ""}`}>
            {p.error.message}
          </Alert>
        </div>
      )}
      {bank && (
        <div className="mb-4">
          <Alert tone="info" title={`Bankadaki durum: ${bank.found ? bank.state : "kayıt bulunamadı"}`}>
            {[bank.message, bank.authCode && `Auth: ${bank.authCode}`, bank.rrn && `RRN: ${bank.rrn}`].filter(Boolean).join(" · ")}
          </Alert>
        </div>
      )}

      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <h3 className="mb-3 text-sm font-semibold">Ödeme</h3>
          <KV
            items={[
              ["Tür", p.kind === "preauth" ? "Ön provizyon" : "Satış"],
              ["Güvenlik", p.secure ? "3D Secure" : "3D'siz"],
              ["Taksit", p.installment > 1 ? `${p.installment} taksit` : "Tek çekim"],
              ["Tahsil edilen", money(p.capturedAmount, p.currency)],
              ["İade edilen", money(p.refundedAmount, p.currency)],
              ["Puan", p.pointsUsed ? money(p.pointsUsed, p.currency) : "—"],
              ["Sipariş no", p.merchantOrderId || "—"],
              ["Açıklama", p.description || "—"],
              ["Auth kodu", p.authCode ? <Code key="a">{p.authCode}</Code> : "—"],
              ["RRN", p.rrn ? <Code key="r">{p.rrn}</Code> : "—"],
              ["Tamamlanma", dt(p.completedAt, true)],
            ]}
          />
        </Card>
        <Card>
          <h3 className="mb-3 text-sm font-semibold">Kart ve komisyon</h3>
          <KV
            items={[
              ["Kart", p.card ? `${p.card.brand ?? ""} •••• ${p.card.last4} (BIN ${p.card.bin})` : "—"],
              ["Tür / köken", p.card ? `${p.card.type ?? "?"} · ${p.card.origin ?? "?"}` : "—"],
              ["Kart çıkaran banka", p.card?.issuer || "—"],
              ["Sanal POS", p.provider ? <Code key="p">{p.provider.code}</Code> : "—"],
              ["Hesap", p.provider ? <Code key="h">{p.provider.accountId}</Code> : "—"],
              ["Komisyon oranı", p.commission ? `%${p.commission.rate}` : "tanımlı değil"],
              ["Komisyon tutarı", p.commission ? money(p.commission.amount, p.currency) : "—"],
              ["Net tutar", p.commission ? money(p.commission.net, p.currency) : "—"],
              ["Müşteri", p.customer ? [p.customer.name, p.customer.email].filter(Boolean).join(" · ") || "—" : "—"],
            ]}
          />
        </Card>
      </div>

      <Card pad={false} className="mt-4 overflow-hidden">
        <div className="px-5 py-4">
          <h3 className="text-sm font-semibold">Sanal POS denemeleri</h3>
          <p className="text-xs text-muted">Yönlendirme ve failover sırasında yapılan tüm sağlayıcı çağrıları.</p>
        </div>
        <Table>
          <thead>
            <tr>
              <Th>#</Th>
              <Th>İşlem</Th>
              <Th>Sağlayıcı</Th>
              <Th>Sonuç</Th>
              <Th>Kod</Th>
              <Th>Mesaj</Th>
              <Th>Süre</Th>
              <Th>Zaman</Th>
            </tr>
          </thead>
          <tbody>
            {(p.attempts ?? []).map((a) => (
              <tr key={a.id}>
                <Td>{a.seq}</Td>
                <Td>{a.op}</Td>
                <Td>{a.providerCode}</Td>
                <Td>
                  <Badge tone={a.status === "approved" ? "ok" : a.status === "pending" ? "info" : a.status === "declined" ? "err" : "warn"}>{a.status}{a.errorKind ? ` · ${a.errorKind}` : ""}</Badge>
                </Td>
                <Td className="font-mono text-xs">{a.code || "—"}</Td>
                <Td className="max-w-[280px] truncate text-muted" >{a.message || "—"}</Td>
                <Td className="text-muted">{a.latencyMs} ms</Td>
                <Td className="whitespace-nowrap text-muted">{dt(a.createdAt, true)}</Td>
              </tr>
            ))}
          </tbody>
        </Table>
      </Card>

      <Card pad={false} className="mt-4 overflow-hidden">
        <div className="px-5 py-4">
          <h3 className="text-sm font-semibold">Kapama, iptal ve iade hareketleri</h3>
        </div>
        {(p.transactions ?? []).length === 0 ? (
          <div className="px-5 pb-6 text-sm text-muted">Henüz hareket yok.</div>
        ) : (
          <Table>
            <thead>
              <tr>
                <Th>Tür</Th>
                <Th>Tutar</Th>
                <Th>Durum</Th>
                <Th>Mesaj</Th>
                <Th>Yapan</Th>
                <Th>Zaman</Th>
              </tr>
            </thead>
            <tbody>
              {p.transactions!.map((t) => (
                <tr key={t.id}>
                  <Td>{TXN_LABEL[t.type]}</Td>
                  <Td className="font-semibold">{money(t.amount, p.currency)}</Td>
                  <Td>
                    <Badge tone={t.status === "approved" ? "ok" : t.status === "declined" ? "err" : "warn"}>{t.status}</Badge>
                  </Td>
                  <Td className="max-w-[300px] truncate text-muted">{t.message || t.code || "—"}</Td>
                  <Td className="text-muted">{t.createdBy}</Td>
                  <Td className="whitespace-nowrap text-muted">{dt(t.createdAt, true)}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>

      <Modal
        open={op !== null}
        onClose={() => setOp(null)}
        title={op ? OP_LABEL[op] : ""}
        footer={
          <>
            <Button variant="secondary" onClick={() => setOp(null)}>
              Vazgeç
            </Button>
            <Button variant={op === "cancel" ? "danger" : "primary"} loading={busy} onClick={run}>
              Onayla
            </Button>
          </>
        }
      >
        {op === "cancel" ? (
          <p className="text-sm">Bu ödeme bankada iptal edilecek ve tutar müşterinin kartına iade edilecektir. Bu işlem geri alınamaz.</p>
        ) : (
          <div className="space-y-3">
            <Field label="Tutar (₺)" hint={op === "refund" ? `İade edilebilir en fazla ${money(remaining, p.currency)}` : `En fazla ${money(p.amount, p.currency)}`}>
              <Input value={amount} onChange={(e) => setAmount(e.target.value)} inputMode="decimal" />
            </Field>
            {op === "refund" && <p className="text-xs text-muted">Puanlı satışlarda puan iadesi banka tarafından otomatik yapılır.</p>}
          </div>
        )}
      </Modal>
    </div>
  );
}
