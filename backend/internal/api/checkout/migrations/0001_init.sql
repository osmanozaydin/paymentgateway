-- Barındırılan ödeme sayfası oturumları (hosted checkout / ödeme linki).
create table checkout_sessions (
    id                text primary key,                 -- chk_...
    merchant_id       text not null,
    mode              text not null check (mode in ('test', 'live')),
    token             text not null unique,             -- herkese açık URL bileşeni
    amount            bigint not null check (amount > 0),
    currency          text not null default 'TRY',
    merchant_order_id text not null default '',
    description       text not null default '',
    customer          jsonb not null default '{}',
    metadata          jsonb not null default '{}',
    return_url        text not null default '',
    max_installment   int not null default 12 check (max_installment between 1 and 12),
    status            text not null default 'open' check (status in ('open', 'completed', 'expired', 'cancelled')),
    payment_id        text,
    expires_at        timestamptz not null,
    created_at        timestamptz not null default now()
);
create index checkout_sessions_merchant_idx on checkout_sessions (merchant_id, created_at desc);
