create table webhook_endpoints (
    id          text primary key,
    merchant_id text not null,
    url         text not null,
    description text not null default '',
    events      text[] not null default '{}',          -- boş = tüm olaylar
    mode        text not null default 'all' check (mode in ('test', 'live', 'all')),
    secret_enc  text not null,
    active      boolean not null default true,
    created_at  timestamptz not null default now()
);
create index webhook_endpoints_merchant_idx on webhook_endpoints (merchant_id);

create table webhook_events (
    id          text primary key,                      -- evt_...
    merchant_id text not null,
    mode        text not null,
    type        text not null,
    payload     jsonb not null,
    created_at  timestamptz not null default now()
);
create index webhook_events_merchant_idx on webhook_events (merchant_id, created_at desc);

create table webhook_deliveries (
    id              bigserial primary key,
    event_id        text not null references webhook_events (id) on delete cascade,
    endpoint_id     text not null references webhook_endpoints (id) on delete cascade,
    merchant_id     text not null,
    status          text not null default 'pending' check (status in ('pending', 'delivered', 'failed')),
    attempts        int not null default 0,
    next_attempt_at timestamptz not null default now(),
    last_status     int,
    last_error      text not null default '',
    delivered_at    timestamptz,
    created_at      timestamptz not null default now()
);
create index webhook_deliveries_due_idx on webhook_deliveries (next_attempt_at) where status = 'pending';
create index webhook_deliveries_merchant_idx on webhook_deliveries (merchant_id, id desc);
