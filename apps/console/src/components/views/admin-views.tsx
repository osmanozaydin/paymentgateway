"use client";
import { Building2, KeyRound, Plus, Search, ShieldCheck, Upload, Users } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useMemo, useState, type ReactNode } from "react";
import { ApiError, api, dt, isoDay, money, useApi } from "@/lib/client";
import type { ListResp, Merchant, ProviderDef, Report } from "@/lib/types";
import { ALL_CAPS, CAP_LABELS, GROUP_LABELS, ProviderAvatar } from "../capabilities";
import { ScopeProvider, useHref, useNav } from "../shell";
import { Alert, Badge, Button, Card, Code, EmptyState, ErrorBox, Field, Input, KV, Loading, Modal, PageHeader, Pagination, Select, Table, Td, Th, Tabs, cn, errText, useToast } from "../ui";

// ---------------------------------------------------------------- Üye işyerleri

const M_STATUS: Record<string, [string, "ok" | "warn" | "err"]> = { active: ["Aktif", "ok"], pending: ["Onay bekliyor", "warn"], suspended: ["Askıda", "err"] };
const LIMIT = 25;

export function MerchantsView() {
  const href = useHref();
  const [q, setQ] = useState("");
  const [applied, setApplied] = useState("");
  const [status, setStatus] = useState("");
  const [offset, setOffset] = useState(0);
  const qs = new URLSearchParams({ limit: String(LIMIT), offset: String(offset), ...(applied ? { q: applied } : {}), ...(status ? { status } : {}) });
  const { data, error, isLoading, mutate } = useApi<{ data: Merchant[]; total: number }>(`/api/v1/admin/merchants?${qs}`);

  return (
    <div>
      <PageHeader title="Üye İşyerleri" desc="Kayıtlı müşteriler. Yeni kayıtlar onay bekler; onayladığınızda canlı mod açılır." />
      <Card className="mb-4">
        <form className="flex flex-wrap items-end gap-3" onSubmit={(e) => { e.preventDefault(); setOffset(0); setApplied(q.trim()); }}>
          <Field label="Ara" className="min-w-64 flex-1"><div className="relative"><Search className="pointer-events-none absolute left-3 top-3 h-4 w-4 text-muted" /><Input className="!pl-9" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Ad, unvan, e-posta, vergi no" /></div></Field>
          <Field label="Durum"><Select value={status} onChange={(e) => { setStatus(e.target.value); setOffset(0); }}><option value="">Tümü</option><option value="pending">Onay bekleyen</option><option value="active">Aktif</option><option value="suspended">Askıda</option></Select></Field>
          <Button type="submit">Ara</Button>
        </form>
      </Card>
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && <EmptyState icon={<Building2 className="h-6 w-6" />} title="Üye işyeri bulunamadı" />}
        {data && data.data.length > 0 && (
          <>
            <Table>
              <thead><tr><Th>Firma</Th><Th>İletişim</Th><Th>Vergi no</Th><Th>Durum</Th><Th>Canlı mod</Th><Th>Kayıt</Th></tr></thead>
              <tbody>
                {data.data.map((m) => (
                  <tr key={m.id} className="hover:bg-surface2">
                    <Td><Link href={href(`/merchants/${m.id}`)} className="font-semibold text-brand">{m.name}</Link><div className="text-xs text-muted">{m.legalName || m.id}</div></Td>
                    <Td className="text-muted">{m.email || "—"}</Td>
                    <Td className="text-muted">{m.taxNumber || "—"}</Td>
                    <Td><Badge tone={M_STATUS[m.status][1]}>{M_STATUS[m.status][0]}</Badge></Td>
                    <Td>{m.liveEnabled ? <Badge tone="ok">Açık</Badge> : <span className="text-xs text-muted">Kapalı</span>}</Td>
                    <Td className="text-muted">{dt(m.createdAt)}</Td>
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

// ---------------------------------------------------------------- Üye işyeri detay çerçevesi

export function MerchantFrame({ mid, children }: { mid: string; children: ReactNode }) {
  const path = usePathname();
  const { prefix } = useNav();
  const { data: m, error } = useApi<Merchant>(`/api/v1/admin/merchants/${mid}`);
  const base = `/merchants/${mid}`;
  const tabs = [
    ["", "Özet"],
    ["accounts", "Sanal POS"],
    ["routing", "Yönlendirme"],
    ["risk", "Risk"],
    ["payments", "İşlemler"],
    ["recurring", "Tekrarlayan"],
    ["cards", "Kayıtlı kartlar"],
    ["reports", "Raporlar"],
    ["subscription", "Abonelik"],
    ["keys", "API anahtarları"],
    ["webhooks", "Webhook'lar"],
  ] as const;
  const seg = path.replace(prefix + base, "").split("/")[1] ?? "";
  return (
    <ScopeProvider scope={`/api/v1/admin/merchants/${mid}`} base={base}>
      <div className="mb-2 text-sm"><Link href={prefix + "/merchants"} className="text-muted hover:text-ink">← Üye işyerleri</Link></div>
      {error && <ErrorBox error={error} />}
      {m && (
        <div className="mb-4 flex flex-wrap items-center gap-3">
          <h1 className="text-[22px] font-bold tracking-tight">{m.name}</h1>
          <Badge tone={M_STATUS[m.status][1]}>{M_STATUS[m.status][0]}</Badge>
          {m.liveEnabled ? <Badge tone="ok">Canlı mod açık</Badge> : <Badge>Canlı mod kapalı</Badge>}
        </div>
      )}
      <Tabs current={seg} items={tabs.map(([k, l]) => ({ key: k, label: l, href: prefix + base + (k ? "/" + k : "") }))} />
      {children}
    </ScopeProvider>
  );
}

export function MerchantOverview({ mid }: { mid: string }) {
  const toast = useToast();
  const { data: m, error, isLoading, mutate } = useApi<Merchant>(`/api/v1/admin/merchants/${mid}`);
  const to = isoDay(new Date());
  const from = isoDay(new Date(Date.now() - 29 * 86400_000));
  const rep = useApi<Report>(`/api/v1/admin/merchants/${mid}/reports/summary?from=${from}&to=${to}`);
  const members = useApi<{ data: { userId: string; email: string; name: string; role: string; mfaEnabled: boolean }[] }>(m ? `/sso/admin/tenants/${m.tenantId}/members` : null);
  const [busy, setBusy] = useState("");

  const setStatus = async (status: string, liveEnabled: boolean, label: string) => {
    if (!confirm(`${label} işlemi uygulansın mı?`)) return;
    setBusy(label);
    try {
      await api(`/api/v1/admin/merchants/${mid}/status`, { method: "POST", body: { status, liveEnabled } });
      toast("ok", `${label} tamamlandı`);
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy("");
    }
  };

  if (isLoading) return <Loading />;
  if (error || !m) return <ErrorBox error={error} />;
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      <Card>
        <h3 className="mb-3 text-sm font-bold">Firma bilgileri</h3>
        <KV items={[["Görünen ad", m.name], ["Ticari unvan", m.legalName || "—"], ["Vergi dairesi", m.taxOffice || "—"], ["Vergi no / TCKN", m.taxNumber || "—"], ["E-posta", m.email || "—"], ["Telefon", m.phone || "—"], ["Web sitesi", m.website || "—"], ["Kayıt", dt(m.createdAt)], ["Üye işyeri no", <Code key="i">{m.id}</Code>], ["SSO hesap no", <Code key="t">{m.tenantId}</Code>]]} />
      </Card>
      <div className="space-y-4">
        <Card>
          <h3 className="mb-3 text-sm font-bold">Hesap durumu</h3>
          <div className="flex flex-wrap gap-2">
            {m.status !== "active" && <Button loading={busy === "Onayla"} onClick={() => setStatus("active", true, "Onayla")}><ShieldCheck className="h-4 w-4" /> Onayla ve canlı modu aç</Button>}
            {m.status === "active" && !m.liveEnabled && <Button loading={busy === "Canlı modu aç"} onClick={() => setStatus("active", true, "Canlı modu aç")}>Canlı modu aç</Button>}
            {m.status === "active" && m.liveEnabled && <Button variant="secondary" loading={busy === "Canlı modu kapat"} onClick={() => setStatus("active", false, "Canlı modu kapat")}>Canlı modu kapat</Button>}
            {m.status !== "suspended" && <Button variant="danger" loading={busy === "Askıya al"} onClick={() => setStatus("suspended", false, "Askıya al")}>Askıya al</Button>}
            {m.status !== "pending" && <Button variant="ghost" onClick={() => setStatus("pending", false, "Onay bekliyor durumuna al")}>Beklemeye al</Button>}
          </div>
          <p className="mt-3 text-xs text-muted">Askıya alınan hesabın API anahtarları ve ödeme alma işlemleri hemen durdurulur.</p>
        </Card>
        <Card>
          <h3 className="mb-3 text-sm font-bold">Son 30 gün</h3>
          {rep.data ? <KV items={[["İşlem", rep.data.summary.count], ["Başarı oranı", `%${rep.data.summary.successRate.toFixed(1)}`], ["Brüt ciro", money(rep.data.summary.grossVolume)], ["Komisyon", money(rep.data.summary.commission)]]} /> : <Loading />}
        </Card>
        <Card>
          <h3 className="mb-3 text-sm font-bold">Ekip</h3>
          {members.data?.data.map((u) => <div key={u.userId} className="flex items-center justify-between border-b border-line py-2 text-sm last:border-0"><div><div className="font-semibold">{u.name || u.email}</div><div className="text-xs text-muted">{u.email}</div></div><div className="flex gap-1.5"><Badge tone="brand">{u.role}</Badge>{u.mfaEnabled && <Badge tone="ok">MFA</Badge>}</div></div>)}
          {members.data && members.data.data.length === 0 && <div className="text-sm text-muted">Üye yok</div>}
        </Card>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- Personel

interface StaffUser { id: string; email: string; name: string; status: string; platformRoles: string[]; mfaEnabled: boolean; lastLoginAt: string | null; createdAt: string }
const PLATFORM_ROLES = [
  ["super_admin", "Süper yönetici", "Tüm yetkiler; personel rollerini yönetir"],
  ["admin", "Yönetici", "Üye işyeri onayı, POS/yönlendirme yönetimi, BIN, denetim"],
  ["support", "Destek", "Üye işyeri ve işlemleri görüntüleme"],
  ["finance", "Finans", "Tüm işlemleri, raporları görme; iade/iptal"],
] as const;

export function UsersView() {
  const toast = useToast();
  const [q, setQ] = useState("");
  const [staffOnly, setStaffOnly] = useState(true);
  const { data, error, isLoading, mutate } = useApi<{ data: StaffUser[]; total: number }>(`/sso/admin/users?limit=100&staff=${staffOnly ? 1 : 0}${q ? `&q=${encodeURIComponent(q)}` : ""}`);
  const [creating, setCreating] = useState(false);
  const [f, setF] = useState({ email: "", name: "", password: "", roles: ["support"] as string[] });
  const [temp, setTemp] = useState<{ email: string; password: string } | null>(null);
  const [edit, setEdit] = useState<StaffUser | null>(null);
  const [busy, setBusy] = useState(false);

  const create = async () => {
    setBusy(true);
    try {
      const r = await api<{ user: StaffUser; temporaryPassword: string }>("/sso/admin/users", { method: "POST", body: { email: f.email, name: f.name, password: f.password || undefined, platformRoles: f.roles } });
      if (r.temporaryPassword) setTemp({ email: r.user.email, password: r.temporaryPassword });
      setCreating(false);
      setF({ email: "", name: "", password: "", roles: ["support"] });
      await mutate();
      toast("ok", "Kullanıcı oluşturuldu");
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };
  const patch = async (u: StaffUser, body: object, msg: string) => {
    try {
      await api(`/sso/admin/users/${u.id}`, { method: "PATCH", body });
      toast("ok", msg);
      await mutate();
      setEdit(null);
    } catch (e) {
      toast("err", errText(e));
    }
  };
  const reset = async (u: StaffUser) => {
    if (!confirm(`${u.email} için geçici parola üretilsin mi? Tüm oturumları kapanır.`)) return;
    try {
      const r = await api<{ temporaryPassword: string }>(`/sso/admin/users/${u.id}/reset-password`, { method: "POST" });
      setTemp({ email: u.email, password: r.temporaryPassword });
    } catch (e) {
      toast("err", errText(e));
    }
  };

  return (
    <div>
      <PageHeader title="Personel ve Roller" desc="Yönetim paneline erişen platform personeli. Yönetici hesapları için iki adımlı doğrulama zorunludur." actions={<Button onClick={() => setCreating(true)}><Plus className="h-4 w-4" /> Kullanıcı ekle</Button>} />
      <Card className="mb-4">
        <div className="flex flex-wrap items-end gap-3">
          <Field label="Ara" className="min-w-64 flex-1"><Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="E-posta veya ad" /></Field>
          <Select className="!w-56" value={staffOnly ? "1" : "0"} onChange={(e) => setStaffOnly(e.target.value === "1")}><option value="1">Yalnızca personel</option><option value="0">Tüm kullanıcılar</option></Select>
        </div>
      </Card>
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && <EmptyState icon={<Users className="h-6 w-6" />} title="Kullanıcı bulunamadı" />}
        {data && data.data.length > 0 && (
          <Table>
            <thead><tr><Th>Kullanıcı</Th><Th>Roller</Th><Th>MFA</Th><Th>Durum</Th><Th>Son giriş</Th><Th /></tr></thead>
            <tbody>
              {data.data.map((u) => (
                <tr key={u.id}>
                  <Td><div className="font-semibold">{u.name || "—"}</div><div className="text-xs text-muted">{u.email}</div></Td>
                  <Td><div className="flex flex-wrap gap-1">{u.platformRoles.length ? u.platformRoles.map((r) => <Badge key={r} tone="brand">{r}</Badge>) : <span className="text-xs text-muted">müşteri</span>}</div></Td>
                  <Td>{u.mfaEnabled ? <Badge tone="ok">Açık</Badge> : <Badge tone={u.platformRoles.length ? "warn" : "neutral"}>Kapalı</Badge>}</Td>
                  <Td>{u.status === "active" ? <Badge tone="ok">Aktif</Badge> : <Badge tone="err">Devre dışı</Badge>}</Td>
                  <Td className="text-muted">{dt(u.lastLoginAt)}</Td>
                  <Td className="text-right"><Button variant="secondary" size="sm" onClick={() => setEdit(u)}>Yönet</Button></Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>

      <Modal open={creating} onClose={() => setCreating(false)} title="Kullanıcı ekle" footer={<><Button variant="secondary" onClick={() => setCreating(false)}>Vazgeç</Button><Button loading={busy} onClick={create}>Oluştur</Button></>}>
        <div className="space-y-4">
          <Field label="E-posta"><Input type="email" value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} /></Field>
          <Field label="Ad soyad"><Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
          <Field label="Parola (opsiyonel)" hint="Boş bırakılırsa güçlü bir geçici parola üretilir; ilk girişte değiştirilmesi zorunlu olur."><Input type="password" autoComplete="new-password" value={f.password} onChange={(e) => setF({ ...f, password: e.target.value })} /></Field>
          <RoleChecks value={f.roles} onChange={(roles) => setF({ ...f, roles })} />
        </div>
      </Modal>
      {edit && (
        <Modal open onClose={() => setEdit(null)} title={edit.email} footer={<Button variant="secondary" onClick={() => setEdit(null)}>Kapat</Button>}>
          <div className="space-y-5">
            <RoleChecks value={edit.platformRoles} onChange={(roles) => setEdit({ ...edit, platformRoles: roles })} />
            <Button onClick={() => patch(edit, { platformRoles: edit.platformRoles }, "Roller güncellendi")}>Rolleri kaydet</Button>
            <div className="flex flex-wrap gap-2 border-t border-line pt-4">
              <Button variant="secondary" size="sm" onClick={() => reset(edit)}><KeyRound className="h-3.5 w-3.5" /> Parolayı sıfırla</Button>
              {edit.mfaEnabled && <Button variant="secondary" size="sm" onClick={async () => { if (confirm("MFA sıfırlansın mı?")) { try { await api(`/sso/admin/users/${edit.id}/reset-mfa`, { method: "POST" }); toast("ok", "MFA sıfırlandı"); mutate(); setEdit(null); } catch (e) { toast("err", errText(e)); } } }}>MFA'yı sıfırla</Button>}
              {edit.status === "active" ? <Button variant="danger" size="sm" onClick={() => patch(edit, { status: "disabled" }, "Kullanıcı devre dışı bırakıldı")}>Devre dışı bırak</Button> : <Button size="sm" onClick={() => patch(edit, { status: "active" }, "Kullanıcı etkinleştirildi")}>Etkinleştir</Button>}
            </div>
          </div>
        </Modal>
      )}
      <Modal open={!!temp} onClose={() => setTemp(null)} title="Geçici parola" footer={<Button onClick={() => setTemp(null)}>Tamam</Button>}>
        {temp && <div className="space-y-3"><Alert tone="warn" title="Yalnızca şimdi görüntülenir">Kullanıcı ilk girişte parolayı değiştirmek zorundadır.</Alert><div className="text-sm">{temp.email}</div><div className="rounded-xl border border-line bg-surface2 p-3 font-mono text-sm">{temp.password}</div></div>}
      </Modal>
    </div>
  );
}

function RoleChecks({ value, onChange }: { value: string[]; onChange: (v: string[]) => void }) {
  return (
    <div>
      <div className="mb-2 text-xs font-semibold uppercase tracking-wide text-muted">Platform rolleri</div>
      <div className="space-y-2">
        {PLATFORM_ROLES.map(([k, l, d]) => (
          <label key={k} className={cn("flex cursor-pointer items-start gap-3 rounded-xl border p-3", value.includes(k) ? "border-brand bg-brandsoft/40" : "border-line")}>
            <input type="checkbox" className="mt-1 accent-[var(--brand)]" checked={value.includes(k)} onChange={(e) => onChange(e.target.checked ? [...value, k] : value.filter((x) => x !== k))} />
            <span><span className="text-sm font-semibold">{l}</span><span className="block text-xs text-muted">{d}</span></span>
          </label>
        ))}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- Sağlayıcı kataloğu

export function ProvidersView() {
  const { data, error, isLoading } = useApi<ListResp<ProviderDef>>("/api/v1/providers");
  const [tab, setTab] = useState("all");
  const list = useMemo(() => (data?.data ?? []).filter((p) => tab === "all" || p.group === tab), [data, tab]);
  return (
    <div>
      <PageHeader title="Sağlayıcı Kataloğu" desc="Platformun bağlanabildiği tüm banka ve ödeme kuruluşları ile desteklenen işlem türleri." />
      <div className="mb-4 flex gap-2">
        {[["all", "Tümü"], ["bank", "Bankalar"], ["participation", "Katılım"], ["psp", "Ödeme Kuruluşları"], ["intl", "Uluslararası"]].map(([k, l]) => <button key={k} onClick={() => setTab(k)} className={cn("rounded-full border px-3 py-1.5 text-xs font-semibold", tab === k ? "border-brand bg-brandsoft text-brand" : "border-line text-muted")}>{l}</button>)}
        <span className="ml-auto text-sm text-muted">{list.length} sağlayıcı</span>
      </div>
      {isLoading && <Loading />}
      {error && <ErrorBox error={error} />}
      {data && (
        <Card pad={false} className="overflow-hidden">
          <div className="scroll-thin overflow-x-auto">
            <table className="w-full min-w-[1100px] text-left text-sm">
              <thead><tr><Th>Sağlayıcı</Th><Th>Protokol</Th>{ALL_CAPS.map((c) => <Th key={c} className="text-center !px-2"><span className="block w-16 whitespace-normal leading-tight">{CAP_LABELS[c]}</span></Th>)}<Th>Alanlar</Th></tr></thead>
              <tbody>
                {list.map((p) => (
                  <tr key={p.code} className="hover:bg-surface2">
                    <Td><div className="flex items-center gap-3"><ProviderAvatar name={p.name} color={p.color} size={32} /><div><div className="font-semibold">{p.name}</div><div className="text-xs text-muted">{GROUP_LABELS[p.group]}</div></div></div></Td>
                    <Td className="text-muted">{p.family}</Td>
                    {ALL_CAPS.map((c) => <Td key={c} className="text-center !px-2">{p.capabilities.includes(c) ? <span className="text-ok">●</span> : <span className="text-muted/40">–</span>}</Td>)}
                    <Td className="text-xs text-muted">{p.credentialFields.filter((f) => f.required).map((f) => f.key).join(", ")}</Td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- BIN

export function BinsView() {
  const toast = useToast();
  const stats = useApi<{ total: number }>("/api/v1/admin/bins/stats");
  const [bin, setBin] = useState("");
  const [info, setInfo] = useState<Record<string, unknown> | null>(null);
  const [busy, setBusy] = useState(false);

  const lookup = async () => {
    try {
      setInfo(await api(`/api/v1/bins/${bin.replace(/\D/g, "")}`));
    } catch (e) {
      toast("err", errText(e));
    }
  };
  const upload = async (file: File) => {
    setBusy(true);
    try {
      const r = await api<{ imported: number; total: number }>("/api/v1/admin/bins/import", { method: "POST", body: await file.text(), headers: { "Content-Type": "text/csv" } });
      toast("ok", `${r.imported} BIN içe aktarıldı (toplam ${r.total})`);
      await stats.mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div>
      <PageHeader title="BIN Veritabanı" desc="Kartın hangi bankaya ait olduğunu, türünü (kredi/banka) ve markasını çözen veri. Yönlendirme ve komisyon hesabı bu veriye dayanır." />
      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <div className="text-xs font-semibold uppercase text-muted">Kayıtlı BIN</div>
          <div className="mt-1 text-3xl font-bold">{stats.data ? stats.data.total.toLocaleString("tr-TR") : "…"}</div>
          <p className="mt-2 text-sm text-muted">Başlangıç verisi açık kaynak Türkiye BIN listesidir ve eksik olabilir. Daha doğru yönlendirme için bankalardan/BKM&apos;den aldığınız güncel BIN listesini CSV olarak yükleyin.</p>
          <div className="mt-4">
            <label className="inline-flex h-10 cursor-pointer items-center gap-2 rounded-xl border border-line bg-surface px-4 text-sm font-semibold hover:bg-surface2">
              <Upload className="h-4 w-4" /> {busy ? "Yükleniyor..." : "CSV içe aktar"}
              <input type="file" accept=".csv,text/csv" className="hidden" disabled={busy} onChange={(e) => e.target.files?.[0] && upload(e.target.files[0])} />
            </label>
          </div>
          <p className="mt-3 text-xs text-muted">Sütunlar: <Code>bin</Code>, <Code>brand</Code>, <Code>type</Code> (credit/debit/prepaid), <Code>issuer</Code>; opsiyonel <Code>family</Code>, <Code>country</Code>, <Code>issuer_key</Code>. BIN 6–8 hane olabilir.</p>
        </Card>
        <Card>
          <h3 className="mb-3 text-sm font-bold">BIN sorgula</h3>
          <div className="flex gap-2"><Input inputMode="numeric" maxLength={8} placeholder="540667" value={bin} onChange={(e) => setBin(e.target.value)} /><Button onClick={lookup}>Sorgula</Button></div>
          {info && <pre className="scroll-thin mt-4 overflow-auto rounded-xl bg-surface2 p-3 text-xs">{JSON.stringify(info, null, 2)}</pre>}
        </Card>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- Denetim günlüğü

interface AuditRec { id: number; actorEmail: string; actorRole: string; merchantId: string; action: string; entity: string; entityId: string; meta: Record<string, unknown>; ip: string; createdAt: string }
export function AuditView() {
  const [action, setAction] = useState("");
  const { data, error, isLoading } = useApi<{ data: AuditRec[] }>(`/api/v1/admin/audit-logs?limit=100${action ? `&action=${encodeURIComponent(action)}` : ""}`);
  return (
    <div>
      <PageHeader title="Denetim Günlüğü" desc="Hassas işlemlerin (anahtar, hesap, komisyon, onay, iade vb.) kaydı." />
      <Card className="mb-4"><Field label="İşlem türü filtresi" hint="Örn: api_key, provider_account, payment, merchant"><Input value={action} onChange={(e) => setAction(e.target.value)} placeholder="ör. payment.refund" /></Field></Card>
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} />}
        {data && (
          <Table>
            <thead><tr><Th>Zaman</Th><Th>Kullanıcı</Th><Th>İşlem</Th><Th>Kayıt</Th><Th>Üye işyeri</Th><Th>IP</Th><Th>Detay</Th></tr></thead>
            <tbody>
              {data.data.map((r) => (
                <tr key={r.id}>
                  <Td className="whitespace-nowrap text-muted">{dt(r.createdAt, true)}</Td>
                  <Td><div className="text-sm">{r.actorEmail || "—"}</div><div className="text-xs text-muted">{r.actorRole}</div></Td>
                  <Td><Code>{r.action}</Code></Td>
                  <Td className="text-xs text-muted">{r.entity} {r.entityId}</Td>
                  <Td className="text-xs text-muted">{r.merchantId || "—"}</Td>
                  <Td className="text-xs text-muted">{r.ip}</Td>
                  <Td className="max-w-[240px] truncate font-mono text-xs text-muted">{Object.keys(r.meta ?? {}).length ? JSON.stringify(r.meta) : ""}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
    </div>
  );
}

// ---------------------------------------------------------------- Sistem

interface AuthEvent { id: number; userId: string; event: string; ip: string; createdAt: string; meta: Record<string, unknown> }
export function SystemView() {
  const toast = useToast();
  const health = useApi<{ status: string; providers: number }>("/api/healthz");
  const events = useApi<{ data: AuthEvent[] }>("/sso/admin/events?limit=40");
  const [busy, setBusy] = useState(false);
  const rotate = async () => {
    if (!confirm("Yeni bir imzalama anahtarı üretilsin mi? Eski anahtar mevcut tokenlar için JWKS'te kalır.")) return;
    setBusy(true);
    try {
      await api("/sso/admin/keys/rotate", { method: "POST" });
      toast("ok", "İmzalama anahtarı yenilendi");
    } catch (e) {
      toast("err", e instanceof ApiError && e.status === 403 ? "Yalnızca süper yönetici yapabilir" : errText(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div>
      <PageHeader title="Sistem" desc="Servis durumu, oturum güvenliği ve son kimlik doğrulama olayları." />
      <div className="mb-6 grid gap-4 md:grid-cols-3">
        <Card><div className="text-xs font-semibold uppercase text-muted">API</div><div className="mt-1 flex items-center gap-2 text-lg font-bold">{health.data?.status === "ok" ? <Badge tone="ok">Çalışıyor</Badge> : health.error ? <Badge tone="err">Erişilemiyor</Badge> : "…"}</div></Card>
        <Card><div className="text-xs font-semibold uppercase text-muted">Bağlı sağlayıcı</div><div className="mt-1 text-2xl font-bold">{health.data?.providers ?? "…"}</div></Card>
        <Card><div className="text-xs font-semibold uppercase text-muted">SSO imzalama anahtarı</div><div className="mt-2"><Button variant="secondary" size="sm" loading={busy} onClick={rotate}>Anahtarı yenile</Button></div></Card>
      </div>
      <Card pad={false} className="overflow-hidden">
        <div className="px-5 py-4 text-sm font-bold">Son kimlik doğrulama olayları</div>
        <Table>
          <thead><tr><Th>Zaman</Th><Th>Olay</Th><Th>Kullanıcı</Th><Th>IP</Th></tr></thead>
          <tbody>{events.data?.data.map((e) => <tr key={e.id}><Td className="whitespace-nowrap text-muted">{dt(e.createdAt, true)}</Td><Td><Badge tone={e.event.includes("fail") || e.event.includes("block") ? "err" : e.event.includes("ok") ? "ok" : "neutral"}>{e.event}</Badge></Td><Td className="text-xs text-muted">{e.userId || "—"}</Td><Td className="text-xs text-muted">{e.ip || "—"}</Td></tr>)}</tbody>
        </Table>
      </Card>
    </div>
  );
}
