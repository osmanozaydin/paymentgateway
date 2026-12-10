"use client";
import { Check, CreditCard, FileText, Infinity as InfinityIcon, Package, Pencil, Plus, Receipt, Sparkles, Trash2 } from "lucide-react";
import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { ApiError, api, dt, money, num, parseMoney, useApi } from "@/lib/client";
import type { Agreement, BillingInvoice, BillingState, ListResp, Merchant, Plan, SubscribeResult, Subscription, SubscriptionChange, SubscriptionState } from "@/lib/types";
import { useHref, useNav } from "../shell";
import { Alert, Badge, Button, Card, Checkbox, EmptyState, ErrorBox, Field, Input, Loading, Modal, PageHeader, Pagination, Select, Switch, Table, Td, Textarea, Th, cn, errText, useToast } from "../ui";

// ---------------------------------------------------------------- Ortak

export const limitText = (l: number | null) => (l === null ? "Sınırsız işlem" : `Günde ${num(l)} işlem`);
export const priceText = (kurus: number) => (kurus === 0 ? "Ücretsiz" : money(kurus));

/** Sözleşme metni: "## " başlık, boş satır paragraf, "- " madde. */
export function AgreementBody({ text }: { text: string }) {
  const blocks = text.split(/\n\s*\n/);
  return (
    <div className="space-y-3 text-[13.5px] leading-relaxed text-ink/90">
      {blocks.map((b, i) => {
        const t = b.trim();
        if (t.startsWith("## ")) return <h3 key={i} className="pt-2 text-sm font-bold text-ink">{t.slice(3)}</h3>;
        const lines = t.split("\n");
        if (lines.every((l) => l.startsWith("- "))) {
          return <ul key={i} className="list-disc space-y-1 pl-5">{lines.map((l, j) => <li key={j}>{l.slice(2)}</li>)}</ul>;
        }
        return <div key={i} className="space-y-1.5">{lines.map((l, j) => <p key={j}>{l}</p>)}</div>;
      })}
    </div>
  );
}

function UsageBar({ used, limit }: { used: number; limit: number | null }) {
  if (limit === null) {
    return <div className="flex items-center gap-2 text-sm text-muted"><InfinityIcon className="h-4 w-4 text-ok" /> Bugün {num(used)} canlı işlem · sınır yok</div>;
  }
  const ratio = Math.min(1, used / limit);
  const tone = ratio >= 1 ? "bg-err" : ratio >= 0.8 ? "bg-warn" : "bg-brand";
  return (
    <div>
      <div className="mb-1.5 flex items-baseline justify-between text-sm">
        <span className="font-semibold">{num(used)} / {num(limit)} <span className="font-normal text-muted">canlı işlem (bugün)</span></span>
        <span className="text-xs text-muted">%{Math.round(ratio * 100)}</span>
      </div>
      <div className="h-2 rounded-full bg-surface2"><div className={cn("h-2 rounded-full transition-all", tone)} style={{ width: `${Math.max(ratio * 100, used > 0 ? 2 : 0)}%` }} /></div>
    </div>
  );
}

/** Genel bakış sayfası için paket ve günlük kullanım özeti. */
export function UsageCard() {
  const { scope } = useNav();
  const href = useHref();
  const { data } = useApi<SubscriptionState>(`${scope}/subscription`);
  if (!data) return null;
  const { plan, usage } = data;
  const full = usage.limit !== null && usage.used >= usage.limit;
  return (
    <Card className="mb-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="min-w-0">
          <div className="text-xs font-semibold uppercase tracking-wide text-muted">Abonelik paketi</div>
          <div className="mt-1 flex items-center gap-2 text-lg font-bold"><Package className="h-5 w-5 text-brand" /> {plan.name}<span className="text-sm font-medium text-muted">· {limitText(plan.dailyLimit)}</span></div>
        </div>
        <div className="w-full max-w-md flex-1"><UsageBar used={usage.used} limit={usage.limit} /></div>
        <Link href={href("/subscription")} className="text-sm font-semibold text-brand">{full || plan.dailyLimit !== null ? "Paketi yükselt →" : "Aboneliği yönet →"}</Link>
      </div>
      {full && (
        <div className="mt-4">
          <Alert tone="err" title="Günlük işlem sınırına ulaşıldı">Bugün yeni canlı ödeme alınamıyor. Sınır gece 00:00&apos;da sıfırlanır; hemen devam etmek için daha yüksek bir pakete geçin.</Alert>
        </div>
      )}
    </Card>
  );
}

// ---------------------------------------------------------------- Abonelik (üye işyeri + yönetici görünümü)

export function SubscriptionView() {
  const { scope, area } = useNav();
  const href = useHref();
  const toast = useToast();
  const admin = area === "admin";
  const { data, error, isLoading, mutate } = useApi<SubscriptionState>(`${scope}/subscription`);
  const catalog = useApi<ListResp<Plan>>(admin ? null : "/api/v1/catalog/plans");
  const adminPlans = useApi<ListResp<Plan>>(admin ? "/api/v1/admin/plans" : null);
  const me = useApi<{ merchant?: Merchant }>(admin ? null : "/api/v1/me");
  const [choice, setChoice] = useState<Plan | null>(null);
  const [viewing, setViewing] = useState<number | null>(null);
  const [assign, setAssign] = useState({ planCode: "", note: "" });
  const [busy, setBusy] = useState(false);
  const returned = useRef(false);

  // Ödeme sayfasından dönüş (?invoice=...): sonucu bildir, adresi temizle.
  useEffect(() => {
    if (returned.current || !data?.billing || typeof window === "undefined") return;
    const id = new URLSearchParams(window.location.search).get("invoice");
    if (!id) return;
    returned.current = true;
    const inv = data.billing.invoices.find((i) => i.id === id);
    if (inv?.status === "paid") toast("ok", "Ödemeniz alındı; aboneliğiniz güncellendi.");
    else if (!inv) toast("ok", "Kart bilgileriniz güncellendi.");
    else toast("err", "Ödeme tamamlanmadı. Tekrar deneyebilirsiniz.");
    window.history.replaceState(null, "", window.location.pathname);
  }, [data, toast]);

  if (isLoading) return <Loading />;
  if (error || !data) return <ErrorBox error={error} retry={() => mutate()} />;
  const { plan, usage, subscription } = data;
  const auto = !!data.billing?.autoCharge;

  const doAssign = async () => {
    if (!assign.planCode) return;
    setBusy(true);
    try {
      await api(`${scope}/subscription`, { method: "POST", body: assign });
      toast("ok", "Paket atandı");
      setAssign({ planCode: "", note: "" });
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      {!admin && <PageHeader title="Abonelik" desc="Paketiniz günlük canlı işlem sayınızı belirler. Test modu tüm paketlerde sınırsız ve ücretsizdir." />}
      <div className="grid gap-4 lg:grid-cols-[1.2fr_1fr]">
        <Card>
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <div className="text-xs font-semibold uppercase tracking-wide text-muted">Geçerli paket</div>
              <div className="mt-1 flex items-center gap-2 text-2xl font-bold tracking-tight">{plan.name}{!plan.active && <Badge>Özel paket</Badge>}</div>
              <div className="mt-1 text-sm text-muted">{limitText(plan.dailyLimit)} · {plan.priceMonthly === 0 ? "Ücretsiz" : `${money(subscription?.priceMonthly ?? plan.priceMonthly)} + KDV / ay`}</div>
            </div>
            {subscription ? (
              <div className="text-right text-xs text-muted">
                <div>Başlangıç: {dt(subscription.startedAt)}</div>
                {subscription.source === "merchant" && subscription.acceptedAt && <div>Sözleşme onayı: {dt(subscription.acceptedAt)} · {subscription.acceptedBy}</div>}
                {subscription.source === "admin" && <div>Yönetici tarafından atandı</div>}
              </div>
            ) : (
              <Badge tone="info">Varsayılan paket</Badge>
            )}
          </div>
          <div className="mt-5"><UsageBar used={usage.used} limit={usage.limit} /></div>
          <p className="mt-3 text-xs text-muted">
            Sayaç Türkiye saatiyle her gün 00:00&apos;da sıfırlanır (sonraki: {dt(usage.resetsAt)}). Canlı moddaki her ödeme isteği — onaylanan veya reddedilen — 1 işlem sayılır; iade, iptal, kapama ve sorgulama sayılmaz.
          </p>
        </Card>
        {admin ? (
          <Card>
            <h3 className="mb-3 text-sm font-bold">Paket ata</h3>
            <p className="mb-4 text-xs text-muted">Pasif (sitede görünmeyen) özel paketler de atanabilir. Bu işlem üye işyerinden sözleşme onayı almaz; ayrıca imzalanan sözleşmeyi notta belirtin.</p>
            <div className="space-y-3">
              <Field label="Paket">
                <Select value={assign.planCode} onChange={(e) => setAssign({ ...assign, planCode: e.target.value })}>
                  <option value="">Seçin…</option>
                  {adminPlans.data?.data.map((p) => <option key={p.code} value={p.code}>{p.name} — {limitText(p.dailyLimit)} · {priceText(p.priceMonthly)}{p.active ? "" : " (pasif)"}</option>)}
                </Select>
              </Field>
              <Field label="Not" hint="Örn. ıslak imzalı sözleşme no, indirim gerekçesi"><Input value={assign.note} onChange={(e) => setAssign({ ...assign, note: e.target.value })} maxLength={500} /></Field>
              <Button loading={busy} disabled={!assign.planCode} onClick={doAssign}>Paketi ata</Button>
            </div>
          </Card>
        ) : (
          <Card>
            <h3 className="mb-2 text-sm font-bold">Nasıl çalışır?</h3>
            <ul className="space-y-2 text-sm text-muted">
              {[
                ...(auto
                  ? [
                      "Ücretli pakete geçişte güvenli ödeme sayfasında (3D Secure) kartınızla ödersiniz; paket ödeme onaylanınca açılır.",
                      "Sonraki aylarda ücret (KDV dahil) kayıtlı kartınızdan otomatik tahsil edilir; kartınızı buradan değiştirebilirsiniz.",
                      "Üst pakete geçişte yalnızca kalan günlerin farkı alınır; alt pakete geçişte yeni ücret sonraki aydan başlar.",
                    ]
                  : ["Paket değişikliği anında geçerli olur; yeni sınır hemen uygulanır.", "Ücretli paketler aylık faturalanır; ücretlere KDV dahil değildir."]),
                "Sınıra ulaşıldığında o gün yeni canlı ödemeler reddedilir (HTTP 429, daily_limit_exceeded).",
                "Banka ve ödeme kuruluşu komisyonları abonelik ücretine dahil değildir; kendi sözleşmenize göre uygulanır.",
              ].map((t) => <li key={t} className="flex gap-2"><Check className="mt-0.5 h-4 w-4 shrink-0 text-ok" />{t}</li>)}
            </ul>
          </Card>
        )}
      </div>

      {auto && data.billing && <BillingPanel state={data.billing} subscription={subscription} plan={plan} admin={admin} />}

      {!admin && (
        <>
          <h2 className="mb-3 mt-8 text-base font-bold">Paketler</h2>
          {catalog.error && <ErrorBox error={catalog.error} />}
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-5">
            {catalog.data?.data.map((p) => {
              const current = p.code === plan.code;
              return (
                <div key={p.code} className={cn("relative flex flex-col rounded-2xl border bg-surface p-5", p.highlighted ? "border-brand shadow-lg shadow-brand/10" : "border-line", current && "ring-2 ring-ok/40")}>
                  {p.highlighted && <span className="absolute -top-2.5 left-5 inline-flex items-center gap-1 rounded-full bg-brand px-2.5 py-0.5 text-[11px] font-bold text-white"><Sparkles className="h-3 w-3" /> Önerilen</span>}
                  <div className="text-sm font-bold">{p.name}</div>
                  <div className="mt-2 whitespace-nowrap text-2xl font-extrabold tracking-tight">{p.priceMonthly === 0 ? "0 ₺" : money(p.priceMonthly).replace(",00", "")}</div>
                  <div className="text-xs text-muted">{p.priceMonthly === 0 ? "süresiz ücretsiz" : "aylık + KDV"}</div>
                  <div className="mt-3 flex items-center gap-1.5 text-sm font-semibold text-brand">{p.dailyLimit === null && <InfinityIcon className="h-4 w-4" />}{limitText(p.dailyLimit)}</div>
                  {p.description && <p className="mt-2 text-xs text-muted">{p.description}</p>}
                  {p.features.length > 0 && <ul className="mt-3 space-y-1.5 text-xs">{p.features.map((f) => <li key={f} className="flex gap-1.5"><Check className="h-3.5 w-3.5 shrink-0 text-ok" />{f}</li>)}</ul>}
                  <div className="mt-auto pt-4">
                    {current ? <Button variant="secondary" className="w-full" disabled><Check className="h-4 w-4" /> Geçerli paket</Button> : <Button variant={p.highlighted ? "primary" : "secondary"} className="w-full" onClick={() => setChoice(p)}>Bu pakete geç</Button>}
                  </div>
                </div>
              );
            })}
          </div>
        </>
      )}

      <h2 className="mb-3 mt-8 text-base font-bold">Paket geçmişi ve sözleşme onayları</h2>
      <Card pad={false} className="overflow-hidden">
        {data.changes.length === 0 ? (
          <EmptyState icon={<FileText className="h-6 w-6" />} title="Henüz paket değişikliği yok" desc="Varsayılan paketi kullanıyorsunuz. Paket değiştirdiğinizde onayladığınız sözleşme burada saklanır." />
        ) : (
          <Table>
            <thead><tr><Th>Tarih</Th><Th>Paket</Th><Th>Ücret</Th><Th>Sınır</Th><Th>İşlem</Th><Th>Kullanıcı / IP</Th><Th /></tr></thead>
            <tbody>
              {data.changes.map((c) => (
                <tr key={c.id}>
                  <Td className="whitespace-nowrap text-muted">{dt(c.createdAt)}</Td>
                  <Td className="font-semibold">{c.planName}</Td>
                  <Td>{c.priceMonthly === 0 ? "Ücretsiz" : `${money(c.priceMonthly)} + KDV`}</Td>
                  <Td className="text-muted">{limitText(c.dailyLimit)}</Td>
                  <Td>{c.source === "merchant" ? <Badge tone="ok">Sözleşme onayı</Badge> : c.source === "system" ? <Badge tone="warn">Ödenmediği için düşürüldü</Badge> : <Badge tone="info">Yönetici ataması</Badge>}{c.note && <div className="mt-1 max-w-[220px] truncate text-xs text-muted" title={c.note}>{c.note}</div>}</Td>
                  <Td className="text-xs text-muted"><div>{c.actor || "—"}</div><div>{c.actorIp}</div></Td>
                  <Td className="text-right">{c.source === "merchant" && <Button variant="ghost" size="sm" onClick={() => setViewing(c.id)}><FileText className="h-4 w-4" /> Sözleşme</Button>}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>

      {choice && <ChangePlanModal plan={choice} current={plan} subscription={subscription} billing={data.billing} merchant={me.data?.merchant} settingsHref={href("/settings")} onClose={() => setChoice(null)} onDone={async () => { setChoice(null); await mutate(); }} />}
      {viewing !== null && <SignedAgreementModal id={viewing} onClose={() => setViewing(null)} />}
    </div>
  );
}

const KIND_TR: Record<BillingInvoice["kind"], string> = { new: "Abonelik başlangıcı", upgrade: "Paket farkı", renewal: "Aylık yenileme", card_update: "Kart doğrulama" };
const INV_STATUS: Record<BillingInvoice["status"], [string, "warn" | "ok" | "err" | "neutral"]> = {
  open: ["Ödeme bekliyor", "warn"], paid: ["Ödendi", "ok"], failed: ["Tahsil edilemedi", "err"], void: ["Geçersiz", "neutral"],
};

/** Otomatik tahsilat: kayıtlı kart, sonraki tahsilat, gecikme uyarısı ve tahsilat geçmişi. */
function BillingPanel({ state, subscription, plan, admin }: { state: BillingState; subscription: Subscription | null; plan: Plan; admin: boolean }) {
  const toast = useToast();
  const [busy, setBusy] = useState<string | null>(null);
  const go = async (key: string, path: string) => {
    setBusy(key);
    try {
      const r = await api<{ checkoutUrl: string }>(path, { method: "POST" });
      window.location.href = r.checkoutUrl;
    } catch (e) {
      toast("err", errText(e));
      setBusy(null);
    }
  };
  const due = state.invoices.find((i) => i.kind === "renewal" && (i.status === "failed" || i.status === "open"));
  const price = subscription?.priceMonthly ?? plan.priceMonthly;
  const gross = Math.round(price * (1 + state.vatRate / 100));
  return (
    <div className="mt-4 space-y-4">
      {subscription?.status === "past_due" && (
        <Alert tone="err" title="Abonelik ücreti tahsil edilemedi">
          {due?.lastError ? `Son deneme: ${due.lastError}. ` : ""}Tahsilat 24 saat arayla yeniden denenir. {subscription.pastDueSince && <>Ödeme {dt(new Date(new Date(subscription.pastDueSince).getTime() + 15 * 864e5).toISOString())} tarihine kadar yapılmazsa hesabınız ücretsiz pakete geçirilir.</>}
          {!admin && due && <div className="mt-3"><Button size="sm" loading={busy === "due"} onClick={() => go("due", `/api/v1/me/subscription/invoices/${due.id}/pay`)}>{money(due.total)} şimdi öde</Button></div>}
        </Alert>
      )}
      <div className="grid gap-4 lg:grid-cols-[1fr_2fr]">
        <Card>
          <h3 className="mb-3 flex items-center gap-2 text-sm font-bold"><CreditCard className="h-4 w-4 text-brand" /> Ödeme yöntemi</h3>
          {state.card ? (
            <div className="rounded-xl border border-line bg-surface2 p-3">
              <div className="font-semibold capitalize">{state.card.brand || "Kart"} •••• {state.card.last4}</div>
              <div className="text-xs text-muted">Son kullanma {state.card.expMonth}/{state.card.expYear.slice(-2)}</div>
            </div>
          ) : (
            <p className="text-sm text-muted">Kayıtlı kart yok. Ücretli pakete geçtiğinizde ödeme yaptığınız kart kaydedilir.</p>
          )}
          {subscription?.currentPeriodEnd && price > 0 && (
            <div className="mt-3 text-sm">
              <div className="text-xs text-muted">Sonraki tahsilat</div>
              <div className="font-semibold">{dt(subscription.currentPeriodEnd)} · {money(gross)} <span className="text-xs font-normal text-muted">(KDV dahil)</span></div>
            </div>
          )}
          {!admin && state.card && (
            <Button variant="secondary" size="sm" className="mt-4" loading={busy === "card"} onClick={() => go("card", "/api/v1/me/subscription/card")}>Kartı değiştir</Button>
          )}
          {!admin && state.card && <p className="mt-2 text-xs text-muted">Yeni kartı doğrulamak için 1,00 TL çekilir ve hemen iade edilir.</p>}
        </Card>
        <Card pad={false} className="overflow-hidden">
          <div className="border-b border-line px-5 py-3 text-sm font-bold"><Receipt className="mr-1.5 inline h-4 w-4 text-brand" />Tahsilatlar</div>
          {state.invoices.length === 0 ? (
            <div className="px-5 py-6 text-sm text-muted">Henüz tahsilat yok.</div>
          ) : (
            <Table>
              <thead><tr><Th>Tarih</Th><Th>Açıklama</Th><Th>Dönem</Th><Th>Tutar</Th><Th>Durum</Th><Th /></tr></thead>
              <tbody>
                {state.invoices.map((i) => {
                  const [label, tone] = INV_STATUS[i.status];
                  return (
                    <tr key={i.id}>
                      <Td className="whitespace-nowrap text-muted">{dt(i.paidAt ?? i.createdAt)}</Td>
                      <Td><div className="font-semibold">{i.planName}</div><div className="text-xs text-muted">{KIND_TR[i.kind]}</div></Td>
                      <Td className="whitespace-nowrap text-xs text-muted">{i.periodStart ? `${dt(i.periodStart).split(" ")[0]} – ${dt(i.periodEnd).split(" ")[0]}` : "—"}</Td>
                      <Td className="whitespace-nowrap"><div className="font-semibold">{money(i.total)}</div><div className="text-xs text-muted">{money(i.subtotal)} + %{i.vatRate} KDV</div></Td>
                      <Td><Badge tone={tone}>{label}</Badge>{i.lastError && i.status !== "paid" && <div className="mt-1 max-w-[200px] truncate text-xs text-muted" title={i.lastError}>{i.lastError}</div>}</Td>
                      <Td className="text-right">{!admin && (i.status === "open" || i.status === "failed") && <Button size="sm" variant="secondary" loading={busy === i.id} onClick={() => go(i.id, `/api/v1/me/subscription/invoices/${i.id}/pay`)}>Öde</Button>}</Td>
                    </tr>
                  );
                })}
              </tbody>
            </Table>
          )}
          <p className="border-t border-line px-5 py-2.5 text-xs text-muted">Bu liste ödeme kayıtlarınızdır; resmi faturanız firma bilgilerinizle ayrıca düzenlenir.</p>
        </Card>
      </div>
    </div>
  );
}

function ChangePlanModal({ plan, current, subscription, billing, merchant, settingsHref, onClose, onDone }: { plan: Plan; current: Plan; subscription: Subscription | null; billing?: BillingState; merchant?: Merchant; settingsHref: string; onClose: () => void; onDone: () => void }) {
  const { scope } = useNav();
  const toast = useToast();
  const ag = useApi<Agreement>(`${scope}/subscription/agreement?plan=${encodeURIComponent(plan.code)}`);
  const [accepted, setAccepted] = useState(false);
  const [busy, setBusy] = useState(false);
  const paid = plan.priceMonthly > 0;
  const missing = paid && merchant ? [!merchant.legalName && "ticari unvan", !merchant.taxOffice && "vergi dairesi", !merchant.taxNumber && "vergi numarası"].filter(Boolean) : [];
  const downgrade = (plan.dailyLimit ?? Infinity) < (current.dailyLimit ?? Infinity);
  const auto = !!billing?.autoCharge;
  const vatRate = billing?.vatRate ?? 20;
  const periodEnd = subscription?.currentPeriodEnd ?? null;
  const activePaid = !!subscription && subscription.priceMonthly > 0 && subscription.status === "active" && !!periodEnd && new Date(periodEnd) > new Date();
  const needsPayment = auto && paid && (!activePaid || plan.priceMonthly > (subscription?.priceMonthly ?? 0));
  let chargeNote: string | null = null;
  if (auto && paid) {
    if (!activePaid) chargeNote = `Onayladığınızda ${money(Math.round(plan.priceMonthly * (1 + vatRate / 100)))} (KDV dahil) ödemek için güvenli ödeme sayfasına yönlendirilirsiniz. Paket ödeme onaylanınca açılır; kartınız sonraki aylık tahsilatlar için şifreli olarak saklanır.`;
    else if (needsPayment) chargeNote = `Dönemin kalan günleri için paket farkı (KDV dahil) ${billing?.card ? "kayıtlı kartınızdan hemen tahsil edilir" : "ödeme sayfasında alınır"}. Dönem bitişi (${dt(periodEnd)}) değişmez.`;
    else chargeNote = `Ödeme alınmaz. Yeni sınır hemen, yeni ücret ${dt(periodEnd)} tarihindeki yenilemeden itibaren uygulanır.`;
  } else if (auto && !paid && activePaid) {
    chargeNote = "Ücretli aboneliğiniz sona erer ve sonraki aylar için tahsilat yapılmaz. İçinde bulunulan dönem için iade yapılmaz.";
  }

  const submit = async () => {
    if (!ag.data) return;
    setBusy(true);
    try {
      const r = await api<SubscribeResult>(`${scope}/subscription`, { method: "POST", body: { planCode: plan.code, acceptAgreement: accepted, agreementVersion: ag.data.version } });
      if (r.status === "payment_required" && r.checkoutUrl) {
        if (r.message) toast("err", r.message);
        window.location.href = r.checkoutUrl;
        return;
      }
      toast("ok", r.invoice ? `${plan.name} paketine geçildi; ${money(r.invoice.total)} kayıtlı kartınızdan tahsil edildi` : `${plan.name} paketine geçildi`);
      onDone();
      setBusy(false);
    } catch (e) {
      toast("err", e instanceof ApiError && e.status === 403 ? "Paket değişikliğini yalnızca hesap sahibi yapabilir" : errText(e));
      setBusy(false);
    }
  };

  return (
    <Modal open wide onClose={onClose} title={`${plan.name} paketine geçiş`} footer={<><Button variant="secondary" onClick={onClose}>Vazgeç</Button><Button loading={busy} disabled={!accepted || !ag.data || missing.length > 0} onClick={submit}>{needsPayment && !(activePaid && billing?.card) ? "Onayla ve ödemeye geç" : "Onayla ve paketi değiştir"}</Button></>}>
      <div className="space-y-4">
        <div className="grid gap-3 rounded-xl border border-line bg-surface2 p-4 text-sm sm:grid-cols-3">
          <div><div className="text-xs text-muted">Yeni paket</div><div className="font-bold">{plan.name}</div></div>
          <div><div className="text-xs text-muted">Günlük sınır</div><div className="font-bold">{limitText(plan.dailyLimit)}</div></div>
          <div><div className="text-xs text-muted">Aylık ücret</div><div className="font-bold">{paid ? `${money(plan.priceMonthly)} + KDV` : "Ücretsiz"}</div>{paid && auto && <div className="text-xs text-muted">KDV dahil {money(Math.round(plan.priceMonthly * (1 + vatRate / 100)))}</div>}</div>
        </div>
        {chargeNote && <Alert tone="info" title="Ödeme">{chargeNote}</Alert>}
        {downgrade && <Alert tone="warn" title="Daha düşük sınırlı pakete geçiyorsunuz">Yeni sınır hemen uygulanır. Bugün sınırı aştıysanız yeni canlı ödemeler gece 00:00&apos;a kadar reddedilir.</Alert>}
        {missing.length > 0 && (
          <Alert tone="err" title="Fatura bilgileri eksik">
            Ücretli paket için {missing.join(", ")} gereklidir. <Link href={settingsHref} className="font-semibold underline">Firma Ayarları</Link>&apos;ndan tamamlayın.
          </Alert>
        )}
        <div>
          <div className="mb-2 text-xs font-semibold uppercase tracking-wide text-muted">{ag.data?.title ?? "Abonelik Sözleşmesi"}</div>
          <div className="scroll-thin max-h-[42vh] overflow-y-auto rounded-xl border border-line bg-surface p-4">
            {ag.isLoading && <Loading />}
            {ag.error && <ErrorBox error={ag.error} />}
            {ag.data && <AgreementBody text={ag.data.text} />}
          </div>
        </div>
        <Checkbox checked={accepted} onChange={setAccepted} label={<span><b>Abonelik Sözleşmesi</b>&apos;ni okudum, anladım ve firmam adına kabul ediyorum.</span>} />
        <p className="text-xs text-muted">Onayınız; tarih-saat, kullanıcı, IP adresi ve onaylanan metnin kendisiyle birlikte kayıt altına alınır. Onaylanan metne daha sonra bu sayfadaki geçmişten ulaşabilirsiniz.</p>
      </div>
    </Modal>
  );
}

function SignedAgreementModal({ id, onClose }: { id: number; onClose: () => void }) {
  const { scope } = useNav();
  const { data, error, isLoading } = useApi<SubscriptionChange>(`${scope}/subscription/changes/${id}`);
  return (
    <Modal open wide onClose={onClose} title="Onaylanan sözleşme" footer={<Button onClick={onClose}>Kapat</Button>}>
      {isLoading && <Loading />}
      {error && <ErrorBox error={error} />}
      {data && (
        <div className="space-y-4">
          <div className="grid gap-2 rounded-xl border border-line bg-surface2 p-3 text-xs text-muted sm:grid-cols-2">
            <div>Onay: <b className="text-ink">{dt(data.createdAt, true)}</b></div>
            <div>Kullanıcı: <b className="text-ink">{data.actor}</b> · {data.actorIp}</div>
            <div>Sürüm: {data.agreementVersion}</div>
            <div className="truncate" title={data.agreementHash}>SHA-256: {data.agreementHash}</div>
          </div>
          <div className="rounded-xl border border-line p-4">{data.agreementText ? <AgreementBody text={data.agreementText} /> : <span className="text-sm text-muted">Metin yok</span>}</div>
        </div>
      )}
    </Modal>
  );
}

// ---------------------------------------------------------------- Yönetici: abonelik tahsilatları

export function AdminInvoicesView() {
  const { prefix } = useNav();
  const [status, setStatus] = useState("");
  const [offset, setOffset] = useState(0);
  const { data, error, isLoading, mutate } = useApi<ListResp<BillingInvoice> & { total: number; autoCharge: boolean }>(`/api/v1/admin/billing/invoices?limit=50&offset=${offset}${status ? `&status=${status}` : ""}`);
  return (
    <div>
      <PageHeader title="Abonelik Tahsilatları" desc="Üye işyerlerinden alınan abonelik ücretleri: ilk ödemeler, paket farkları ve aylık yenilemeler. Tahsil edilemeyenler 24 saatte bir yeniden denenir; 15 gün içinde ödenmezse üye işyeri ücretsiz pakete geçer." />
      {data && !data.autoCharge && (
        <div className="mb-4">
          <Alert tone="warn" title="Otomatik tahsilat kapalı">
            Sunucuda BILLING_MERCHANT_ID tanımlı değil. Etkinleştirmek için platformun kendi üye işyeri kaydını oluşturup canlı sanal POS&apos;unu tanımlayın, ardından bu kaydın kimliğini /opt/pgw/.env dosyasına BILLING_MERCHANT_ID olarak yazıp API&apos;yi yeniden başlatın. O zamana kadar paket değişiklikleri ödemesiz uygulanır.
          </Alert>
        </div>
      )}
      <div className="mb-4 flex flex-wrap gap-2">
        {[["", "Tümü"], ["paid", "Ödendi"], ["failed", "Tahsil edilemedi"], ["open", "Ödeme bekliyor"], ["void", "Geçersiz"]].map(([v, l]) => (
          <Button key={v} size="sm" variant={status === v ? "primary" : "secondary"} onClick={() => { setStatus(v); setOffset(0); }}>{l}</Button>
        ))}
      </div>
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && <EmptyState icon={<Receipt className="h-6 w-6" />} title="Tahsilat kaydı yok" />}
        {data && data.data.length > 0 && (
          <Table>
            <thead><tr><Th>Tarih</Th><Th>Üye işyeri</Th><Th>Paket</Th><Th>Tutar (KDV dahil)</Th><Th>Durum</Th></tr></thead>
            <tbody>
              {data.data.map((i) => {
                const [label, tone] = INV_STATUS[i.status];
                return (
                  <tr key={i.id} className="hover:bg-surface2">
                    <Td className="whitespace-nowrap text-muted">{dt(i.paidAt ?? i.createdAt)}</Td>
                    <Td><Link className="font-semibold hover:text-brand" href={`${prefix}/merchants/${i.merchantId}/subscription`}>{i.merchantName}</Link><div className="font-mono text-xs text-muted">{i.id}</div></Td>
                    <Td>{i.planName}<div className="text-xs text-muted">{KIND_TR[i.kind]}</div></Td>
                    <Td className="font-semibold">{money(i.total)}</Td>
                    <Td><Badge tone={tone}>{label}</Badge>{i.lastError && i.status !== "paid" && <div className="mt-1 max-w-[240px] truncate text-xs text-muted" title={i.lastError}>{i.lastError}</div>}</Td>
                  </tr>
                );
              })}
            </tbody>
          </Table>
        )}
      </Card>
      {data && <div className="mt-3"><Pagination total={data.total} limit={50} offset={offset} onChange={setOffset} /></div>}
    </div>
  );
}

// ---------------------------------------------------------------- Yönetici: paket yönetimi

type PlanForm = { code: string; name: string; description: string; price: string; unlimited: boolean; limit: string; features: string; highlighted: boolean; active: boolean; isDefault: boolean; sortOrder: string };
const emptyForm: PlanForm = { code: "", name: "", description: "", price: "", unlimited: false, limit: "", features: "", highlighted: false, active: true, isDefault: false, sortOrder: "100" };

function toForm(p: Plan): PlanForm {
  return {
    code: p.code, name: p.name, description: p.description, price: (p.priceMonthly / 100).toLocaleString("tr-TR", { minimumFractionDigits: 2 }).replace(/\./g, ""),
    unlimited: p.dailyLimit === null, limit: p.dailyLimit === null ? "" : String(p.dailyLimit), features: p.features.join("\n"),
    highlighted: p.highlighted, active: p.active, isDefault: p.isDefault, sortOrder: String(p.sortOrder),
  };
}

export function PlansAdminView() {
  const toast = useToast();
  const { data, error, isLoading, mutate } = useApi<ListResp<Plan> & { agreementVersion: string }>("/api/v1/admin/plans");
  const [editing, setEditing] = useState<{ code: string | null; f: PlanForm } | null>(null);
  const [errs, setErrs] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  const save = async () => {
    if (!editing) return;
    const f = editing.f;
    const price = f.price.trim() === "" ? 0 : parseMoney(f.price);
    const local: Record<string, string> = {};
    if (Number.isNaN(price) || price < 0) local.priceMonthly = "geçerli bir tutar girin (ör. 1500 veya 1.500,00)";
    const limit = f.unlimited ? null : Number(f.limit);
    if (limit !== null && (!Number.isInteger(limit) || limit < 1)) local.dailyLimit = "pozitif tam sayı girin ya da sınırsız seçin";
    if (Object.keys(local).length) {
      setErrs(local);
      return;
    }
    const body = {
      code: f.code, name: f.name, description: f.description, priceMonthly: price, dailyLimit: limit,
      features: f.features.split("\n").map((s) => s.trim()).filter(Boolean), highlighted: f.highlighted, active: f.active, isDefault: f.isDefault, sortOrder: Number(f.sortOrder) || 0,
    };
    setBusy(true);
    setErrs({});
    try {
      if (editing.code) await api(`/api/v1/admin/plans/${editing.code}`, { method: "PUT", body });
      else await api("/api/v1/admin/plans", { method: "POST", body });
      toast("ok", "Paket kaydedildi");
      setEditing(null);
      await mutate();
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setErrs(e.fields);
      toast("err", e instanceof ApiError && e.status === 403 ? "Paketleri yalnızca yönetici rolü düzenleyebilir" : errText(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = async (p: Plan) => {
    if (!confirm(`"${p.name}" paketi silinsin mi?`)) return;
    try {
      await api(`/api/v1/admin/plans/${p.code}`, { method: "DELETE" });
      toast("ok", "Paket silindi");
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };

  const set = (k: keyof PlanForm, v: string | boolean) => editing && setEditing({ ...editing, f: { ...editing.f, [k]: v } });

  return (
    <div>
      <PageHeader
        title="Abonelik Paketleri"
        desc="Paketlerin fiyatını ve günlük canlı işlem sınırını belirleyin. Aktif paketler sitede ve müşteri panelinde listelenir; pasif paketleri yalnızca siz üye işyerine atayabilirsiniz."
        actions={<Button onClick={() => { setErrs({}); setEditing({ code: null, f: emptyForm }); }}><Plus className="h-4 w-4" /> Yeni paket</Button>}
      />
      <div className="mb-4">
        <Alert tone="info" title="Fiyat ve sınır değişiklikleri">
          Değişiklik mevcut abonelere hemen yansır. Sözleşme gereği, aboneler aleyhine fiyat/sınır değişikliklerini en az 30 gün önceden bildirmeniz gerekir. Sözleşme sürümü: {data?.agreementVersion ?? "…"}
        </Alert>
      </div>
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && <EmptyState icon={<Package className="h-6 w-6" />} title="Paket yok" />}
        {data && data.data.length > 0 && (
          <Table>
            <thead><tr><Th>Sıra</Th><Th>Paket</Th><Th>Aylık ücret</Th><Th>Günlük sınır</Th><Th>Abone</Th><Th>Durum</Th><Th /></tr></thead>
            <tbody>
              {data.data.map((p) => (
                <tr key={p.code} className="hover:bg-surface2">
                  <Td className="text-muted">{p.sortOrder}</Td>
                  <Td><div className="font-semibold">{p.name}</div><div className="font-mono text-xs text-muted">{p.code}</div></Td>
                  <Td className="font-semibold">{p.priceMonthly === 0 ? "Ücretsiz" : <>{money(p.priceMonthly)} <span className="text-xs font-normal text-muted">+ KDV</span></>}</Td>
                  <Td>{p.dailyLimit === null ? <span className="inline-flex items-center gap-1 font-semibold text-ok"><InfinityIcon className="h-4 w-4" /> Sınırsız</span> : num(p.dailyLimit)}</Td>
                  <Td>{num(p.subscribers ?? 0)}</Td>
                  <Td><div className="flex flex-wrap gap-1">{p.active ? <Badge tone="ok">Aktif</Badge> : <Badge>Pasif</Badge>}{p.isDefault && <Badge tone="brand">Varsayılan</Badge>}{p.highlighted && <Badge tone="info">Önerilen</Badge>}</div></Td>
                  <Td className="whitespace-nowrap text-right">
                    <Button variant="ghost" size="sm" onClick={() => { setErrs({}); setEditing({ code: p.code, f: toForm(p) }); }}><Pencil className="h-4 w-4" /></Button>
                    {!p.isDefault && <Button variant="ghost" size="sm" onClick={() => remove(p)}><Trash2 className="h-4 w-4 text-err" /></Button>}
                  </Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      <p className="mt-3 text-xs text-muted">Aboneliği olmayan üye işyerleri varsayılan paketten yararlanır ve orada sayılır. Abonesi olan paket silinemez; pasif yaparak yeni aboneliklere kapatabilirsiniz.</p>

      {editing && (
        <Modal open wide onClose={() => setEditing(null)} title={editing.code ? `Paketi düzenle: ${editing.f.name}` : "Yeni paket"} footer={<><Button variant="secondary" onClick={() => setEditing(null)}>Vazgeç</Button><Button loading={busy} onClick={save}>Kaydet</Button></>}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Kod" hint={editing.code ? "Kod değiştirilemez" : "Küçük harf, rakam, - ve _ (ör. kurumsal-plus)"} error={errs.code}><Input value={editing.f.code} disabled={!!editing.code} onChange={(e) => set("code", e.target.value)} /></Field>
            <Field label="Paket adı" error={errs.name}><Input value={editing.f.name} onChange={(e) => set("name", e.target.value)} maxLength={60} /></Field>
            <Field label="Aylık ücret (TL, KDV hariç)" hint="0 veya boş = ücretsiz" error={errs.priceMonthly}><Input inputMode="decimal" value={editing.f.price} onChange={(e) => set("price", e.target.value)} placeholder="1500" /></Field>
            <Field label="Günlük canlı işlem sınırı" error={errs.dailyLimit}>
              <div className="flex items-center gap-3">
                <Input type="number" min={1} value={editing.f.limit} disabled={editing.f.unlimited} onChange={(e) => set("limit", e.target.value)} placeholder={editing.f.unlimited ? "Sınırsız" : "ör. 1000"} />
                <Checkbox checked={editing.f.unlimited} onChange={(v) => set("unlimited", v)} label="Sınırsız" />
              </div>
            </Field>
            <Field label="Açıklama" className="sm:col-span-2" error={errs.description}><Input value={editing.f.description} onChange={(e) => set("description", e.target.value)} maxLength={300} placeholder="Kime uygun olduğunu tek cümleyle anlatın" /></Field>
            <Field label="Özellikler (her satıra bir)" className="sm:col-span-2" hint="Sitede ve panelde paket kartında listelenir; en fazla 12" error={errs.features}><Textarea value={editing.f.features} onChange={(e) => set("features", e.target.value)} rows={4} /></Field>
            <Field label="Sıra" hint="Küçük olan önce gösterilir" error={errs.sortOrder}><Input type="number" min={0} value={editing.f.sortOrder} onChange={(e) => set("sortOrder", e.target.value)} /></Field>
            <div className="space-y-3 pt-5">
              <Switch checked={editing.f.active} onChange={(v) => set("active", v)} label="Aktif (sitede görünür, seçilebilir)" />
              <Switch checked={editing.f.highlighted} onChange={(v) => set("highlighted", v)} label="Önerilen olarak vurgula" />
              <Switch checked={editing.f.isDefault} onChange={(v) => set("isDefault", v)} label="Varsayılan paket (yeni üye işyerleri)" />
            </div>
          </div>
          {errs.isDefault && <div className="mt-3"><Alert tone="err">{errs.isDefault}</Alert></div>}
        </Modal>
      )}
    </div>
  );
}
