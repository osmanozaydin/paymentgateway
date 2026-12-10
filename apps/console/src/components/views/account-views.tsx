"use client";
import { Mail, Percent, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { ApiError, api, dt, useApi } from "@/lib/client";
import type { Merchant } from "@/lib/types";
import { useNav } from "../shell";
import { Alert, Badge, Button, Card, CopyButton, ErrorBox, Field, Input, Loading, Modal, PageHeader, Select, Switch, Table, Td, Th, errText, useToast } from "../ui";

// ---------------------------------------------------------------- Ekip ve roller

interface Member {
  userId: string;
  email: string;
  name: string;
  role: string;
  mfaEnabled: boolean;
  status: string;
  createdAt: string;
}
interface Invitation {
  email: string;
  role: string;
  expiresAt: string;
}
const ROLE_LABEL: Record<string, string> = { owner: "Hesap sahibi", admin: "Yönetici", developer: "Geliştirici", finance: "Finans", viewer: "Görüntüleyici" };
const ROLE_DESC: Record<string, string> = {
  admin: "Sanal POS, yönlendirme, anahtar ve ekip dışındaki her şeyi yönetir",
  developer: "API anahtarları, webhook'lar; işlemleri ve POS tanımlarını görüntüler",
  finance: "İşlemleri, raporları görür; iade/iptal/kapama yapabilir",
  viewer: "Yalnızca görüntüleme",
};

export function TeamView() {
  const toast = useToast();
  const { data, error, isLoading, mutate } = useApi<{ members: Member[]; invitations: Invitation[]; mailConfigured: boolean }>("/sso/tenant/members");
  const [open, setOpen] = useState(false);
  const [f, setF] = useState({ email: "", role: "developer" });
  const [busy, setBusy] = useState(false);
  const [link, setLink] = useState<{ link: string; emailSent: boolean } | null>(null);

  const invite = async () => {
    setBusy(true);
    try {
      const r = await api<{ link: string; emailSent: boolean }>("/sso/tenant/invitations", { method: "POST", body: f });
      setLink(r);
      setOpen(false);
      setF({ email: "", role: "developer" });
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };
  const setRole = async (m: Member, role: string) => {
    try {
      await api(`/sso/tenant/members/${m.userId}`, { method: "PATCH", body: { role } });
      toast("ok", "Rol güncellendi");
      await mutate();
    } catch (e) {
      toast("err", errText(e));
      await mutate();
    }
  };
  const remove = async (m: Member) => {
    if (!confirm(`${m.email} ekipten çıkarılsın mı?`)) return;
    try {
      await api(`/sso/tenant/members/${m.userId}`, { method: "DELETE" });
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };

  return (
    <div>
      <PageHeader title="Ekip ve Roller" desc="Firma hesabınıza ekip arkadaşlarınızı davet edin ve rollerini yönetin." actions={<Button onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Üye davet et</Button>} />
      {isLoading && <Loading />}
      {error && (error instanceof ApiError && error.status === 403 ? <Alert tone="info" title="Yetki gerekli">Ekip yönetimi için hesap sahibi veya yönetici rolüne sahip olmalısınız.</Alert> : <ErrorBox error={error} retry={() => mutate()} />)}
      {data && (
        <>
          <Card pad={false} className="overflow-hidden">
            <Table>
              <thead><tr><Th>Kullanıcı</Th><Th>Rol</Th><Th>İki adım</Th><Th>Katılım</Th><Th /></tr></thead>
              <tbody>
                {data.members.map((m) => (
                  <tr key={m.userId}>
                    <Td><div className="font-semibold">{m.name || "—"}</div><div className="text-xs text-muted">{m.email}</div></Td>
                    <Td>
                      {m.role === "owner" ? <Badge tone="brand">Hesap sahibi</Badge> : (
                        <Select className="!h-8 !w-40" value={m.role} onChange={(e) => setRole(m, e.target.value)}>
                          {["admin", "developer", "finance", "viewer"].map((r) => <option key={r} value={r}>{ROLE_LABEL[r]}</option>)}
                        </Select>
                      )}
                    </Td>
                    <Td>{m.mfaEnabled ? <Badge tone="ok">Açık</Badge> : <span className="text-xs text-muted">Kapalı</span>}</Td>
                    <Td className="text-muted">{dt(m.createdAt)}</Td>
                    <Td className="text-right">{m.role !== "owner" && <Button variant="ghost" size="sm" onClick={() => remove(m)}><Trash2 className="h-4 w-4 text-err" /></Button>}</Td>
                  </tr>
                ))}
              </tbody>
            </Table>
          </Card>
          {data.invitations.length > 0 && (
            <>
              <h3 className="mb-3 mt-6 text-sm font-semibold">Bekleyen davetler</h3>
              <Card pad={false} className="overflow-hidden">
                <Table>
                  <thead><tr><Th>E-posta</Th><Th>Rol</Th><Th>Son geçerlilik</Th></tr></thead>
                  <tbody>{data.invitations.map((i) => <tr key={i.email + i.expiresAt}><Td><Mail className="mr-2 inline h-4 w-4 text-muted" />{i.email}</Td><Td>{ROLE_LABEL[i.role]}</Td><Td className="text-muted">{dt(i.expiresAt)}</Td></tr>)}</tbody>
                </Table>
              </Card>
            </>
          )}
          <Card className="mt-6">
            <h3 className="mb-3 text-sm font-semibold">Roller</h3>
            <dl className="grid gap-2 text-sm md:grid-cols-2">
              {Object.entries(ROLE_DESC).map(([r, d]) => <div key={r}><dt className="font-semibold">{ROLE_LABEL[r]}</dt><dd className="text-muted">{d}</dd></div>)}
            </dl>
          </Card>
        </>
      )}
      <Modal open={open} onClose={() => setOpen(false)} title="Ekibe üye davet et" footer={<><Button variant="secondary" onClick={() => setOpen(false)}>Vazgeç</Button><Button loading={busy} onClick={invite}>Davet oluştur</Button></>}>
        <div className="space-y-4">
          <Field label="E-posta"><Input type="email" value={f.email} onChange={(e) => setF({ ...f, email: e.target.value })} /></Field>
          <Field label="Rol" hint={ROLE_DESC[f.role]}><Select value={f.role} onChange={(e) => setF({ ...f, role: e.target.value })}>{["admin", "developer", "finance", "viewer"].map((r) => <option key={r} value={r}>{ROLE_LABEL[r]}</option>)}</Select></Field>
        </div>
      </Modal>
      <Modal open={!!link} onClose={() => setLink(null)} title="Davet bağlantısı" footer={<Button onClick={() => setLink(null)}>Tamam</Button>}>
        {link && (
          <div className="space-y-3">
            {link.emailSent ? <Alert tone="ok" title="Davet e-postası gönderildi">Bağlantıyı ayrıca aşağıdan da paylaşabilirsiniz.</Alert> : <Alert tone="warn" title="E-posta servisi yapılandırılmamış">Davet e-postası gönderilemedi; bağlantıyı aşağıdan kopyalayıp kişiye iletin (7 gün geçerli).</Alert>}
            <div className="break-all rounded-[4px] border border-line bg-surface2 p-3 font-mono text-[13px]">{link.link}</div>
            <CopyButton text={link.link} label="Bağlantıyı kopyala" />
          </div>
        )}
      </Modal>
    </div>
  );
}

// ---------------------------------------------------------------- Bildirim tercihleri

interface NotificationPref {
  type: string;
  label: string;
  desc: string;
  enabled: boolean;
}

export function NotificationsView() {
  const toast = useToast();
  const { data, error, isLoading, mutate } = useApi<{ data: NotificationPref[] }>("/api/v1/me/notifications");
  const [busy, setBusy] = useState<string | null>(null);

  const toggle = async (p: NotificationPref, v: boolean) => {
    setBusy(p.type);
    try {
      await api(`/api/v1/me/notifications/${p.type}`, { method: "PUT", body: { enabled: v } });
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <div>
      <PageHeader title="Bildirim Tercihleri" desc="Panele giriş yapan hesabınıza hangi durumlarda e-posta gönderileceğini belirleyin. Bu tercihler yalnızca sizin hesabınız içindir; ekip arkadaşlarınız kendi tercihlerini ayrıca yönetir." />
      {isLoading && <Loading />}
      {error && <ErrorBox error={error} retry={() => mutate()} />}
      {data && (
        <Card pad={false} className="max-w-2xl divide-y divide-line overflow-hidden">
          {data.data.map((p) => (
            <div key={p.type} className="flex items-start justify-between gap-4 px-5 py-4">
              <div>
                <div className="text-sm font-semibold">{p.label}</div>
                <div className="mt-0.5 text-xs text-muted">{p.desc}</div>
              </div>
              <Switch checked={p.enabled} onChange={(v) => toggle(p, v)} disabled={busy === p.type} />
            </div>
          ))}
        </Card>
      )}
    </div>
  );
}

// ---------------------------------------------------------------- Firma ayarları

export function SettingsView() {
  const { scope } = useNav();
  const toast = useToast();
  const { data, error, isLoading, mutate } = useApi<{ merchant?: Merchant }>("/api/v1/me");
  const [f, setF] = useState<Partial<Merchant>>({});
  const [errs, setErrs] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (data?.merchant) setF(data.merchant);
  }, [data]);

  if (isLoading) return <Loading />;
  if (error || !data?.merchant) return <ErrorBox error={error} />;
  const m = data.merchant;

  const save = async () => {
    setBusy(true);
    setErrs({});
    try {
      await api(`${scope}/merchant`, { method: "PATCH", body: { name: f.name, legalName: f.legalName, taxOffice: f.taxOffice, taxNumber: f.taxNumber, email: f.email, phone: f.phone, website: f.website } });
      toast("ok", "Firma bilgileri kaydedildi");
      await mutate();
    } catch (e) {
      if (e instanceof ApiError && e.status === 422) setErrs(e.fields);
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };
  const set = (k: keyof Merchant) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value });

  return (
    <div>
      <PageHeader title="Firma Ayarları" desc="Firma bilgileriniz hesap onayı ve raporlama için kullanılır." actions={<>{m.status === "active" ? <Badge tone="ok">Onaylı hesap</Badge> : m.status === "pending" ? <Badge tone="warn">Onay bekliyor</Badge> : <Badge tone="err">Askıda</Badge>}{m.liveEnabled ? <Badge tone="ok">Canlı mod açık</Badge> : <Badge>Canlı mod kapalı</Badge>}</>} />
      <Card className="max-w-3xl">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Görünen ad" hint="Ödeme sayfasında müşterinize gösterilir" error={errs.name}><Input value={f.name ?? ""} onChange={set("name")} /></Field>
          <Field label="Ticari unvan"><Input value={f.legalName ?? ""} onChange={set("legalName")} /></Field>
          <Field label="Vergi dairesi"><Input value={f.taxOffice ?? ""} onChange={set("taxOffice")} /></Field>
          <Field label="Vergi no / TCKN" error={errs.taxNumber}><Input value={f.taxNumber ?? ""} onChange={set("taxNumber")} inputMode="numeric" /></Field>
          <Field label="İletişim e-postası" error={errs.email}><Input type="email" value={f.email ?? ""} onChange={set("email")} /></Field>
          <Field label="Telefon"><Input value={f.phone ?? ""} onChange={set("phone")} /></Field>
          <Field label="Web sitesi" error={errs.website} className="sm:col-span-2"><Input value={f.website ?? ""} onChange={set("website")} placeholder="https://" /></Field>
        </div>
        <div className="mt-5 flex justify-end"><Button loading={busy} onClick={save}>Kaydet</Button></div>
      </Card>
      <InstallmentFeeCard merchant={m} onSaved={mutate} />
    </div>
  );
}

function InstallmentFeeCard({ merchant, onSaved }: { merchant: Merchant; onSaved: () => Promise<unknown> }) {
  const toast = useToast();
  const [enabled, setEnabled] = useState(!!merchant.settings?.installmentFeePassthrough);
  const [busy, setBusy] = useState(false);
  useEffect(() => setEnabled(!!merchant.settings?.installmentFeePassthrough), [merchant]);

  const toggle = async (v: boolean) => {
    setEnabled(v);
    setBusy(true);
    try {
      await api("/api/v1/me/settings", { method: "PATCH", body: { installmentFeePassthrough: v } });
      toast("ok", v ? "Taksit farkı artık müşteriye yansıtılacak" : "Taksit farkı yansıtma kapatıldı");
      await onSaved();
    } catch (e) {
      setEnabled(!v);
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card className="mt-6 max-w-3xl">
      <h3 className="mb-1 flex items-center gap-2 text-sm font-semibold"><Percent className="h-4 w-4 text-brand" /> Taksit farkını müşteriye yansıt</h3>
      <p className="mb-4 text-sm text-muted">
        Açtığınızda, hazır ödeme sayfasında taksitli ödeme seçildiğinde bankanızın tek çekim ile o taksit sayısı arasındaki komisyon oranı farkı otomatik olarak müşteriden tahsil edilir;
        siz sipariş tutarınızın tamamını almaya devam edersiniz. Farkın hesaplanabilmesi için sanal POS hesabınızda ilgili taksit sayısı için komisyon oranı tanımlı olmalıdır; tanımlı
        değilse tutar değiştirilmeden bırakılır.
      </p>
      <Switch checked={enabled} onChange={toggle} disabled={busy} label={enabled ? "Açık — taksit farkı müşteriye yansıtılıyor" : "Kapalı — taksit farkını siz karşılıyorsunuz"} />
    </Card>
  );
}
