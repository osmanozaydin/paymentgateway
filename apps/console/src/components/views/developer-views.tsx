"use client";
import { KeyRound, Link2, Plus, Send, Trash2, Webhook } from "lucide-react";
import { useState } from "react";
import { api, dt, money, parseMoney, useApi } from "@/lib/client";
import type { ApiKey, ListResp, Merchant } from "@/lib/types";
import { useNav } from "../shell";
import { Alert, Badge, Button, Card, Checkbox, Code, CopyButton, EmptyState, ErrorBox, Field, Input, Loading, Modal, PageHeader, Select, Table, Td, Textarea, Th, cn, errText, useToast } from "../ui";

// ---------------------------------------------------------------- API anahtarları

export function KeysView() {
  const { scope } = useNav();
  const toast = useToast();
  const { data, error, isLoading, mutate } = useApi<ListResp<ApiKey>>(`${scope}/api-keys`);
  const me = useApi<{ merchant?: Merchant }>(scope === "/api/v1/me" ? "/api/v1/me" : null);
  const [open, setOpen] = useState(false);
  const [f, setF] = useState({ name: "", mode: "test", ips: "" });
  const [created, setCreated] = useState<{ secret: string; name: string; mode: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const liveOk = me.data?.merchant ? me.data.merchant.liveEnabled && me.data.merchant.status === "active" : true;

  const create = async () => {
    setBusy(true);
    try {
      const k = await api<ApiKey & { secret: string }>(`${scope}/api-keys`, { method: "POST", body: { name: f.name, mode: f.mode, ipAllowlist: f.ips.split(/[\s,]+/).filter(Boolean) } });
      setCreated({ secret: k.secret, name: k.name, mode: k.mode });
      setOpen(false);
      setF({ name: "", mode: "test", ips: "" });
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };
  const revoke = async (k: ApiKey) => {
    if (!confirm(`"${k.name}" anahtarı iptal edilsin mi? Bu anahtarı kullanan entegrasyonlar çalışmayı durdurur.`)) return;
    try {
      await api(`${scope}/api-keys/${k.id}`, { method: "DELETE" });
      await mutate();
    } catch (e) {
      toast("err", errText(e));
    }
  };

  return (
    <div>
      <PageHeader
        title="API Anahtarları"
        desc="Sunucunuzdan ödeme API'sini çağırmak için kullanın. Test anahtarları test ortamındaki POS hesaplarınızı, canlı anahtarlar canlı hesaplarınızı kullanır."
        actions={
          <Button onClick={() => setOpen(true)}>
            <Plus className="h-4 w-4" /> Yeni anahtar
          </Button>
        }
      />
      {!liveOk && (
        <div className="mb-4">
          <Alert tone="warn" title="Canlı anahtar için onay gerekli">
            Hesabınız onaylandığında canlı API anahtarı oluşturabilirsiniz.
          </Alert>
        </div>
      )}
      <Card pad={false} className="overflow-hidden">
        {isLoading && <Loading />}
        {error && <ErrorBox error={error} retry={() => mutate()} />}
        {data && data.data.length === 0 && <EmptyState icon={<KeyRound className="h-6 w-6" />} title="API anahtarınız yok" desc="Entegrasyonunuza başlamak için bir test anahtarı oluşturun." />}
        {data && data.data.length > 0 && (
          <Table>
            <thead>
              <tr>
                <Th>Ad</Th>
                <Th>Anahtar</Th>
                <Th>Mod</Th>
                <Th>IP kısıtı</Th>
                <Th>Son kullanım</Th>
                <Th>Oluşturma</Th>
                <Th />
              </tr>
            </thead>
            <tbody>
              {data.data.map((k) => (
                <tr key={k.id} className={k.revokedAt ? "opacity-50" : ""}>
                  <Td className="font-semibold">{k.name}</Td>
                  <Td>
                    <Code>{k.keyPrefix}…</Code>
                  </Td>
                  <Td>{k.mode === "live" ? <Badge tone="ok">Canlı</Badge> : <Badge tone="warn">Test</Badge>}</Td>
                  <Td className="text-muted">{k.ipAllowlist.length ? k.ipAllowlist.join(", ") : "Yok"}</Td>
                  <Td className="text-muted">{dt(k.lastUsedAt)}</Td>
                  <Td className="text-muted">{dt(k.createdAt)}</Td>
                  <Td className="text-right">{k.revokedAt ? <Badge tone="err">İptal edildi</Badge> : <Button variant="ghost" size="sm" onClick={() => revoke(k)}><Trash2 className="h-4 w-4 text-err" /></Button>}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title="Yeni API anahtarı" footer={<><Button variant="secondary" onClick={() => setOpen(false)}>Vazgeç</Button><Button loading={busy} onClick={create}>Oluştur</Button></>}>
        <div className="space-y-4">
          <Field label="Ad"><Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} placeholder="ör. Web sitesi sunucusu" /></Field>
          <Field label="Mod">
            <Select value={f.mode} onChange={(e) => setF({ ...f, mode: e.target.value })}>
              <option value="test">Test</option>
              <option value="live" disabled={!liveOk}>Canlı</option>
            </Select>
          </Field>
          <Field label="İzinli IP adresleri (opsiyonel)" hint="Virgül veya boşlukla ayırın. Boş bırakılırsa her IP'den kabul edilir.">
            <Textarea value={f.ips} onChange={(e) => setF({ ...f, ips: e.target.value })} className="min-h-16" placeholder="203.0.113.10, 203.0.113.11" />
          </Field>
        </div>
      </Modal>

      <Modal open={!!created} onClose={() => setCreated(null)} title="API anahtarınız oluşturuldu" footer={<Button onClick={() => setCreated(null)}>Kaydettim, kapat</Button>}>
        {created && (
          <div className="space-y-3">
            <Alert tone="warn" title="Bu anahtarı yalnızca şimdi görebilirsiniz">
              Güvenli bir yere kaydedin. Kaybederseniz yeni anahtar oluşturmanız gerekir.
            </Alert>
            <div className="rounded-[4px] border border-line bg-surface2 p-3">
              <div className="mb-2 text-xs text-muted">{created.name} · {created.mode === "live" ? "Canlı" : "Test"}</div>
              <div className="break-all font-mono text-sm">{created.secret}</div>
            </div>
            <CopyButton text={created.secret} label="Anahtarı kopyala" />
          </div>
        )}
      </Modal>
    </div>
  );
}

// ---------------------------------------------------------------- Webhook'lar

interface Endpoint {
  id: string;
  url: string;
  description: string;
  events: string[];
  mode: "test" | "live" | "all";
  active: boolean;
  createdAt: string;
}
interface Delivery {
  id: number;
  eventType: string;
  endpointId: string;
  status: string;
  attempts: number;
  lastStatus: number | null;
  lastError: string;
  nextAttemptAt: string;
  deliveredAt: string | null;
  createdAt: string;
}

export function WebhooksView() {
  const { scope } = useNav();
  const toast = useToast();
  const eps = useApi<{ data: Endpoint[]; eventTypes: string[] }>(`${scope}/webhooks`);
  const dels = useApi<ListResp<Delivery>>(`${scope}/webhooks/deliveries?limit=30`);
  const [open, setOpen] = useState(false);
  const [f, setF] = useState({ url: "", description: "", mode: "all", events: [] as string[] });
  const [secret, setSecret] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const create = async () => {
    setBusy(true);
    try {
      const r = await api<Endpoint & { secret: string }>(`${scope}/webhooks`, { method: "POST", body: f });
      setSecret(r.secret);
      setOpen(false);
      setF({ url: "", description: "", mode: "all", events: [] });
      await eps.mutate();
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };
  const act = async (fn: () => Promise<unknown>, ok: string) => {
    try {
      await fn();
      toast("ok", ok);
      await Promise.all([eps.mutate(), dels.mutate()]);
    } catch (e) {
      toast("err", errText(e));
    }
  };

  return (
    <div>
      <PageHeader title="Webhook'lar" desc="Ödeme olayları gerçekleştiğinde sunucunuza imzalı HTTP bildirimi gönderilir. Başarısız teslimatlar 24 saate kadar üstel geri çekilmeyle yeniden denenir." actions={<Button onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Uç nokta ekle</Button>} />
      <Card pad={false} className="mb-6 overflow-hidden">
        {eps.isLoading && <Loading />}
        {eps.error && <ErrorBox error={eps.error} />}
        {eps.data && eps.data.data.length === 0 && <EmptyState icon={<Webhook className="h-6 w-6" />} title="Webhook uç noktası yok" desc="Ödeme sonuçlarını gerçek zamanlı almak için bir HTTPS adresi ekleyin." />}
        {eps.data?.data.map((e) => (
          <div key={e.id} className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-4 last:border-0">
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <Code className="max-w-[420px] truncate">{e.url}</Code>
                {e.active ? <Badge tone="ok">Aktif</Badge> : <Badge>Pasif</Badge>}
                <Badge tone="info">{e.mode === "all" ? "test + canlı" : e.mode}</Badge>
              </div>
              <div className="mt-1 text-xs text-muted">{e.description || "—"} · {e.events.length ? e.events.join(", ") : "tüm olaylar"}</div>
            </div>
            <div className="flex items-center gap-2">
              <Button variant="secondary" size="sm" onClick={() => act(() => api(`${scope}/webhooks/${e.id}/test`, { method: "POST" }), "Test olayı kuyruğa eklendi")}><Send className="h-3.5 w-3.5" /> Test gönder</Button>
              <Button variant="secondary" size="sm" onClick={() => act(() => api(`${scope}/webhooks/${e.id}`, { method: "PATCH", body: { active: !e.active } }), e.active ? "Pasif yapıldı" : "Aktif yapıldı")}>{e.active ? "Pasif yap" : "Aktif yap"}</Button>
              <Button variant="secondary" size="sm" onClick={async () => { if (confirm("İmza sırrı yenilensin mi? Eski sır geçersiz olur.")) { try { const r = await api<{ secret: string }>(`${scope}/webhooks/${e.id}/rotate-secret`, { method: "POST" }); setSecret(r.secret); } catch (er) { toast("err", errText(er)); } } }}>Sırrı yenile</Button>
              <Button variant="ghost" size="sm" onClick={() => confirm("Uç nokta silinsin mi?") && act(() => api(`${scope}/webhooks/${e.id}`, { method: "DELETE" }), "Silindi")}><Trash2 className="h-4 w-4 text-err" /></Button>
            </div>
          </div>
        ))}
      </Card>

      <h3 className="mb-3 text-sm font-semibold">Son teslimatlar</h3>
      <Card pad={false} className="overflow-hidden">
        {dels.data && dels.data.data.length === 0 && <div className="p-8 text-center text-sm text-muted">Henüz teslimat yok</div>}
        {dels.data && dels.data.data.length > 0 && (
          <Table>
            <thead><tr><Th>#</Th><Th>Olay</Th><Th>Durum</Th><Th>Deneme</Th><Th>HTTP</Th><Th>Hata</Th><Th>Zaman</Th><Th /></tr></thead>
            <tbody>
              {dels.data.data.map((d) => (
                <tr key={d.id}>
                  <Td className="text-muted">{d.id}</Td>
                  <Td>{d.eventType}</Td>
                  <Td><Badge tone={d.status === "delivered" ? "ok" : d.status === "failed" ? "err" : "warn"}>{d.status === "delivered" ? "iletildi" : d.status === "failed" ? "başarısız" : "bekliyor"}</Badge></Td>
                  <Td>{d.attempts}</Td>
                  <Td className="text-muted">{d.lastStatus ?? "—"}</Td>
                  <Td className="max-w-[240px] truncate text-muted">{d.lastError || "—"}</Td>
                  <Td className="whitespace-nowrap text-muted">{dt(d.createdAt, true)}</Td>
                  <Td className="text-right">{d.status !== "delivered" && <Button variant="ghost" size="sm" onClick={() => act(() => api(`${scope}/webhooks/deliveries/${d.id}/retry`, { method: "POST" }), "Yeniden denenecek")}>Tekrar dene</Button>}</Td>
                </tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title="Webhook uç noktası ekle" footer={<><Button variant="secondary" onClick={() => setOpen(false)}>Vazgeç</Button><Button loading={busy} onClick={create}>Ekle</Button></>}>
        <div className="space-y-4">
          <Field label="URL" hint="Canlı ortamda HTTPS önerilir"><Input value={f.url} onChange={(e) => setF({ ...f, url: e.target.value })} placeholder="https://siteniz.com/webhooks/pgw" /></Field>
          <Field label="Açıklama"><Input value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
          <Field label="Mod">
            <Select value={f.mode} onChange={(e) => setF({ ...f, mode: e.target.value })}>
              <option value="all">Test ve canlı</option><option value="live">Yalnızca canlı</option><option value="test">Yalnızca test</option>
            </Select>
          </Field>
          <Field label="Olaylar" hint="Hiçbiri seçilmezse tüm olaylar gönderilir">
            <div className="flex flex-wrap gap-1.5">
              {(eps.data?.eventTypes ?? []).filter((t) => t !== "webhook.test").map((t) => {
                const on = f.events.includes(t);
                return <button key={t} type="button" onClick={() => setF({ ...f, events: on ? f.events.filter((x) => x !== t) : [...f.events, t] })} className={cn("rounded-[3px] border px-2.5 py-1 text-[12.5px] font-medium transition-colors", on ? "border-ink bg-ink text-bg" : "border-line text-muted hover:border-ink hover:text-ink")}>{t}</button>;
              })}
            </div>
          </Field>
        </div>
      </Modal>
      <Modal open={!!secret} onClose={() => setSecret(null)} title="İmza sırrı" footer={<Button onClick={() => setSecret(null)}>Kaydettim</Button>}>
        <Alert tone="warn" title="Bu sırrı yalnızca şimdi görebilirsiniz">Gelen webhook isteklerinin imzasını doğrulamak için kullanılır (dokümantasyona bakın).</Alert>
        <div className="mt-3 break-all rounded-[4px] border border-line bg-surface2 p-3 font-mono text-sm">{secret}</div>
        <div className="mt-3"><CopyButton text={secret ?? ""} /></div>
      </Modal>
    </div>
  );
}

// ---------------------------------------------------------------- Ödeme linkleri

interface Session {
  id: string;
  url: string;
  amount: number;
  currency: string;
  merchantOrderId: string;
  status: string;
  expiresAt: string;
}

export function LinksView() {
  const { scope } = useNav();
  const toast = useToast();
  const [f, setF] = useState({ amount: "", description: "", orderId: "", mode: "test", minutes: "1440", maxInst: "12", returnUrl: "", saveCard: false, customerRef: "" });
  const [made, setMade] = useState<Session[]>([]);
  const [busy, setBusy] = useState(false);

  const create = async () => {
    const amount = parseMoney(f.amount);
    if (Number.isNaN(amount) || amount <= 0) return toast("err", "Geçerli bir tutar girin");
    if (f.saveCard && !f.customerRef.trim()) return toast("err", "Kart kaydı için müşteri kimliği girin");
    setBusy(true);
    try {
      const s = await api<Session>(`${scope}/checkout/sessions`, {
        method: "POST",
        body: { amount, currency: "TRY", description: f.description, merchantOrderId: f.orderId, mode: f.mode, expiresInMinutes: Number(f.minutes), maxInstallment: f.saveCard ? 1 : Number(f.maxInst), returnUrl: f.returnUrl || undefined, saveCard: f.saveCard, customerRef: f.saveCard ? f.customerRef.trim() : undefined },
      });
      setMade([s, ...made]);
      toast("ok", "Ödeme linki oluşturuldu");
    } catch (e) {
      toast("err", errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <PageHeader title="Ödeme Linkleri" desc="Müşterinize göndereceğiniz, barındırılan güvenli ödeme sayfası bağlantısı oluşturun. Kart bilgileri işyeri sunucunuza hiç uğramaz." />
      <div className="grid gap-6 lg:grid-cols-[420px_1fr]">
        <Card>
          <div className="space-y-4">
            <Field label="Tutar (₺)"><Input inputMode="decimal" placeholder="1.250,00" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} /></Field>
            <Field label="Açıklama"><Input value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} placeholder="Sipariş #1042" /></Field>
            <Field label="Sipariş no (opsiyonel)"><Input value={f.orderId} onChange={(e) => setF({ ...f, orderId: e.target.value })} /></Field>
            <div className="grid grid-cols-2 gap-3">
              <Field label="Mod"><Select value={f.mode} onChange={(e) => setF({ ...f, mode: e.target.value })}><option value="test">Test</option><option value="live">Canlı</option></Select></Field>
              <Field label="Geçerlilik">
                <Select value={f.minutes} onChange={(e) => setF({ ...f, minutes: e.target.value })}>
                  <option value="60">1 saat</option><option value="1440">1 gün</option><option value="4320">3 gün</option><option value="10080">7 gün</option>
                </Select>
              </Field>
            </div>
            <Field label="Maks. taksit"><Select value={f.maxInst} onChange={(e) => setF({ ...f, maxInst: e.target.value })}>{Array.from({ length: 12 }, (_, i) => i + 1).map((n) => <option key={n} value={n}>{n === 1 ? "Yalnızca tek çekim" : `${n} taksite kadar`}</option>)}</Select></Field>
            <Field label="Dönüş adresi (opsiyonel)" hint="Ödeme sonrası müşteri buraya yönlendirilir"><Input value={f.returnUrl} onChange={(e) => setF({ ...f, returnUrl: e.target.value })} placeholder="https://siteniz.com/tesekkurler" /></Field>
            <Checkbox checked={f.saveCard} onChange={(v) => setF({ ...f, saveCard: v })} label={<span>Kartı sonraki ödemeler için kaydet <span className="text-muted">(tekrarlayan ödeme / abonelik)</span></span>} />
            {f.saveCard && (
              <Field label="Müşteri kimliği" hint="Kart bu kimlikle kaydedilir (ör. sisteminizdeki müşteri no). Ödeme sayfasında müşteriye kart kaydı bildirilir; tek çekim uygulanır.">
                <Input value={f.customerRef} onChange={(e) => setF({ ...f, customerRef: e.target.value })} maxLength={64} placeholder="musteri-1042" />
              </Field>
            )}
            <Button loading={busy} onClick={create} className="w-full"><Link2 className="h-4 w-4" /> Link oluştur</Button>
          </div>
        </Card>
        <div className="space-y-3">
          {made.length === 0 && <Card><EmptyState icon={<Link2 className="h-6 w-6" />} title="Oluşturduğunuz linkler burada görünür" desc="Linki kopyalayıp e-posta, SMS veya mesajlaşma uygulamasıyla müşterinize gönderebilirsiniz." /></Card>}
          {made.map((s) => (
            <Card key={s.id}>
              <div className="flex items-center justify-between">
                <div className="text-lg font-semibold">{money(s.amount, s.currency)}</div>
                <Badge tone="info">{dt(s.expiresAt)} tarihine kadar</Badge>
              </div>
              <div className="mt-2 break-all rounded-[4px] border border-line bg-surface2 p-3 font-mono text-[13px]">{s.url}</div>
              <div className="mt-3 flex gap-2"><CopyButton text={s.url} label="Linki kopyala" /><a className="inline-flex h-8 items-center rounded-[4px] border border-linestrong px-3 text-[13px] font-semibold transition-colors hover:bg-ink hover:text-bg" href={s.url} target="_blank" rel="noreferrer">Önizle</a></div>
            </Card>
          ))}
        </div>
      </div>
    </div>
  );
}
