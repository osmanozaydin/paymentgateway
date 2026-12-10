"use client";
import { CreditCard, Pause, Play, Plus, Repeat, Search, Trash2, XCircle } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { api, dt, money, parseMoney, useApi } from "@/lib/client";
import type { RecurringPlan, SavedCard } from "@/lib/types";
import { useHref, useNav } from "../shell";
import { Alert, Badge, Button, Card, EmptyState, ErrorBox, Field, Input, KV, Loading, Modal, ModeToggle, PageHeader, Select, Table, Td, Th, errText, useToast } from "../ui";

const cardLabel = (c: Pick<SavedCard, "brand" | "last4">) => `${c.brand ? c.brand.toUpperCase() : "Kart"} •••• ${c.last4}`;

// ---------------------------------------------------------------- Kayıtlı kartlar

export function CardsView() {
  const { scope } = useNav();
  const toast = useToast();
  const [mode, setMode] = useState("test");
  const [q, setQ] = useState("");
  const [ref, setRef] = useState("");
  const { data, error, isLoading, mutate } = useApi<{ data: SavedCard[] }>(`${scope}/cards?mode=${mode}&limit=200${ref ? `&customerRef=${encodeURIComponent(ref)}` : ""}`);

  const remove = async (c: SavedCard) => {
    if (!confirm(`${cardLabel(c)} (${c.customerRef}) silinsin mi? Bu kartla kurulu tekrarlayan ödemeler bir sonraki tahsilatta gecikmeye düşer.`)) return;
    try {
      await api(`${scope}/cards/${c.id}`, { method: "DELETE" });
      toast("ok", "Kart silindi; şifreli kart numarası kalıcı olarak temizlendi");
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };

  return (
    <div>
      <PageHeader
        title="Kayıtlı Kartlar"
        desc="Müşterilerinizin sonraki ödemeler ve abonelikler için kaydedilen kartları. Kart numaraları şifreli saklanır, CVV saklanmaz; burada yalnızca son 4 hane görünür."
        actions={<ModeToggle value={mode} onChange={setMode} />}
      />
      <Card className="mb-4">
        <form className="flex flex-wrap items-end gap-3" onSubmit={(e) => { e.preventDefault(); setRef(q.trim()); }}>
          <Field label="Müşteri kimliği (customerRef)" className="min-w-[240px] flex-1"><Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="ör. musteri-1042" /></Field>
          <Button type="submit" variant="secondary"><Search className="h-4 w-4" /> Ara</Button>
          {ref && <Button type="button" variant="ghost" onClick={() => { setQ(""); setRef(""); }}>Temizle</Button>}
        </form>
      </Card>
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && (
          <EmptyState
            icon={<CreditCard className="h-6 w-6" />}
            title="Kayıtlı kart yok"
            desc="Kartlar, ödeme isteğinde saveCard + customerRef gönderildiğinde ya da kart kaydı seçili ödeme linkiyle ödeme alındığında, ödeme onaylanınca kaydedilir."
          />
        )}
        {data && data.data.length > 0 && (
          <Table>
            <thead><tr><Th>Kart</Th><Th>Müşteri</Th><Th>Banka</Th><Th>Son kullanma</Th><Th>Son kullanım</Th><Th>Kayıt</Th><Th /></tr></thead>
            <tbody>
              {data.data.map((c) => (
                <tr key={c.id} className="hover:bg-surface2">
                  <Td><div className="font-semibold">{cardLabel(c)}</div><div className="font-mono text-xs text-muted">{c.id}</div></Td>
                  <Td className="font-mono text-xs">{c.customerRef}</Td>
                  <Td className="text-xs text-muted">{c.issuer || "—"} · {c.type === "debit" ? "Banka kartı" : c.type === "credit" ? "Kredi kartı" : c.type || "—"}</Td>
                  <Td>{c.expMonth}/{c.expYear.slice(-2)}</Td>
                  <Td className="text-muted">{dt(c.lastUsedAt)}</Td>
                  <Td className="text-muted">{dt(c.createdAt)}</Td>
                  <Td className="text-right"><Button variant="ghost" size="sm" onClick={() => remove(c)}><Trash2 className="h-4 w-4 text-err" /></Button></Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      <p className="mt-3 text-xs text-muted">
        API: <code>POST /v1/payments</code> ile <code>{`"saveCard": true, "customerRef": "..."`}</code> gönderin; sonraki ödemelerde <code>{`"cardId": "card_..."`}</code> kullanın. Kart kaydı için müşterinizin açık onayını almanız gerekir.
      </p>
    </div>
  );
}

// ---------------------------------------------------------------- Tekrarlayan ödemeler

const STATUS: Record<RecurringPlan["status"], [string, "ok" | "warn" | "err" | "neutral" | "info"]> = {
  active: ["Aktif", "ok"], paused: ["Duraklatıldı", "neutral"], past_due: ["Gecikmede", "err"], cancelled: ["İptal", "neutral"], completed: ["Tamamlandı", "info"],
};
const UNIT_TR: Record<RecurringPlan["interval"], string> = { day: "gün", week: "hafta", month: "ay", year: "yıl" };
const everyText = (p: Pick<RecurringPlan, "interval" | "intervalCount">) => (p.intervalCount === 1 ? `Her ${UNIT_TR[p.interval]}` : `${p.intervalCount} ${UNIT_TR[p.interval]}da bir`);
const RUN_TR: Record<string, [string, "ok" | "err" | "warn" | "neutral"]> = {
  captured: ["Tahsil edildi", "ok"], authorized: ["Provizyon", "ok"], declined: ["Reddedildi", "err"], failed: ["Başarısız", "err"], invalid: ["Geçersiz kart", "err"], pending: ["Bekliyor", "warn"],
};

export function RecurringView() {
  const { scope } = useNav();
  const toast = useToast();
  const [mode, setMode] = useState("test");
  const [status, setStatus] = useState("");
  const [creating, setCreating] = useState(false);
  const [open, setOpen] = useState<string | null>(null);
  const { data, error, isLoading, mutate } = useApi<{ data: RecurringPlan[]; total: number }>(`${scope}/recurring?mode=${mode}&limit=200${status ? `&status=${status}` : ""}`);

  return (
    <div>
      <PageHeader
        title="Tekrarlayan Ödemeler"
        desc="Kayıtlı karttan belirli aralıklarla otomatik tahsilat (abonelik, taksitli üyelik, düzenli hizmet bedeli). Tahsilatlar 3D Secure'suz, üye işyeri başlatımlı yapılır; başarısız olursa belirlediğiniz aralıkla yeniden denenir."
        actions={<><ModeToggle value={mode} onChange={setMode} /><Button onClick={() => setCreating(true)}><Plus className="h-4 w-4" /> Yeni plan</Button></>}
      />
      <div className="mb-4 flex flex-wrap gap-2">
        {[["", "Tümü"], ["active", "Aktif"], ["past_due", "Gecikmede"], ["paused", "Duraklatıldı"], ["completed", "Tamamlandı"], ["cancelled", "İptal"]].map(([v, l]) => (
          <Button key={v} size="sm" variant={status === v ? "primary" : "secondary"} onClick={() => setStatus(v)}>{l}</Button>
        ))}
      </div>
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && <EmptyState icon={<Repeat className="h-6 w-6" />} title="Tekrarlayan ödeme planı yok" desc="Kayıtlı bir karta plan tanımlayın; ilk tahsilat başlangıç tarihinde yapılır." />}
        {data && data.data.length > 0 && (
          <Table>
            <thead><tr><Th>Plan</Th><Th>Müşteri</Th><Th>Tutar</Th><Th>Sıklık</Th><Th>Tahsilat</Th><Th>Sonraki</Th><Th>Durum</Th></tr></thead>
            <tbody>
              {data.data.map((p) => {
                const [label, tone] = STATUS[p.status];
                return (
                  <tr key={p.id} className="cursor-pointer hover:bg-surface2" onClick={() => setOpen(p.id)}>
                    <Td><div className="font-semibold">{p.description || "Tekrarlayan ödeme"}</div><div className="font-mono text-xs text-muted">{p.id}</div></Td>
                    <Td className="font-mono text-xs">{p.customerRef}</Td>
                    <Td className="font-semibold">{money(p.amount, p.currency)}</Td>
                    <Td>{everyText(p)}</Td>
                    <Td>{p.runCount}{p.maxRuns ? ` / ${p.maxRuns}` : ""}</Td>
                    <Td className="text-muted">{dt(p.nextRunAt)}</Td>
                    <Td><Badge tone={tone}>{label}</Badge>{p.lastError && p.status !== "active" && <div className="mt-1 max-w-[200px] truncate text-xs text-muted" title={p.lastError}>{p.lastError}</div>}</Td>
                  </tr>
                );
              })}
            </tbody>
          </Table>
        )}
      </Card>
      {creating && <CreateRecurringModal mode={mode} onClose={() => setCreating(false)} onDone={async () => { setCreating(false); await mutate(); toast("ok", "Plan oluşturuldu"); }} />}
      {open && <RecurringModal id={open} onClose={() => setOpen(null)} onChanged={() => mutate()} />}
    </div>
  );
}

function CreateRecurringModal({ mode, onClose, onDone }: { mode: string; onClose: () => void; onDone: () => void }) {
  const { scope } = useNav();
  const href = useHref();
  const toast = useToast();
  const cards = useApi<{ data: SavedCard[] }>(`${scope}/cards?mode=${mode}&limit=200`);
  const [f, setF] = useState({ cardId: "", amount: "", description: "", interval: "month", count: "1", start: "", maxRuns: "", maxRetries: "3", retryHours: "24" });
  const [errs, setErrs] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const set = (k: keyof typeof f, v: string) => setF({ ...f, [k]: v });

  const save = async () => {
    const amount = parseMoney(f.amount);
    if (Number.isNaN(amount) || amount <= 0) return setErrs({ amount: "geçerli bir tutar girin" });
    setBusy(true);
    setErrs({});
    try {
      await api(`${scope}/recurring`, {
        method: "POST",
        body: {
          mode, cardId: f.cardId, amount, currency: "TRY", description: f.description, interval: f.interval, intervalCount: Number(f.count) || 1,
          startAt: f.start ? new Date(f.start).toISOString() : undefined, maxRuns: f.maxRuns ? Number(f.maxRuns) : undefined,
          maxRetries: Number(f.maxRetries), retryHours: Number(f.retryHours),
        },
      });
      onDone();
    } catch (e) {
      const fields = (e as { fields?: Record<string, string> }).fields;
      if (fields) setErrs(fields);
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open wide onClose={onClose} title={`Yeni tekrarlayan ödeme (${mode === "live" ? "canlı" : "test"})`} footer={<><Button variant="secondary" onClick={onClose}>Vazgeç</Button><Button loading={busy} disabled={!f.cardId} onClick={save}>Planı oluştur</Button></>}>
      {cards.data && cards.data.data.length === 0 ? (
        <Alert tone="info" title="Bu modda kayıtlı kart yok">Önce müşterinizin kartını kaydedin: ödeme isteğinde saveCard kullanın ya da <Link className="font-semibold underline" href={href("/links")}>kart kaydeden bir ödeme linki</Link> gönderin.</Alert>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Kart" className="sm:col-span-2" error={errs.cardId}>
            <Select value={f.cardId} onChange={(e) => set("cardId", e.target.value)}>
              <option value="">Seçin…</option>
              {cards.data?.data.map((c) => <option key={c.id} value={c.id}>{c.customerRef} — {cardLabel(c)} ({c.expMonth}/{c.expYear.slice(-2)})</option>)}
            </Select>
          </Field>
          <Field label="Tutar (₺)" error={errs.amount}><Input inputMode="decimal" value={f.amount} onChange={(e) => set("amount", e.target.value)} placeholder="149,90" /></Field>
          <Field label="Açıklama" error={errs.description}><Input value={f.description} onChange={(e) => set("description", e.target.value)} maxLength={255} placeholder="Aylık üyelik" /></Field>
          <Field label="Sıklık" error={errs.interval || errs.intervalCount}>
            <div className="flex gap-2">
              <Input type="number" min={1} max={365} className="w-20" value={f.count} onChange={(e) => set("count", e.target.value)} />
              <Select value={f.interval} onChange={(e) => set("interval", e.target.value)}><option value="day">günde bir</option><option value="week">haftada bir</option><option value="month">ayda bir</option><option value="year">yılda bir</option></Select>
            </div>
          </Field>
          <Field label="İlk tahsilat" hint="Boş = hemen (1 dakika içinde)" error={errs.startAt}><Input type="datetime-local" value={f.start} onChange={(e) => set("start", e.target.value)} /></Field>
          <Field label="Toplam tahsilat sayısı" hint="Boş = iptal edilene kadar" error={errs.maxRuns}><Input type="number" min={1} value={f.maxRuns} onChange={(e) => set("maxRuns", e.target.value)} /></Field>
          <Field label="Başarısızlıkta yeniden deneme" error={errs.maxRetries || errs.retryHours}>
            <div className="flex items-center gap-2 text-sm">
              <Input type="number" min={0} max={10} className="w-20" value={f.maxRetries} onChange={(e) => set("maxRetries", e.target.value)} /> kez,
              <Input type="number" min={1} max={168} className="w-20" value={f.retryHours} onChange={(e) => set("retryHours", e.target.value)} /> saat arayla
            </div>
          </Field>
        </div>
      )}
      <p className="mt-4 text-xs text-muted">Aylık planlarda tahsilat günü korunur (ör. 31&apos;inde başlayan plan kısa aylarda ayın son günü çekilir). Deneme hakkı bitince plan &quot;Gecikmede&quot; durumuna geçer ve webhook ile bildirilir.</p>
    </Modal>
  );
}

function RecurringModal({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const { scope } = useNav();
  const href = useHref();
  const toast = useToast();
  const { data, error, isLoading, mutate } = useApi<RecurringPlan>(`${scope}/recurring/${id}`);
  const [busy, setBusy] = useState<string | null>(null);

  const act = async (action: "pause" | "resume" | "cancel") => {
    if (action === "cancel" && !confirm("Plan kalıcı olarak iptal edilsin mi? Bu işlem geri alınamaz.")) return;
    setBusy(action);
    try {
      await api(`${scope}/recurring/${id}/${action}`, { method: "POST" });
      toast("ok", { pause: "Plan duraklatıldı", resume: "Plan sürdürüldü", cancel: "Plan iptal edildi" }[action]);
      await mutate();
      onChanged();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(null);
    }
  };

  const p = data;
  const open = p && (p.status === "active" || p.status === "paused" || p.status === "past_due");
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title={p?.description || "Tekrarlayan ödeme"}
      footer={
        <>
          {p?.status === "active" && <Button variant="secondary" loading={busy === "pause"} onClick={() => act("pause")}><Pause className="h-4 w-4" /> Duraklat</Button>}
          {(p?.status === "paused" || p?.status === "past_due") && <Button variant="secondary" loading={busy === "resume"} onClick={() => act("resume")}><Play className="h-4 w-4" /> {p.status === "past_due" ? "Şimdi yeniden dene" : "Sürdür"}</Button>}
          {open && <Button variant="secondary" loading={busy === "cancel"} onClick={() => act("cancel")}><XCircle className="h-4 w-4 text-err" /> İptal et</Button>}
          <Button onClick={onClose}>Kapat</Button>
        </>
      }
    >
      {isLoading && <Loading />}
      {error && <ErrorBox error={error} />}
      {p && (
        <div className="space-y-4">
          {p.status === "past_due" && <Alert tone="err" title="Tahsilat yapılamadı">{p.lastError || "Deneme hakkı doldu."} Kart geçersizse müşteriden yeni kart alıp planın kartını API ile güncelleyin (PATCH /v1/recurring/{"{id}"}), ardından yeniden deneyin.</Alert>}
          <KV
            items={[
              ["Durum", <Badge key="s" tone={STATUS[p.status][1]}>{STATUS[p.status][0]}</Badge>],
              ["Tutar", money(p.amount, p.currency)],
              ["Sıklık", everyText(p)],
              ["Kart", p.card ? `${cardLabel(p.card)} · ${p.customerRef}` : <span key="c" className="text-err">Kart silinmiş ({p.cardId})</span>],
              ["Tahsilat", `${p.runCount}${p.maxRuns ? ` / ${p.maxRuns}` : " (süresiz)"}`],
              ["Sonraki tahsilat", dt(p.nextRunAt)],
              ["Yeniden deneme", `${p.maxRetries} kez, ${p.retryHours} saat arayla`],
              ["Başlangıç", dt(p.startAt)],
              ["Kimlik", <span key="i" className="font-mono text-xs">{p.id}</span>],
            ]}
          />
          <div>
            <h3 className="mb-2 text-sm font-semibold">Denemeler</h3>
            {!p.runs || p.runs.length === 0 ? (
              <p className="text-sm text-muted">Henüz tahsilat denemesi yok.</p>
            ) : (
              <div className="overflow-hidden rounded-[4px] border border-line">
                <Table>
                  <thead><tr><Th>Tarih</Th><Th>Dönem</Th><Th>Sonuç</Th><Th>Tutar</Th><Th /></tr></thead>
                  <tbody>
                    {p.runs.map((r) => {
                      const [label, tone] = RUN_TR[r.status] ?? [r.status, "neutral"];
                      return (
                        <tr key={r.id}>
                          <Td className="whitespace-nowrap text-muted">{dt(r.createdAt)}</Td>
                          <Td>{r.cycle}. dönem{r.attempt > 1 ? ` · ${r.attempt}. deneme` : ""}</Td>
                          <Td><Badge tone={tone}>{label}</Badge>{r.error && <div className="mt-1 max-w-[260px] truncate text-xs text-muted" title={r.error}>{r.error}</div>}</Td>
                          <Td>{money(r.amount, p.currency)}</Td>
                          <Td className="text-right">{r.paymentId && <Link className="text-sm font-semibold text-brand" href={href(`/payments/${r.paymentId}`)}>İşlem →</Link>}</Td>
                        </tr>
                      );
                    })}
                  </tbody>
                </Table>
              </div>
            )}
          </div>
        </div>
      )}
    </Modal>
  );
}
