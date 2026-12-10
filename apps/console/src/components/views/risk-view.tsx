"use client";
import { ShieldAlert, ShieldCheck, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { ApiError, api, money, useApi } from "@/lib/client";
import type { ListResp } from "@/lib/types";
import { useNav } from "../shell";
import { Alert, Badge, Button, Card, ChipSelect, EmptyState, ErrorBox, Field, Input, Loading, Modal, PageHeader, Select, Switch, Textarea, errText, useToast } from "../ui";

type Action = "block" | "require_3ds";
interface Cond {
  bins?: string[];
  ips?: string[];
  emails?: string[];
  origins?: string[];
  brands?: string[];
  cardTypes?: string[];
  currencies?: string[];
  minAmount?: number;
  maxAmount?: number;
}
interface Velocity {
  key: "card" | "ip" | "email";
  max: number;
  windowMinutes: number;
}
interface Rule {
  id: string;
  name: string;
  priority: number;
  active: boolean;
  action: Action;
  conditions: Cond;
  velocity?: Velocity;
  hits: number;
  lastHitAt?: string;
}

const ACTIONS: Record<Action, string> = { block: "Engelle", require_3ds: "3D Secure zorunlu" };
const KEYS: Record<Velocity["key"], string> = { card: "aynı kart", ip: "aynı IP adresi", email: "aynı e-posta" };
const ORIGINS = [
  { value: "domestic", label: "Yurt içi kart" },
  { value: "foreign", label: "Yurt dışı kart" },
];
const CARD_TYPES = [
  { value: "credit", label: "Kredi" },
  { value: "debit", label: "Banka kartı" },
  { value: "prepaid", label: "Ön ödemeli" },
];
const BRANDS = ["visa", "mastercard", "troy", "amex"].map((b) => ({ value: b, label: b.toUpperCase() }));

const TEMPLATES: { title: string; desc: string; rule: Partial<Rule> }[] = [
  { title: "Yurt dışı kartlarda 3D zorunlu", desc: "Yabancı kartlar 3D'siz denense bile 3D Secure'a yönlendirilir.", rule: { name: "Yabancı kartta 3D", priority: 10, action: "require_3ds", conditions: { origins: ["foreign"] } } },
  { title: "Kart başına deneme sınırı", desc: "Aynı kartla 1 saatte 5'ten fazla deneme engellenir (kart test saldırılarına karşı).", rule: { name: "Kart başına saatte 5", priority: 5, action: "block", conditions: {}, velocity: { key: "card", max: 5, windowMinutes: 60 } } },
  { title: "IP başına deneme sınırı", desc: "Aynı IP'den 10 dakikada 10'dan fazla deneme engellenir.", rule: { name: "IP başına 10 dakikada 10", priority: 6, action: "block", conditions: {}, velocity: { key: "ip", max: 10, windowMinutes: 10 } } },
  { title: "Yüksek tutarda 3D", desc: "5.000 TL ve üzeri ödemelerde 3D Secure zorunlu olur.", rule: { name: "5.000 TL üstü 3D", priority: 20, action: "require_3ds", conditions: { minAmount: 500000 } } },
];

export function RiskView() {
  const { scope } = useNav();
  const toast = useToast();
  const rules = useApi<ListResp<Rule>>(`${scope}/risk/rules`);
  const [edit, setEdit] = useState<Rule | "new" | null>(null);
  const [preset, setPreset] = useState<Partial<Rule> | null>(null);

  const save = async (r: Rule, patch: Partial<Rule>) => {
    try {
      await api(`${scope}/risk/rules/${r.id}`, { method: "PUT", body: { ...r, ...patch } });
      await rules.mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };
  const remove = async (r: Rule) => {
    if (!confirm(`"${r.name}" kuralı silinsin mi?`)) return;
    try {
      await api(`${scope}/risk/rules/${r.id}`, { method: "DELETE" });
      await rules.mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };

  return (
    <div>
      <PageHeader
        title="Risk kuralları"
        desc="Ödeme bir sanal POS'a gönderilmeden önce çalışır. Kurallar öncelik sırasıyla değerlendirilir; koşulları tutan ilk kural uygulanır. Engellenen ödemeler bankaya hiç gitmez ve paket işlem sayınıza eklenmez."
        actions={<Button onClick={() => (setPreset(null), setEdit("new"))}><Plus className="h-4 w-4" /> Yeni kural</Button>}
      />
      {rules.isLoading && <Loading />}
      {rules.error && <ErrorBox error={rules.error} retry={() => rules.mutate()} />}
      {rules.data && rules.data.data.length === 0 && (
        <Card>
          <EmptyState icon={<ShieldCheck className="h-6 w-6" />} title="Henüz risk kuralı yok" desc="Tüm ödemeler yönlendirme kurallarınıza göre işlenir. Sık kullanılan kurallardan biriyle başlayabilirsiniz." />
          <Templates onPick={(r) => (setPreset(r), setEdit("new"))} />
        </Card>
      )}
      <div className="space-y-3">
        {rules.data?.data.map((r) => (
          <Card key={r.id} className={r.active ? "" : "opacity-60"}>
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="text-base font-semibold">{r.name}</h3>
                  <Badge tone={r.action === "block" ? "err" : "brand"}>{ACTIONS[r.action]}</Badge>
                  <Badge>Öncelik {r.priority}</Badge>
                </div>
                <p className="mt-2 text-sm text-muted">{describe(r)}</p>
                <p className="mt-1 text-xs text-muted">
                  {r.hits > 0 ? `${r.hits.toLocaleString("tr-TR")} kez uygulandı · son: ${new Date(r.lastHitAt!).toLocaleString("tr-TR")}` : "Henüz uygulanmadı"}
                </p>
              </div>
              <div className="flex items-center gap-2">
                <Switch checked={r.active} onChange={(v) => save(r, { active: v })} />
                <Button variant="secondary" size="sm" onClick={() => (setPreset(null), setEdit(r))}>Düzenle</Button>
                <Button variant="ghost" size="sm" onClick={() => remove(r)}><Trash2 className="h-4 w-4 text-err" /></Button>
              </div>
            </div>
          </Card>
        ))}
        {rules.data && rules.data.data.length > 0 && <Templates compact onPick={(r) => (setPreset(r), setEdit("new"))} />}
      </div>
      {edit && (
        <RuleModal key={edit === "new" ? "new" + (preset?.name ?? "") : edit.id} rule={edit === "new" ? null : edit} preset={preset} scope={scope}
          onClose={() => setEdit(null)} onSaved={() => (setEdit(null), rules.mutate())} />
      )}
    </div>
  );
}

function Templates({ onPick, compact }: { onPick: (r: Partial<Rule>) => void; compact?: boolean }) {
  if (compact) {
    return (
      <div className="flex flex-wrap gap-2 pt-1">
        {TEMPLATES.map((t) => <Button key={t.title} variant="ghost" size="sm" onClick={() => onPick(t.rule)}>+ {t.title}</Button>)}
      </div>
    );
  }
  return (
    <div className="mt-2 grid gap-3 md:grid-cols-2">
      {TEMPLATES.map((t) => (
        <button key={t.title} onClick={() => onPick(t.rule)} className="rounded-[4px] border border-line p-4 text-left transition hover:border-ink hover:bg-surface2/60">
          <div className="flex items-center gap-2 text-sm font-semibold"><ShieldAlert className="h-4 w-4 text-brand" /> {t.title}</div>
          <div className="mt-1 text-xs text-muted">{t.desc}</div>
        </button>
      ))}
    </div>
  );
}

function describe(r: Rule): string {
  const c = r.conditions;
  const parts: string[] = [];
  if (c.bins?.length) parts.push(`BIN ${c.bins.join(", ")}`);
  if (c.ips?.length) parts.push(`IP ${c.ips.join(", ")}`);
  if (c.emails?.length) parts.push(`e-posta ${c.emails.join(", ")}`);
  if (c.origins?.length) parts.push(c.origins.map((o) => ORIGINS.find((x) => x.value === o)?.label ?? o).join(" / "));
  if (c.cardTypes?.length) parts.push(c.cardTypes.map((o) => CARD_TYPES.find((x) => x.value === o)?.label ?? o).join(" / "));
  if (c.brands?.length) parts.push(c.brands.map((b) => b.toUpperCase()).join(" / "));
  if (c.currencies?.length) parts.push(c.currencies.join(" / "));
  if (c.minAmount != null) parts.push(`${money(c.minAmount)} ve üzeri`);
  if (c.maxAmount != null) parts.push(`${money(c.maxAmount)} ve altı`);
  let s = parts.length ? parts.join(" · ") : "Tüm ödemeler";
  if (r.velocity) s += ` · ${KEYS[r.velocity.key]} ile ${r.velocity.windowMinutes} dakikada ${r.velocity.max}+ deneme`;
  return s;
}

const lines = (s: string) => s.split(/[\n,]/).map((x) => x.trim()).filter(Boolean);
const tl = (s: string) => (s.trim() === "" ? undefined : Math.round(Number(s.replace(",", ".")) * 100));

function RuleModal({ rule, preset, scope, onClose, onSaved }: { rule: Rule | null; preset: Partial<Rule> | null; scope: string; onClose: () => void; onSaved: () => void }) {
  const init = rule ?? preset ?? {};
  const c0 = init.conditions ?? {};
  const [name, setName] = useState(init.name ?? "");
  const [priority, setPriority] = useState(String(init.priority ?? 100));
  const [action, setAction] = useState<Action>(init.action ?? "block");
  const [bins, setBins] = useState((c0.bins ?? []).join("\n"));
  const [ips, setIps] = useState((c0.ips ?? []).join("\n"));
  const [emails, setEmails] = useState((c0.emails ?? []).join("\n"));
  const [origins, setOrigins] = useState<string[]>(c0.origins ?? []);
  const [cardTypes, setCardTypes] = useState<string[]>(c0.cardTypes ?? []);
  const [brands, setBrands] = useState<string[]>(c0.brands ?? []);
  const [minAmount, setMin] = useState(c0.minAmount != null ? String(c0.minAmount / 100) : "");
  const [maxAmount, setMax] = useState(c0.maxAmount != null ? String(c0.maxAmount / 100) : "");
  const [vel, setVel] = useState<Velocity | null>(init.velocity ?? null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const toast = useToast();

  const submit = async () => {
    setBusy(true);
    setErrors({});
    const body = {
      name, priority: Number(priority) || 100, active: rule?.active ?? true, action,
      conditions: { bins: lines(bins), ips: lines(ips), emails: lines(emails), origins, cardTypes, brands, minAmount: tl(minAmount), maxAmount: tl(maxAmount) },
      velocity: vel,
    };
    try {
      await api(rule ? `${scope}/risk/rules/${rule.id}` : `${scope}/risk/rules`, { method: rule ? "PUT" : "POST", body });
      toast("ok", "Kural kaydedildi");
      onSaved();
    } catch (e) {
      if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields);
      else toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open onClose={onClose} title={rule ? "Risk kuralını düzenle" : "Yeni risk kuralı"} wide
      footer={<><Button variant="secondary" onClick={onClose}>Vazgeç</Button><Button loading={busy} onClick={submit}>Kaydet</Button></>}>
      <div className="grid gap-4 md:grid-cols-[1fr_140px]">
        <Field label="Kural adı" error={errors.name}><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label="Öncelik" hint="Küçük önce"><Input type="number" value={priority} onChange={(e) => setPriority(e.target.value)} /></Field>
      </div>
      <Field label="Ne yapılsın?" error={errors.action} className="mt-4">
        <Select value={action} onChange={(e) => setAction(e.target.value as Action)}>
          <option value="block">Ödemeyi engelle (bankaya gönderme)</option>
          <option value="require_3ds">3D Secure'u zorunlu kıl</option>
        </Select>
      </Field>
      <h4 className="mt-6 text-sm font-semibold">Koşullar</h4>
      <p className="text-xs text-muted">Boş bırakılan alan dikkate alınmaz. Doldurulan tüm koşullar birlikte sağlanmalıdır.</p>
      {errors.conditions && <div className="mt-2"><Alert tone="err">{errors.conditions}</Alert></div>}
      <div className="mt-3 grid gap-4 md:grid-cols-3">
        <Field label="BIN listesi" hint="6–8 hane, satır başına bir" error={errors["conditions.bins"]}><Textarea rows={3} value={bins} onChange={(e) => setBins(e.target.value)} placeholder="454360" /></Field>
        <Field label="IP / CIDR" hint="Satır başına bir" error={errors["conditions.ips"]}><Textarea rows={3} value={ips} onChange={(e) => setIps(e.target.value)} placeholder="203.0.113.0/24" /></Field>
        <Field label="E-posta / alan adı" hint="ornek@x.com veya @x.com" error={errors["conditions.emails"]}><Textarea rows={3} value={emails} onChange={(e) => setEmails(e.target.value)} placeholder="@ornek.com" /></Field>
      </div>
      <div className="mt-4 grid gap-4 md:grid-cols-3">
        <Field label="Kart kaynağı"><ChipSelect options={ORIGINS} value={origins} onChange={setOrigins} /></Field>
        <Field label="Kart türü"><ChipSelect options={CARD_TYPES} value={cardTypes} onChange={setCardTypes} /></Field>
        <Field label="Kart markası"><ChipSelect options={BRANDS} value={brands} onChange={setBrands} /></Field>
      </div>
      <div className="mt-4 grid gap-4 md:grid-cols-2">
        <Field label="En az tutar (TL)"><Input inputMode="decimal" value={minAmount} onChange={(e) => setMin(e.target.value)} /></Field>
        <Field label="En çok tutar (TL)"><Input inputMode="decimal" value={maxAmount} onChange={(e) => setMax(e.target.value)} /></Field>
      </div>
      <div className="mt-6 flex items-center justify-between">
        <h4 className="text-sm font-semibold">Hız sınırı</h4>
        <Switch checked={!!vel} onChange={(on) => setVel(on ? { key: "card", max: 5, windowMinutes: 60 } : null)} label={vel ? "Açık" : "Kapalı"} />
      </div>
      {vel && (
        <div className="mt-3 grid gap-4 md:grid-cols-3">
          <Field label="Sayılacak" error={errors["velocity.key"]}>
            <Select value={vel.key} onChange={(e) => setVel({ ...vel, key: e.target.value as Velocity["key"] })}>
              {Object.entries(KEYS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </Select>
          </Field>
          <Field label="Deneme sayısı" hint="Bu sayıya ulaşınca tetiklenir" error={errors["velocity.max"]}><Input type="number" value={vel.max} onChange={(e) => setVel({ ...vel, max: Number(e.target.value) })} /></Field>
          <Field label="Süre (dakika)" error={errors["velocity.windowMinutes"]}><Input type="number" value={vel.windowMinutes} onChange={(e) => setVel({ ...vel, windowMinutes: Number(e.target.value) })} /></Field>
        </div>
      )}
    </Modal>
  );
}
