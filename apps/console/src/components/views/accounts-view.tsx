"use client";
import { CheckCircle2, CreditCard, Plus, Search, ShieldCheck, Trash2, XCircle } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { ApiError, api, dt, money, useApi } from "@/lib/client";
import type { Account, ListResp, ProviderDef, Rate } from "@/lib/types";
import { CapabilityGrid, GROUP_LABELS, ProviderAvatar } from "../capabilities";
import { useHref, useNav } from "../shell";
import { Alert, Badge, Button, Card, EmptyState, ErrorBox, Field, Input, Loading, Modal, PageHeader, Select, Switch, Table, Td, Th, cn, errText, useToast } from "../ui";

// ---------------------------------------------------------------- Liste

export function AccountsView() {
  const { scope } = useNav();
  const href = useHref();
  const [adding, setAdding] = useState(false);
  const { data, error, isLoading, mutate } = useApi<ListResp<Account>>(`${scope}/accounts`);

  return (
    <div>
      <PageHeader
        title="Sanal POS Tanımları"
        desc="Anlaştığınız banka veya ödeme kuruluşlarının üye işyeri bilgilerini tanımlayın. Ödemeler yönlendirme kurallarınıza göre bu hesaplara dağıtılır."
        actions={
          <Button onClick={() => setAdding(true)}>
            <Plus className="h-4 w-4" /> Sanal POS Ekle
          </Button>
        }
      />
      {isLoading && <Loading />}
      {error && <ErrorBox error={error} retry={() => mutate()} />}
      {data && data.data.length === 0 && (
        <Card>
          <EmptyState icon={<CreditCard className="h-6 w-6" />} title="Henüz sanal POS tanımlamadınız" desc="Türkiye'deki tüm bankalar ve ödeme kuruluşları için hesap bilgilerinizi girerek başlayın." action={<Button onClick={() => setAdding(true)}>İlk sanal POS'u ekle</Button>} />
        </Card>
      )}
      {data && data.data.length > 0 && (
        <Card pad={false} className="overflow-hidden">
          <Table>
            <thead>
              <tr>
                <Th>Sanal POS</Th>
                <Th>Ortam</Th>
                <Th>Öncelik / Ağırlık</Th>
                <Th>3D</Th>
                <Th>Komisyon</Th>
                <Th>Bağlantı</Th>
                <Th>Durum</Th>
              </tr>
            </thead>
            <tbody>
              {data.data.map((a) => (
                <tr key={a.id} className="hover:bg-surface2">
                  <Td>
                    <Link href={href(`/accounts/${a.id}`)} className="flex items-center gap-3">
                      <ProviderAvatar name={a.providerName} size={36} />
                      <div>
                        <div className="font-semibold text-brand">{a.name}</div>
                        <div className="text-xs text-muted">{a.providerName}</div>
                      </div>
                    </Link>
                  </Td>
                  <Td>{a.environment === "live" ? <Badge tone="ok">Canlı</Badge> : <Badge tone="warn">Test</Badge>}</Td>
                  <Td className="text-muted">
                    {a.priority} / {a.weight}
                  </Td>
                  <Td className="text-muted">{{ required: "Zorunlu", optional: "Opsiyonel", off: "Kapalı" }[a.secureMode]}</Td>
                  <Td>{a.rateCount > 0 ? <Badge tone="info">{a.rateCount} oran</Badge> : <Badge tone="warn">Tanımsız</Badge>}</Td>
                  <Td>
                    {a.lastVerifyOk === null ? <span className="text-xs text-muted">Doğrulanmadı</span> : a.lastVerifyOk ? <Badge tone="ok"><CheckCircle2 className="h-3 w-3" /> Doğrulandı</Badge> : <Badge tone="err"><XCircle className="h-3 w-3" /> Hatalı</Badge>}
                  </Td>
                  <Td>{a.status === "active" ? <Badge tone="ok">Aktif</Badge> : <Badge>Pasif</Badge>}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        </Card>
      )}
      <AddAccountModal open={adding} onClose={() => setAdding(false)} onCreated={() => mutate()} />
    </div>
  );
}

// ---------------------------------------------------------------- Ekleme sihirbazı

function AddAccountModal({ open, onClose, onCreated }: { open: boolean; onClose: () => void; onCreated: () => void }) {
  const { scope } = useNav();
  const href = useHref();
  const router = useRouter();
  const toast = useToast();
  const providers = useApi<ListResp<ProviderDef>>(open ? "/api/v1/providers" : null);
  const [picked, setPicked] = useState<ProviderDef | null>(null);
  const [q, setQ] = useState("");
  const [tab, setTab] = useState("all");
  const [f, setF] = useState({ name: "", environment: "test", priority: "100", weight: "1", secureMode: "required", currencies: ["TRY"] as string[] });
  const [creds, setCreds] = useState<Record<string, string>>({});
  const [errs, setErrs] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  const list = useMemo(() => {
    const items = providers.data?.data ?? [];
    return items.filter((p) => (tab === "all" || p.group === tab) && (!q || (p.name + p.code + p.family).toLowerCase().includes(q.toLowerCase())));
  }, [providers.data, q, tab]);

  const reset = () => {
    setPicked(null);
    setQ("");
    setCreds({});
    setErrs({});
    setF({ name: "", environment: "test", priority: "100", weight: "1", secureMode: "required", currencies: ["TRY"] });
  };
  const close = () => {
    reset();
    onClose();
  };

  const choose = (p: ProviderDef) => {
    setPicked(p);
    setF((s) => ({ ...s, name: p.name, currencies: p.currencies.includes("TRY") ? ["TRY"] : [p.currencies[0]] }));
    const d: Record<string, string> = {};
    p.credentialFields.forEach((c) => c.default && (d[c.key] = c.default));
    setCreds(d);
  };

  const submit = async () => {
    if (!picked) return;
    setBusy(true);
    setErrs({});
    try {
      const acc = await api<Account>(`${scope}/accounts`, {
        method: "POST",
        body: {
          providerCode: picked.code,
          name: f.name,
          environment: f.environment,
          credentials: creds,
          priority: Number(f.priority) || 100,
          weight: Number(f.weight) || 0,
          secureMode: f.secureMode,
          currencies: f.currencies,
        },
      });
      toast("ok", "Sanal POS eklendi. Şimdi komisyon oranlarını tanımlayın.");
      onCreated();
      close();
      router.push(href(`/accounts/${acc.id}?tab=commissions`));
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setErrs(e.fields);
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={close}
      wide
      title={picked ? `${picked.name} — hesap bilgileri` : "Sanal POS seçin"}
      footer={
        picked ? (
          <>
            <Button variant="secondary" onClick={() => setPicked(null)}>
              Geri
            </Button>
            <Button loading={busy} onClick={submit}>
              Kaydet
            </Button>
          </>
        ) : undefined
      }
    >
      {!picked ? (
        <div>
          <div className="mb-3 flex flex-wrap items-center gap-2">
            <div className="relative min-w-56 flex-1">
              <Search className="pointer-events-none absolute left-3 top-3 h-4 w-4 text-muted" />
              <Input className="!pl-9" placeholder="Banka veya ödeme kuruluşu ara..." value={q} onChange={(e) => setQ(e.target.value)} autoFocus />
            </div>
            {[["all", "Tümü"], ["bank", "Bankalar"], ["participation", "Katılım"], ["psp", "Ödeme Kuruluşları"], ["intl", "Uluslararası"]].map(([k, l]) => (
              <button key={k} onClick={() => setTab(k)} className={cn("rounded-full border px-3 py-1.5 text-xs font-semibold", tab === k ? "border-brand bg-brandsoft text-brand" : "border-line text-muted hover:bg-surface2")}>
                {l}
              </button>
            ))}
          </div>
          {providers.isLoading && <Loading />}
          <div className="grid gap-2.5 sm:grid-cols-2">
            {list.map((p) => (
              <button key={p.code} onClick={() => choose(p)} className="flex items-start gap-3 rounded-xl border border-line p-3 text-left transition hover:border-brand hover:bg-brandsoft/40">
                <ProviderAvatar name={p.name} color={p.color} />
                <div className="min-w-0">
                  <div className="truncate text-sm font-semibold">{p.name}</div>
                  <div className="mt-0.5 text-xs text-muted">
                    {GROUP_LABELS[p.group]} · {p.capabilities.length} işlem
                  </div>
                </div>
              </button>
            ))}
          </div>
          {providers.data && list.length === 0 && <div className="py-10 text-center text-sm text-muted">Sonuç bulunamadı</div>}
        </div>
      ) : (
        <div className="space-y-5">
          {picked.notes && picked.notes.length > 0 && (
            <Alert tone="info" title="Bilgi">
              <ul className="list-disc pl-4">
                {picked.notes.map((n, i) => (
                  <li key={i}>{n}</li>
                ))}
              </ul>
            </Alert>
          )}
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Hesap adı" error={errs.name}>
              <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
            </Field>
            <Field label="Ortam" hint="Test: bankanın test ortamı; Canlı: gerçek tahsilat">
              <Select value={f.environment} onChange={(e) => setF({ ...f, environment: e.target.value })}>
                <option value="test">Test</option>
                <option value="live">Canlı</option>
              </Select>
            </Field>
          </div>
          <div>
            <div className="mb-2 text-xs font-bold uppercase tracking-wide text-muted">Üye işyeri bilgileri</div>
            <div className="grid gap-4 sm:grid-cols-2">
              {picked.credentialFields.map((c) => (
                <Field key={c.key} label={c.label + (c.required ? " *" : "")} hint={c.help} error={errs["credentials." + c.key]} className={c.type === "text" && c.key.toLowerCase().includes("url") ? "sm:col-span-2" : ""}>
                  {c.type === "select" ? (
                    <Select value={creds[c.key] ?? c.default ?? ""} onChange={(e) => setCreds({ ...creds, [c.key]: e.target.value })}>
                      {c.options?.map((o) => (
                        <option key={o.value} value={o.value}>
                          {o.label}
                        </option>
                      ))}
                    </Select>
                  ) : (
                    <Input type={c.secret || c.type === "password" ? "password" : "text"} autoComplete="off" placeholder={c.placeholder} value={creds[c.key] ?? ""} onChange={(e) => setCreds({ ...creds, [c.key]: e.target.value })} invalid={!!errs["credentials." + c.key]} />
                  )}
                </Field>
              ))}
            </div>
            <p className="mt-2 text-xs text-muted">Kimlik bilgileriniz AES-256 ile şifrelenerek saklanır; panelde bir daha görüntülenmez.</p>
          </div>
          <div>
            <div className="mb-2 text-xs font-bold uppercase tracking-wide text-muted">Yönlendirme ayarları</div>
            <div className="grid gap-4 sm:grid-cols-3">
              <Field label="Öncelik" hint="Küçük değer önce denenir">
                <Input type="number" value={f.priority} onChange={(e) => setF({ ...f, priority: e.target.value })} />
              </Field>
              <Field label="Ağırlık" hint="Yük dengeleme oranı">
                <Input type="number" min={0} value={f.weight} onChange={(e) => setF({ ...f, weight: e.target.value })} />
              </Field>
              <Field label="3D Secure">
                <Select value={f.secureMode} onChange={(e) => setF({ ...f, secureMode: e.target.value })}>
                  <option value="required">Zorunlu</option>
                  <option value="optional">Opsiyonel</option>
                  <option value="off">Kapalı</option>
                </Select>
              </Field>
            </div>
          </div>
        </div>
      )}
    </Modal>
  );
}

// ---------------------------------------------------------------- Detay

export function AccountDetail({ id, initialTab }: { id: string; initialTab?: string }) {
  const { scope } = useNav();
  const href = useHref();
  const router = useRouter();
  const toast = useToast();
  const { data: a, error, isLoading, mutate } = useApi<Account>(`${scope}/accounts/${id}`);
  const providers = useApi<ListResp<ProviderDef>>("/api/v1/providers");
  const [tab, setTab] = useState(initialTab === "commissions" ? "commissions" : "general");
  const [verifying, setVerifying] = useState(false);
  const [del, setDel] = useState(false);

  if (isLoading) return <Loading />;
  if (error || !a) return <ErrorBox error={error} retry={() => mutate()} />;
  const def = providers.data?.data.find((p) => p.code === a.providerCode);

  const verify = async () => {
    setVerifying(true);
    try {
      const r = await api<{ ok: boolean; message: string }>(`${scope}/accounts/${id}/verify`, { method: "POST" });
      toast(r.ok ? "ok" : "err", r.message);
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setVerifying(false);
    }
  };
  const remove = async () => {
    try {
      await api(`${scope}/accounts/${id}`, { method: "DELETE" });
      toast("ok", "Sanal POS silindi");
      router.push(href("/accounts"));
    } catch (e) {
      toast("err", errText(e));
    }
  };
  const toggle = async (active: boolean) => {
    try {
      await api(`${scope}/accounts/${id}`, { method: "PATCH", body: { status: active ? "active" : "disabled" } });
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };

  return (
    <div>
      <div className="mb-4 text-sm">
        <Link href={href("/accounts")} className="text-muted hover:text-ink">
          ← Sanal POS Tanımları
        </Link>
      </div>
      <PageHeader
        title={a.name}
        desc={`${a.providerName} · ${a.environment === "live" ? "Canlı" : "Test"} ortamı`}
        actions={
          <>
            <Switch checked={a.status === "active"} onChange={toggle} label={a.status === "active" ? "Aktif" : "Pasif"} />
            <Button variant="secondary" loading={verifying} onClick={verify}>
              <ShieldCheck className="h-4 w-4" /> Bağlantıyı doğrula
            </Button>
            <Button variant="ghost" onClick={() => setDel(true)}>
              <Trash2 className="h-4 w-4 text-err" />
            </Button>
          </>
        }
      />
      {a.lastVerifyOk !== null && (
        <div className="mb-4">
          <Alert tone={a.lastVerifyOk ? "ok" : "err"} title={a.lastVerifyOk ? "Bağlantı doğrulandı" : "Bağlantı doğrulanamadı"}>
            {a.lastVerifyMessage} <span className="opacity-70">({dt(a.lastVerifiedAt)})</span>
          </Alert>
        </div>
      )}
      <div className="mb-6 flex gap-1 border-b border-line">
        {[["general", "Genel ve kimlik bilgileri"], ["commissions", "Komisyon oranları"], ["capabilities", "Desteklenen işlemler"]].map(([k, l]) => (
          <button key={k} onClick={() => setTab(k)} className={cn("-mb-px border-b-2 px-4 py-2.5 text-sm font-semibold", tab === k ? "border-brand text-brand" : "border-transparent text-muted hover:text-ink")}>
            {l}
            {k === "commissions" && a.rateCount === 0 && <span className="ml-1.5 inline-block h-2 w-2 rounded-full bg-warn" />}
          </button>
        ))}
      </div>
      {tab === "general" && def && <GeneralTab a={a} def={def} onSaved={() => mutate()} />}
      {tab === "commissions" && <CommissionEditor accountId={id} maxInstallment={def?.maxInstallment ?? 12} onSaved={() => mutate()} />}
      {tab === "capabilities" && (
        <Card>
          <h3 className="mb-3 text-sm font-bold">{a.providerName} — desteklenen işlemler</h3>
          <CapabilityGrid caps={a.capabilities} />
          {def?.notes && def.notes.length > 0 && (
            <div className="mt-4 space-y-1 border-t border-line pt-3 text-sm text-muted">
              {def.notes.map((n, i) => (
                <p key={i}>• {n}</p>
              ))}
            </div>
          )}
        </Card>
      )}
      <Modal
        open={del}
        onClose={() => setDel(false)}
        title="Sanal POS'u sil"
        footer={
          <>
            <Button variant="secondary" onClick={() => setDel(false)}>
              Vazgeç
            </Button>
            <Button variant="danger" onClick={remove}>
              Sil
            </Button>
          </>
        }
      >
        <p className="text-sm">
          <b>{a.name}</b> ve komisyon tanımları silinecek. Geçmiş işlemler korunur ancak bu hesap üzerinden iade/iptal yapılamaz. Bunun yerine hesabı <b>pasif</b> yapmanız önerilir.
        </p>
      </Modal>
    </div>
  );
}

function GeneralTab({ a, def, onSaved }: { a: Account; def: ProviderDef; onSaved: () => void }) {
  const { scope } = useNav();
  const toast = useToast();
  const [f, setF] = useState({ name: a.name, priority: String(a.priority), weight: String(a.weight), secureMode: a.secureMode, minAmount: String(a.minAmount / 100), maxAmount: a.maxAmount ? String(a.maxAmount / 100) : "" });
  const [creds, setCreds] = useState<Record<string, string>>(() => ({ ...a.credentials }));
  const [errs, setErrs] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  const save = async () => {
    setBusy(true);
    setErrs({});
    try {
      const min = Math.round(Number(f.minAmount.replace(",", ".") || 0) * 100);
      const max = f.maxAmount ? Math.round(Number(f.maxAmount.replace(",", ".")) * 100) : null;
      await api(`${scope}/accounts/${a.id}`, {
        method: "PATCH",
        body: { name: f.name, credentials: creds, priority: Number(f.priority), weight: Number(f.weight), secureMode: f.secureMode, minAmount: min, ...(max === null ? { clearMaxAmount: true } : { maxAmount: max }) },
      });
      toast("ok", "Değişiklikler kaydedildi");
      onSaved();
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setErrs(e.fields);
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card>
        <h3 className="mb-4 text-sm font-bold">Üye işyeri bilgileri</h3>
        <div className="space-y-4">
          {def.credentialFields.map((c) => (
            <Field key={c.key} label={c.label + (c.required ? " *" : "")} hint={c.secret ? "Değiştirmek için yeni değer girin; boş bırakırsanız mevcut değer korunur." : c.help} error={errs["credentials." + c.key]}>
              {c.type === "select" ? (
                <Select value={creds[c.key] ?? c.default ?? ""} onChange={(e) => setCreds({ ...creds, [c.key]: e.target.value })}>
                  {c.options?.map((o) => (
                    <option key={o.value} value={o.value}>
                      {o.label}
                    </option>
                  ))}
                </Select>
              ) : (
                <Input type={c.secret ? "password" : "text"} autoComplete="off" value={creds[c.key] ?? ""} placeholder={c.secret && creds[c.key] ? "" : c.placeholder} onChange={(e) => setCreds({ ...creds, [c.key]: e.target.value })} />
              )}
            </Field>
          ))}
        </div>
      </Card>
      <Card>
        <h3 className="mb-4 text-sm font-bold">Yönlendirme ve limitler</h3>
        <div className="space-y-4">
          <Field label="Hesap adı" error={errs.name}>
            <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
          </Field>
          <div className="grid grid-cols-2 gap-4">
            <Field label="Öncelik" hint="Küçük değer önce denenir">
              <Input type="number" value={f.priority} onChange={(e) => setF({ ...f, priority: e.target.value })} />
            </Field>
            <Field label="Ağırlık" hint="0 = yük dengelemeye katılmaz">
              <Input type="number" min={0} value={f.weight} onChange={(e) => setF({ ...f, weight: e.target.value })} />
            </Field>
          </div>
          <Field label="3D Secure politikası">
            <Select value={f.secureMode} onChange={(e) => setF({ ...f, secureMode: e.target.value as Account["secureMode"] })}>
              <option value="required">Zorunlu — yalnızca 3D'li işlemler</option>
              <option value="optional">Opsiyonel — 3D ve 3D'siz</option>
              <option value="off">Kapalı — yalnızca 3D'siz</option>
            </Select>
          </Field>
          <div className="grid grid-cols-2 gap-4">
            <Field label="Alt limit (₺)">
              <Input inputMode="decimal" value={f.minAmount} onChange={(e) => setF({ ...f, minAmount: e.target.value })} />
            </Field>
            <Field label="Üst limit (₺)" hint="Boş = sınırsız">
              <Input inputMode="decimal" value={f.maxAmount} onChange={(e) => setF({ ...f, maxAmount: e.target.value })} />
            </Field>
          </div>
          <div className="flex justify-end pt-2">
            <Button loading={busy} onClick={save}>
              Kaydet
            </Button>
          </div>
        </div>
      </Card>
    </div>
  );
}

// ---------------------------------------------------------------- Komisyon matrisi

type Col = { key: string; label: string; cardType: Rate["cardType"]; origin: Rate["origin"] };
const COLS: Col[] = [
  { key: "credit-domestic", label: "Kredi · Yurt içi", cardType: "credit", origin: "domestic" },
  { key: "credit-foreign", label: "Kredi · Yurt dışı", cardType: "credit", origin: "foreign" },
  { key: "debit-domestic", label: "Banka kartı · Yurt içi", cardType: "debit", origin: "domestic" },
  { key: "debit-foreign", label: "Banka kartı · Yurt dışı", cardType: "debit", origin: "foreign" },
];

export function CommissionEditor({ accountId, maxInstallment, onSaved }: { accountId: string; maxInstallment: number; onSaved: () => void }) {
  const { scope } = useNav();
  const toast = useToast();
  const { data, isLoading, error, mutate } = useApi<ListResp<Rate>>(`${scope}/accounts/${accountId}/commissions`);
  const [cells, setCells] = useState<Record<string, string>>({});
  const [payout, setPayout] = useState<Record<string, string>>({});
  const [fixed, setFixed] = useState("0");
  const [loaded, setLoaded] = useState(false);
  const [extra, setExtra] = useState<Rate[]>([]); // ön ödemeli gibi UI'da olmayan satırlar korunur
  const [busy, setBusy] = useState(false);
  const [bulk, setBulk] = useState({ step: "0" });

  if (data && !loaded) {
    const c: Record<string, string> = {};
    const p: Record<string, string> = {};
    const ex: Rate[] = [];
    let fx = 0;
    for (const r of data.data) {
      const col = COLS.find((x) => x.cardType === r.cardType && x.origin === r.origin);
      if (!col) {
        ex.push(r);
        continue;
      }
      c[`${col.key}:${r.installment}`] = String(r.rate).replace(".", ",");
      p[col.key] = String(r.payoutDays);
      fx = r.fixedFee;
    }
    setCells(c);
    setPayout(p);
    setFixed((fx / 100).toFixed(2).replace(".", ","));
    setExtra(ex);
    setLoaded(true);
  }

  const rows = Array.from({ length: maxInstallment }, (_, i) => i + 1);
  const setCell = (col: string, n: number, v: string) => setCells((s) => ({ ...s, [`${col}:${n}`]: v.replace(/[^0-9.,]/g, "") }));

  const fillDown = (col: string) => {
    const base = cells[`${col}:1`];
    if (!base) return toast("err", "Önce tek çekim oranını girin");
    const step = Number((bulk.step || "0").replace(",", ".")) || 0;
    const b = Number(base.replace(",", "."));
    setCells((s) => {
      const n = { ...s };
      rows.forEach((r) => (n[`${col}:${r}`] = (b + step * (r - 1)).toFixed(2).replace(".", ",")));
      return n;
    });
  };
  const copyColumn = (from: string, to: string) =>
    setCells((s) => {
      const n = { ...s };
      rows.forEach((r) => {
        const v = s[`${from}:${r}`];
        if (v !== undefined) n[`${to}:${r}`] = v;
      });
      return n;
    });
  const clearAll = () => setCells({});

  const save = async () => {
    const fee = Math.round(Number((fixed || "0").replace(",", ".")) * 100);
    const rates: Rate[] = [];
    for (const col of COLS) {
      for (const n of rows) {
        const raw = cells[`${col.key}:${n}`];
        if (raw === undefined || raw.trim() === "") continue;
        const v = Number(raw.replace(",", "."));
        if (!Number.isFinite(v) || v < 0 || v > 100) return toast("err", `${col.label} / ${n}. taksit için geçersiz oran`);
        rates.push({ cardType: col.cardType, origin: col.origin, installment: n, rate: v, fixedFee: Number.isFinite(fee) ? fee : 0, payoutDays: Number(payout[col.key] || 0) });
      }
    }
    setBusy(true);
    try {
      await api(`${scope}/accounts/${accountId}/commissions`, { method: "PUT", body: { rates: [...rates, ...extra] } });
      toast("ok", `${rates.length + extra.length} komisyon satırı kaydedildi`);
      await mutate();
      onSaved();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  if (isLoading) return <Loading />;
  if (error) return <ErrorBox error={error} retry={() => mutate()} />;

  return (
    <div className="space-y-4">
      <Alert tone="info" title="Komisyon tablosu nasıl çalışır?">
        Hücreye yüzde oranı girin (ör. <b>1,95</b>). <b>Boş bırakılan hücre = bu POS o kart türü / taksit için kapalıdır</b>; yönlendirme motoru bu POS&apos;u o ödeme için aday listesine almaz. Tablo tamamen boşsa tüm taksitler açık kabul edilir. En ucuz komisyon yönlendirmesi bu oranları kullanır.
      </Alert>
      <Card pad={false} className="overflow-hidden">
        <Table>
          <thead>
            <tr>
              <Th>Taksit</Th>
              {COLS.map((c) => (
                <Th key={c.key}>{c.label} (%)</Th>
              ))}
            </tr>
          </thead>
          <tbody>
            <tr className="bg-surface2/60">
              <Td className="text-xs font-semibold text-muted">Valör (gün)</Td>
              {COLS.map((c) => (
                <Td key={c.key}>
                  <Input className="!h-8 !w-24" inputMode="numeric" value={payout[c.key] ?? ""} placeholder="1" onChange={(e) => setPayout({ ...payout, [c.key]: e.target.value.replace(/\D/g, "") })} />
                </Td>
              ))}
            </tr>
            {rows.map((n) => (
              <tr key={n}>
                <Td className="font-semibold">{n === 1 ? "Tek çekim" : `${n} taksit`}</Td>
                {COLS.map((c) => (
                  <Td key={c.key}>
                    <Input className="!h-8 !w-24" inputMode="decimal" placeholder="—" value={cells[`${c.key}:${n}`] ?? ""} onChange={(e) => setCell(c.key, n, e.target.value)} />
                  </Td>
                ))}
              </tr>
            ))}
          </tbody>
        </Table>
      </Card>
      <Card>
        <div className="grid gap-4 md:grid-cols-3">
          <Field label="Sabit işlem ücreti (₺)" hint="Her işlem için komisyona eklenir">
            <Input inputMode="decimal" value={fixed} onChange={(e) => setFixed(e.target.value)} />
          </Field>
          <Field label="Taksit başına artış (puan)" hint="Toplu doldururken her taksit için eklenir">
            <Input inputMode="decimal" value={bulk.step} onChange={(e) => setBulk({ step: e.target.value })} />
          </Field>
          <div className="flex flex-wrap items-end gap-2">
            {COLS.map((c) => (
              <Button key={c.key} variant="secondary" size="sm" onClick={() => fillDown(c.key)} title="Tek çekim oranından başlayarak tüm taksitleri doldurur">
                Doldur: {c.label.split(" · ").join(" ")}
              </Button>
            ))}
          </div>
        </div>
        <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-line pt-4">
          <div className="flex flex-wrap gap-2">
            <Button variant="ghost" size="sm" onClick={() => copyColumn("credit-domestic", "debit-domestic")}>
              Kredi yurt içi → Banka kartı yurt içi kopyala
            </Button>
            <Button variant="ghost" size="sm" onClick={() => copyColumn("credit-domestic", "credit-foreign")}>
              Yurt içi → yurt dışı kopyala
            </Button>
            <Button variant="ghost" size="sm" onClick={clearAll}>
              Tümünü temizle
            </Button>
          </div>
          <Button loading={busy} onClick={save}>
            Komisyonları kaydet
          </Button>
        </div>
      </Card>
      <p className="text-xs text-muted">Ön ödemeli kartlar, ayrıca tanımlanmadıkça banka kartı oranlarını kullanır.</p>
      <p className="hidden">{money(0)}</p>
    </div>
  );
}
