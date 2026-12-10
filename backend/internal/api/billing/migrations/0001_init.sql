-- Abonelik paketleri: yönetim panelinden düzenlenir. daily_limit null = sınırsız.
create table plans (
    code          text primary key,                   -- değişmez kısa kod (ör. free, start)
    name          text not null,
    description   text not null default '',
    price_monthly bigint not null default 0 check (price_monthly >= 0),  -- kuruş, KDV hariç
    daily_limit   bigint check (daily_limit is null or daily_limit > 0), -- günlük canlı işlem sınırı
    features      text[] not null default '{}',
    highlighted   boolean not null default false,     -- sitede "önerilen" olarak vurgulanır
    active        boolean not null default true,      -- sitede görünür ve yeni aboneliğe açık
    is_default    boolean not null default false,     -- aboneliği olmayan üye işyerlerinin paketi
    sort_order    int not null default 0,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now()
);
create unique index plans_single_default_idx on plans (is_default) where is_default;

insert into plans (code, name, description, price_monthly, daily_limit, highlighted, active, is_default, sort_order) values
    ('free',       'Ücretsiz',    'Entegrasyonu denemek ve düşük hacimli satışlar için.', 0,      10,    false, true, true,  10),
    ('start',      'Başlangıç',   'Satışları düzenli olarak başlayan işletmeler için.',   150000, 100,   false, true, false, 20),
    ('business',   'İşletme',     'Büyüyen e-ticaret siteleri için.',                     250000, 1000,  true,  true, false, 30),
    ('pro',        'Profesyonel', 'Yüksek hacimli ve çok POS''lu işletmeler için.',       450000, 10000, false, true, false, 40),
    ('enterprise', 'Kurumsal',    'Sınırsız işlem hacmi gerektiren büyük işletmeler için.', 750000, null, false, true, false, 50);

-- Üye işyerinin geçerli aboneliği (kayıt yoksa varsayılan paket geçerlidir).
create table subscriptions (
    merchant_id       text primary key references merchants (id) on delete cascade,
    plan_code         text not null references plans (code),
    price_monthly     bigint not null default 0,          -- abonelik anında kabul edilen aylık ücret
    source            text not null check (source in ('merchant', 'admin')),
    started_at        timestamptz not null default now(),
    agreement_version text not null default '',
    agreement_hash    text not null default '',
    accepted_at       timestamptz,
    accepted_by       text not null default '',
    accepted_ip       text not null default '',
    updated_at        timestamptz not null default now()
);
create index subscriptions_plan_idx on subscriptions (plan_code);

-- Paket değişiklik geçmişi ve sözleşme onay kaydı (onaylanan metnin kendisi dahil; delil niteliğinde saklanır).
create table subscription_changes (
    id                bigserial primary key,
    merchant_id       text not null references merchants (id) on delete cascade,
    plan_code         text not null,
    plan_name         text not null,
    price_monthly     bigint not null,
    daily_limit       bigint,
    source            text not null,
    agreement_version text not null default '',
    agreement_hash    text not null default '',
    agreement_text    text not null default '',
    actor             text not null default '',
    actor_ip          text not null default '',
    user_agent        text not null default '',
    note              text not null default '',
    created_at        timestamptz not null default now()
);
create index subscription_changes_merchant_idx on subscription_changes (merchant_id, id desc);
