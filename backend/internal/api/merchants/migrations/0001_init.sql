create table merchants (
    id            text primary key,
    tenant_id     text not null unique,               -- SSO tenant kimliği
    name          text not null,
    legal_name    text not null default '',
    tax_office    text not null default '',
    tax_number    text not null default '',
    email         text not null default '',
    phone         text not null default '',
    website       text not null default '',
    status        text not null default 'pending' check (status in ('pending', 'active', 'suspended')),
    live_enabled  boolean not null default false,     -- canlı mod (admin onayı ile açılır)
    settings      jsonb not null default '{}',
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now()
);
create index merchants_status_idx on merchants (status, created_at desc);

create table api_keys (
    id            text primary key,
    merchant_id   text not null references merchants (id) on delete cascade,
    name          text not null,
    mode          text not null check (mode in ('test', 'live')),
    key_prefix    text not null,                      -- ekranda gösterilen ilk karakterler
    key_hash      text not null unique,               -- SHA-256(secret)
    ip_allowlist  text[] not null default '{}',
    created_by    text not null default '',
    last_used_at  timestamptz,
    revoked_at    timestamptz,
    created_at    timestamptz not null default now()
);
create index api_keys_merchant_idx on api_keys (merchant_id, created_at desc);
