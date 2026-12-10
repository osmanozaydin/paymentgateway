-- Panel kullanıcılarına giden bildirim e-postaları: kimler var (contacts), kimin hangi türü kapattığı (prefs),
-- ve tekrar göndermeyi önleyen tekilleştirme kaydı (log).
create table notify_contacts (
    user_id     text not null,
    merchant_id text not null,
    email       text not null,
    name        text not null default '',
    role        text not null default '',   -- SSO kiracı rolü (owner/admin/developer/finance/viewer)
    updated_at  timestamptz not null default now(),
    primary key (user_id, merchant_id)
);
create index notify_contacts_merchant_idx on notify_contacts (merchant_id);

create table notify_prefs (
    user_id    text not null,
    type       text not null,
    enabled    boolean not null default true,
    updated_at timestamptz not null default now(),
    primary key (user_id, type)
);

create table notify_log (
    id          bigserial primary key,
    merchant_id text not null,
    type        text not null,
    dedupe_key  text not null,
    created_at  timestamptz not null default now()
);
create unique index notify_log_dedupe_idx on notify_log (merchant_id, type, dedupe_key);
