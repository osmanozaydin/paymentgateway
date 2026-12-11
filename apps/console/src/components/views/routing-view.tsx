"use client";
import { ArrowDown, ArrowUp, GitBranch, Play, Plus, Trash2, Wand2 } from "lucide-react";
import { useMemo, useState } from "react";
import { ApiError, api, money, useApi } from "@/lib/client";
import type { Account, ListResp, ProviderDef } from "@/lib/types";
import { useNav } from "../shell";
import { Alert, Badge, Button, Card, ChipSelect, EmptyState, ErrorBox, Field, Input, Loading, Modal, PageHeader, Select, Switch, errText, useToast } from "../ui";

interface Step {
  type: "issuer_bank" | "account" | "priority" | "lowest_cost" | "weighted" | "success_rate";
  accountId?: string;
  accountIds?: string[];
}
interface Cond {
  issuers?: string[];
  cardTypes?: string[];
  origins?: string[];
  brands?: string[];
  currencies?: string[];
  minAmount?: number;
  maxAmount?: number;
  minInstallment?: number;
  maxInstallment?: number;
}
interface Rule {
  id: string;
  name: string;
  priority: number;
  active: boolean;
  conditions: Cond;
  steps: Step[];
  failover: { enabled: boolean; maxAttempts: number; retryDeclines?: boolean };
}

const STEP_LABELS: Record<Step["type"], string> = {
  issuer_bank: "Kartın kendi bankasının POS'u",
  account: "Belirli bir hesap",
  priority: "Öncelik sırasına göre",
  lowest_cost: "En düşük komisyon",
  weighted: "Ağırlıklı dağıtım (yük dengeleme)",
  success_rate: "En yüksek başarı oranı (son 24 saat)",
};
const EXTRA_ISSUERS: Record<string, string> = { hsbc: "HSBC", odeabank: "Odeabank", fibabanka: "Fibabanka", alternatifbank: "Alternatif Bank", burgan: "Burgan Bank", icbc: "ICBC Turkey", citibank: "Citibank", denizbank: "DenizBank", qnb: "QNB", vakifbank: "VakıfBank", yapikredi: "Yapı Kredi" };
const CARD_TYPES = [
  { value: "credit", label: "Kredi kartı" },
  { value: "debit", label: "Banka kartı" },
  { value: "prepaid", label: "Ön ödemeli" },
];
const ORIGINS = [
  { value: "domestic", label: "Yurt içi" },
  { value: "foreign", label: "Yurt dışı" },
];
const BRANDS = ["visa", "mastercard", "troy", "amex", "maestro"].map((b) => ({ value: b, label: b.toUpperCase() }));

export function RoutingView() {
  const { scope } = useNav();
  const toast = useToast();
  const rules = useApi<ListResp<Rule>>(`${scope}/routing/rules`);
  const accounts = useApi<ListResp<Account>>(`${scope}/accounts`);
  const providers = useApi<ListResp<ProviderDef>>("/api/v1/providers");
  const [edit, setEdit] = useState<Rule | "new" | null>(null);
  const [preset, setPreset] = useState<Partial<Rule> | null>(null);

  const accs = accounts.data?.data ?? [];
  const issuerOptions = useMemo(() => {
    const m: Record<string, string> = { ...EXTRA_ISSUERS };
    providers.data?.data.forEach((p) => p.issuerKey && (m[p.issuerKey] = p.name.replace(/ \(NestPay\)/, "")));
    return Object.entries(m).sort((a, b) => a[1].localeCompare(b[1], "tr")).map(([value, label]) => ({ value, label }));
  }, [providers.data]);

  const toggle = async (r: Rule, active: boolean) => {
    try {
      await api(`${scope}/routing/rules/${r.id}`, { method: "PUT", body: { ...r, active } });
      await rules.mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };
  const remove = async (r: Rule) => {
    if (!confirm(`"${r.name}" kuralı silinsin mi?`)) return;
    try {
      await api(`${scope}/routing/rules/${r.id}`, { method: "DELETE" });
      await rules.mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };

  const templates: { title: string; desc: string; rule: Partial<Rule> }[] = [
    {
      title: "Kartı kendi bankasına gönder",
      desc: "Kartı çıkaran bankanın POS'u varsa oraya, yoksa en düşük komisyonlu POS'a.",
      rule: { name: "Kendi bankası, yoksa en ucuz", priority: 10, steps: [{ type: "issuer_bank" }, { type: "lowest_cost" }], failover: { enabled: true, maxAttempts: 3 } },
    },
    {
      title: "Her zaman en ucuz komisyon",
      desc: "Tüm ödemeleri komisyonu en düşük POS'a yönlendirir; hata olursa sıradakine geçer.",
      rule: { name: "En düşük komisyon", priority: 50, steps: [{ type: "lowest_cost" }], failover: { enabled: true, maxAttempts: 3 } },
    },
    {
      title: "Onay oranına göre",
      desc: "Son 24 saatte en çok onay alan POS önce denenir; az işlem görmüş POS'lar ortalamaya göre değerlendirilir.",
      rule: { name: "En yüksek başarı oranı", priority: 40, steps: [{ type: "success_rate" }], failover: { enabled: true, maxAttempts: 3 } },
    },
    {
      title: "Yük dengeleme",
      desc: "Ödemeleri POS ağırlıklarına göre dağıtır (ör. %70 / %30).",
      rule: { name: "Yük dengeleme", priority: 60, steps: [{ type: "weighted" }], failover: { enabled: true, maxAttempts: 2 } },
    },
    {
      title: "Yabancı kartlar için ayrı POS",
      desc: "Yurt dışı kartları belirlediğiniz POS'a gönderir.",
      rule: { name: "Yabancı kartlar", priority: 5, conditions: { origins: ["foreign"] }, steps: [{ type: "priority" }], failover: { enabled: true, maxAttempts: 2 } },
    },
  ];

  return (
    <div>
      <PageHeader title="Yönlendirme" desc="Ödemelerin hangi sanal POS'a, hangi sırayla gideceğini belirleyin. Kurallar öncelik sırasıyla değerlendirilir; koşulları tutan ilk kural uygulanır. Hiçbir kural yoksa POS'lar öncelik sırasına göre denenir." actions={<Button onClick={() => (setPreset(null), setEdit("new"))}><Plus className="h-4 w-4" /> Yeni kural</Button>} />

      <div className="grid gap-6 xl:grid-cols-[1fr_400px]">
        <div className="space-y-4">
          {rules.isLoading && <Loading />}
          {rules.error && <ErrorBox error={rules.error} retry={() => rules.mutate()} />}
          {rules.data && rules.data.data.length === 0 && (
            <Card>
              <EmptyState icon={<GitBranch className="h-6 w-6" />} title="Henüz kural yok" desc="Kural tanımlamadıysanız ödemeler, sanal POS öncelik sırasına göre denenir. Hazır şablonlardan biriyle başlayabilirsiniz." />
              <div className="mt-2 grid gap-3 md:grid-cols-2">
                {templates.map((t) => (
                  <button key={t.title} onClick={() => (setPreset(t.rule), setEdit("new"))} className="rounded-[4px] border border-line p-4 text-left transition hover:border-ink hover:bg-surface2/60">
                    <div className="flex items-center gap-2 text-sm font-semibold">
                      <Wand2 className="h-4 w-4 text-brand" />
                      {t.title}
                    </div>
                    <div className="mt-1 text-xs text-muted">{t.desc}</div>
                  </button>
                ))}
              </div>
            </Card>
          )}
          {rules.data?.data.map((r) => (
            <Card key={r.id} className={r.active ? "" : "opacity-60"}>
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                  <div className="flex items-center gap-2">
                    <h3 className="text-base font-semibold">{r.name}</h3>
                    <Badge tone="brand">Öncelik {r.priority}</Badge>
                  </div>
                  <div className="mt-2 flex flex-wrap gap-1.5 text-xs">{condChips(r.conditions, issuerOptions)}</div>
                </div>
                <div className="flex items-center gap-2">
                  <Switch checked={r.active} onChange={(v) => toggle(r, v)} />
                  <Button variant="secondary" size="sm" onClick={() => (setPreset(null), setEdit(r))}>
                    Düzenle
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => remove(r)}>
                    <Trash2 className="h-4 w-4 text-err" />
                  </Button>
                </div>
              </div>
              <ol className="mt-4 space-y-1.5">
                {r.steps.map((s, i) => (
                  <li key={i} className="flex items-center gap-3 text-sm">
                    <span className="grid h-6 w-6 place-items-center rounded-full border border-linestrong font-mono text-[11.5px] font-medium">{i + 1}</span>
                    <span>
                      {STEP_LABELS[s.type]}
                      {s.type === "account" && <b> · {accs.find((a) => a.id === s.accountId)?.name ?? "silinmiş hesap"}</b>}
                      {s.accountIds && s.accountIds.length > 0 && <span className="text-muted"> ({s.accountIds.map((id) => accs.find((a) => a.id === id)?.name ?? id).join(", ")})</span>}
                    </span>
                  </li>
                ))}
              </ol>
              <div className="mt-3 text-xs text-muted">{r.failover.enabled ? `Hata durumunda en fazla ${r.failover.maxAttempts} POS denenir.${r.failover.retryDeclines !== false ? " POS kaynaklı geçici redde bir kez sıradaki POS denenir; kart kaynaklı redler tekrarlanmaz." : " Banka reddinde yeniden denenmez."}` : "Failover kapalı: yalnızca ilk POS denenir."}</div>
            </Card>
          ))}
          {rules.data && rules.data.data.length > 0 && (
            <div className="flex flex-wrap gap-2 pt-1">
              {templates.map((t) => (
                <Button key={t.title} variant="ghost" size="sm" onClick={() => (setPreset(t.rule), setEdit("new"))}>
                  <Wand2 className="h-3.5 w-3.5" /> {t.title}
                </Button>
              ))}
            </div>
          )}
        </div>

        <Simulator scope={scope} />
      </div>

      {edit && <RuleModal key={edit === "new" ? "new" + (preset?.name ?? "") : edit.id} rule={edit === "new" ? null : edit} preset={preset} accounts={accs} issuerOptions={issuerOptions} onClose={() => setEdit(null)} onSaved={() => (setEdit(null), rules.mutate())} />}
    </div>
  );
}

function condChips(c: Cond, issuers: { value: string; label: string }[]) {
  const chips: string[] = [];
  const lab = (v: string) => issuers.find((i) => i.value === v)?.label ?? v;
  if (c.issuers?.length) chips.push("Banka: " + c.issuers.map(lab).join(", "));
  if (c.cardTypes?.length) chips.push(c.cardTypes.map((x) => CARD_TYPES.find((t) => t.value === x)?.label ?? x).join(", "));
  if (c.origins?.length) chips.push(c.origins.map((x) => ORIGINS.find((t) => t.value === x)?.label ?? x).join(", "));
  if (c.brands?.length) chips.push(c.brands.join(", ").toUpperCase());
  if (c.currencies?.length) chips.push(c.currencies.join(", "));
  if (c.minAmount !== undefined || c.maxAmount !== undefined) chips.push(`Tutar: ${c.minAmount !== undefined ? money(c.minAmount) : "0"} – ${c.maxAmount !== undefined ? money(c.maxAmount) : "∞"}`);
  if (c.minInstallment !== undefined || c.maxInstallment !== undefined) chips.push(`Taksit: ${c.minInstallment ?? 1}–${c.maxInstallment ?? 12}`);
  if (chips.length === 0) return <Badge>Tüm ödemeler</Badge>;
  return chips.map((c) => <Badge key={c} tone="info">{c}</Badge>);
}

// ---------------------------------------------------------------- Kural düzenleyici

function RuleModal({ rule, preset, accounts, issuerOptions, onClose, onSaved }: { rule: Rule | null; preset: Partial<Rule> | null; accounts: Account[]; issuerOptions: { value: string; label: string }[]; onClose: () => void; onSaved: () => void }) {
  const { scope } = useNav();
  const toast = useToast();
  const init = rule ?? { name: "", priority: 100, active: true, conditions: {}, steps: [{ type: "priority" }], failover: { enabled: true, maxAttempts: 3 }, ...preset };
  const [name, setName] = useState(init.name ?? "");
  const [priority, setPriority] = useState(String(init.priority ?? 100));
  const [cond, setCond] = useState<Cond>(init.conditions ?? {});
  const [steps, setSteps] = useState<Step[]>((init.steps as Step[]) ?? []);
  const [fo, setFo] = useState(init.failover ?? { enabled: true, maxAttempts: 3 });
  const [minAmt, setMinAmt] = useState(cond.minAmount !== undefined ? String(cond.minAmount / 100) : "");
  const [maxAmt, setMaxAmt] = useState(cond.maxAmount !== undefined ? String(cond.maxAmount / 100) : "");
  const [busy, setBusy] = useState(false);
  const [errs, setErrs] = useState<Record<string, string>>({});

  const move = (i: number, d: -1 | 1) => setSteps((s) => {
    const n = [...s];
    const j = i + d;
    if (j < 0 || j >= n.length) return s;
    [n[i], n[j]] = [n[j], n[i]];
    return n;
  });
  const upd = (i: number, p: Partial<Step>) => setSteps((s) => s.map((x, k) => (k === i ? { ...x, ...p } : x)));

  const save = async () => {
    const c: Cond = { ...cond };
    const money2 = (s: string) => (s.trim() ? Math.round(Number(s.replace(",", ".")) * 100) : undefined);
    c.minAmount = money2(minAmt);
    c.maxAmount = money2(maxAmt);
    (Object.keys(c) as (keyof Cond)[]).forEach((k) => {
      const v = c[k];
      if (v === undefined || (Array.isArray(v) && v.length === 0)) delete c[k];
    });
    setBusy(true);
    setErrs({});
    try {
      const body = { name, priority: Number(priority) || 100, active: rule?.active ?? true, conditions: c, steps, failover: fo };
      if (rule) await api(`${scope}/routing/rules/${rule.id}`, { method: "PUT", body });
      else await api(`${scope}/routing/rules`, { method: "POST", body });
      toast("ok", "Kural kaydedildi");
      onSaved();
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setErrs(e.fields);
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      wide
      onClose={onClose}
      title={rule ? "Kuralı düzenle" : "Yeni yönlendirme kuralı"}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            Vazgeç
          </Button>
          <Button loading={busy} onClick={save}>
            Kaydet
          </Button>
        </>
      }
    >
      <div className="space-y-6">
        <div className="grid gap-4 sm:grid-cols-[1fr_140px]">
          <Field label="Kural adı" error={errs.name}>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="ör. Yabancı kartlar" />
          </Field>
          <Field label="Öncelik" hint="Küçük = önce">
            <Input type="number" value={priority} onChange={(e) => setPriority(e.target.value)} />
          </Field>
        </div>

        <div>
          <div className="mb-2 eyebrow">Koşullar <span className="font-normal normal-case">(hiçbiri seçilmezse tüm ödemeler)</span></div>
          <div className="space-y-3">
            <Field label="Kartı çıkaran banka">
              <ChipSelect options={issuerOptions} value={cond.issuers ?? []} onChange={(v) => setCond({ ...cond, issuers: v })} />
            </Field>
            <div className="grid gap-3 sm:grid-cols-3">
              <Field label="Kart türü">
                <ChipSelect options={CARD_TYPES} value={cond.cardTypes ?? []} onChange={(v) => setCond({ ...cond, cardTypes: v })} />
              </Field>
              <Field label="Kart kökeni">
                <ChipSelect options={ORIGINS} value={cond.origins ?? []} onChange={(v) => setCond({ ...cond, origins: v })} />
              </Field>
              <Field label="Para birimi">
                <ChipSelect options={["TRY", "USD", "EUR", "GBP"].map((v) => ({ value: v, label: v }))} value={cond.currencies ?? []} onChange={(v) => setCond({ ...cond, currencies: v })} />
              </Field>
            </div>
            <Field label="Kart markası">
              <ChipSelect options={BRANDS} value={cond.brands ?? []} onChange={(v) => setCond({ ...cond, brands: v })} />
            </Field>
            <div className="grid gap-3 sm:grid-cols-4">
              <Field label="Min tutar (₺)">
                <Input inputMode="decimal" value={minAmt} onChange={(e) => setMinAmt(e.target.value)} />
              </Field>
              <Field label="Maks tutar (₺)">
                <Input inputMode="decimal" value={maxAmt} onChange={(e) => setMaxAmt(e.target.value)} />
              </Field>
              <Field label="Min taksit">
                <Input type="number" min={1} max={12} value={cond.minInstallment ?? ""} onChange={(e) => setCond({ ...cond, minInstallment: e.target.value ? Number(e.target.value) : undefined })} />
              </Field>
              <Field label="Maks taksit">
                <Input type="number" min={1} max={12} value={cond.maxInstallment ?? ""} onChange={(e) => setCond({ ...cond, maxInstallment: e.target.value ? Number(e.target.value) : undefined })} />
              </Field>
            </div>
          </div>
        </div>

        <div>
          <div className="mb-2 flex items-center justify-between">
            <div className="eyebrow">Adımlar <span className="font-normal normal-case">(sırayla denenecek POS adayları)</span></div>
            <Button variant="secondary" size="sm" onClick={() => setSteps([...steps, { type: "priority" }])}>
              <Plus className="h-3.5 w-3.5" /> Adım ekle
            </Button>
          </div>
          {errs.steps && <div className="mb-2 text-xs text-err">{errs.steps}</div>}
          <div className="space-y-2">
            {steps.map((s, i) => (
              <div key={i} className="rounded-[4px] border border-line p-3">
                <div className="flex items-center gap-2">
                  <span className="grid h-6 w-6 shrink-0 place-items-center rounded-full border border-linestrong font-mono text-[11.5px] font-medium">{i + 1}</span>
                  <Select value={s.type} onChange={(e) => upd(i, { type: e.target.value as Step["type"], accountId: undefined, accountIds: undefined })}>
                    {(Object.keys(STEP_LABELS) as Step["type"][]).map((t) => (
                      <option key={t} value={t}>
                        {STEP_LABELS[t]}
                      </option>
                    ))}
                  </Select>
                  <Button variant="ghost" size="sm" onClick={() => move(i, -1)} disabled={i === 0}>
                    <ArrowUp className="h-4 w-4" />
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => move(i, 1)} disabled={i === steps.length - 1}>
                    <ArrowDown className="h-4 w-4" />
                  </Button>
                  <Button variant="ghost" size="sm" onClick={() => setSteps(steps.filter((_, k) => k !== i))}>
                    <Trash2 className="h-4 w-4 text-err" />
                  </Button>
                </div>
                {s.type === "account" && (
                  <div className="mt-2 pl-8">
                    <Select value={s.accountId ?? ""} onChange={(e) => upd(i, { accountId: e.target.value })}>
                      <option value="">Hesap seçin...</option>
                      {accounts.map((a) => (
                        <option key={a.id} value={a.id}>
                          {a.name} ({a.environment === "live" ? "canlı" : "test"})
                        </option>
                      ))}
                    </Select>
                    {errs[`steps[${i}].accountId`] && <div className="mt-1 text-xs text-err">{errs[`steps[${i}].accountId`]}</div>}
                  </div>
                )}
                {(s.type === "priority" || s.type === "lowest_cost" || s.type === "weighted" || s.type === "success_rate") && accounts.length > 0 && (
                  <div className="mt-2 pl-8">
                    <div className="mb-1 text-xs text-muted">Yalnızca şu hesaplar arasında (boş = hepsi):</div>
                    <ChipSelect options={accounts.map((a) => ({ value: a.id, label: a.name }))} value={s.accountIds ?? []} onChange={(v) => upd(i, { accountIds: v })} />
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>

        <div className="rounded-[4px] bg-surface2 p-4">
          <Switch checked={fo.enabled} onChange={(v) => setFo({ ...fo, enabled: v })} label="Failover: teknik hata olursa sıradaki POS'u dene" />
          {fo.enabled && (
            <div className="mt-3 w-48">
              <Field label="En fazla deneme">
                <Input type="number" min={1} max={10} value={fo.maxAttempts} onChange={(e) => setFo({ ...fo, maxAttempts: Number(e.target.value) })} />
              </Field>
            </div>
          )}
          {fo.enabled && (
            <div className="mt-4">
              <Switch
                checked={fo.retryDeclines !== false}
                onChange={(v) => setFo({ ...fo, retryDeclines: v })}
                label="Akıllı yeniden deneme: POS kaynaklı geçici redde sıradaki POS'u bir kez dene"
              />
              <p className="mt-1.5 text-xs leading-relaxed text-muted">
                Kart bankasına ulaşılamadı, sistem hatası ya da işlem bu terminale kapalı gibi redlerde uygulanır. Yetersiz bakiye, çalıntı kart, hatalı CVV gibi
                kart kaynaklı redler kart ağı kuralları gereği asla tekrarlanmaz. 3D Secure doğrulamasından sonra gelen redlerde uygulanmaz.
              </p>
            </div>
          )}
        </div>
      </div>
    </Modal>
  );
}

// ---------------------------------------------------------------- Simülatör

interface SimResult {
  card: { bin: string; brand?: string; type?: string; issuerKey?: string; issuerName?: string; origin?: string; known: boolean };
  ruleName: string;
  maxAttempts: number;
  candidates: { accountId: string; accountName: string; providerName: string; reason: string; rate: number; fixedFee: number; commission: number; hasRate: boolean; successRate?: number }[];
}

function Simulator({ scope }: { scope: string }) {
  const toast = useToast();
  const [f, setF] = useState({ bin: "", amount: "1000,00", installment: "1", environment: "live", cardType: "", origin: "", secure: true });
  const [res, setRes] = useState<SimResult | null>(null);
  const [busy, setBusy] = useState(false);

  const run = async () => {
    const amount = Math.round(Number(f.amount.replace(/\./g, "").replace(",", ".")) * 100);
    if (!Number.isFinite(amount) || amount <= 0) return toast("err", "Geçerli bir tutar girin");
    setBusy(true);
    try {
      setRes(await api<SimResult>(`${scope}/routing/simulate`, { method: "POST", body: { bin: f.bin.replace(/\D/g, ""), amount, installment: Number(f.installment) || 1, environment: f.environment, secure: f.secure, cardType: f.cardType || undefined, origin: f.origin || undefined } }));
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card className="h-fit xl:sticky xl:top-24">
      <h3 className="text-sm font-semibold">Yönlendirme simülatörü</h3>
      <p className="mb-4 mt-1 text-xs text-muted">Bir kart ve tutar için ödemenin hangi POS&apos;a, hangi sırayla gideceğini ve komisyonu görün.</p>
      <div className="space-y-3">
        <Field label="Kart BIN (ilk 6-8 hane)">
          <Input inputMode="numeric" maxLength={8} placeholder="540667" value={f.bin} onChange={(e) => setF({ ...f, bin: e.target.value })} />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Tutar (₺)">
            <Input inputMode="decimal" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} />
          </Field>
          <Field label="Taksit">
            <Select value={f.installment} onChange={(e) => setF({ ...f, installment: e.target.value })}>
              {Array.from({ length: 12 }, (_, i) => i + 1).map((n) => (
                <option key={n} value={n}>
                  {n === 1 ? "Tek çekim" : `${n} taksit`}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Kart türü (elle)">
            <Select value={f.cardType} onChange={(e) => setF({ ...f, cardType: e.target.value })}>
              <option value="">BIN'den</option>
              {CARD_TYPES.map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="Köken (elle)">
            <Select value={f.origin} onChange={(e) => setF({ ...f, origin: e.target.value })}>
              <option value="">BIN'den</option>
              {ORIGINS.map((t) => (
                <option key={t.value} value={t.value}>
                  {t.label}
                </option>
              ))}
            </Select>
          </Field>
        </div>
        <div className="flex items-center justify-between">
          <Select className="!w-32" value={f.environment} onChange={(e) => setF({ ...f, environment: e.target.value })}>
            <option value="live">Canlı</option>
            <option value="test">Test</option>
          </Select>
          <Button loading={busy} onClick={run}>
            <Play className="h-4 w-4" /> Çalıştır
          </Button>
        </div>
      </div>
      {res && (
        <div className="mt-5 space-y-3 border-t border-line pt-4">
          <div className="text-xs text-muted">
            Kart: <b className="text-ink">{res.card.brand?.toUpperCase() || "?"} · {res.card.type || "?"} · {res.card.origin || "?"}</b>
            {res.card.issuerName ? ` · ${res.card.issuerName}` : ""}
            {!res.card.known && " (BIN veritabanında yok; tahmin)"}
          </div>
          <div className="text-xs text-muted">
            Uygulanan kural: <b className="text-ink">{res.ruleName}</b> · en fazla {res.maxAttempts} deneme
          </div>
          {res.candidates.length === 0 ? (
            <Alert tone="warn" title="Uygun sanal POS yok">
              Hesap, taksit, kart türü veya komisyon tanımlarını kontrol edin.
            </Alert>
          ) : (
            <ol className="space-y-2">
              {res.candidates.map((c, i) => (
                <li key={c.accountId} className={`rounded-[4px] border p-3 text-sm ${i < res.maxAttempts ? "border-brand/40 bg-brandsoft/40" : "border-line opacity-60"}`}>
                  <div className="flex items-center justify-between">
                    <span className="font-semibold">
                      {i + 1}. {c.accountName}
                    </span>
                    <span className="text-xs text-muted">{c.providerName}</span>
                  </div>
                  <div className="mt-1 flex items-center justify-between text-xs text-muted">
                    <span>{c.reason}{c.successRate ? ` · onay %${(c.successRate * 100).toFixed(1)}` : ""}</span>
                    <span className="font-semibold text-ink">{c.hasRate ? `%${c.rate} · ${money(c.commission)}` : "komisyon tanımsız"}</span>
                  </div>
                </li>
              ))}
            </ol>
          )}
        </div>
      )}
    </Card>
  );
}
