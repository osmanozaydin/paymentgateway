create table payments (
    id                  text primary key,                 -- pay_...
    merchant_id         text not null,
    mode                text not null check (mode in ('test', 'live')),
    merchant_order_id   text not null default '',
    idempotency_key     text,
    kind                text not null check (kind in ('sale', 'preauth')),
    status              text not null check (status in ('pending', 'requires_action', 'authorized', 'captured', 'declined', 'failed',
                                                        'cancelled', 'refunded', 'partially_refunded')),
    amount              bigint not null check (amount > 0),   -- kuruş
    currency            text not null,
    installment         int not null default 1,
    captured_amount     bigint not null default 0,
    refunded_amount     bigint not null default 0,
    secure              boolean not null default true,
    account_id          text,
    provider_code       text,
    provider_order_id   text,
    provider_refs       jsonb not null default '{}',
    auth_code           text not null default '',
    rrn                 text not null default '',
    provider_tx_id      text not null default '',
    error_kind          text not null default '',
    error_code          text not null default '',
    error_message       text not null default '',
    card_bin            text not null default '',
    card_last4          text not null default '',
    card_brand          text not null default '',
    card_type           text not null default '',
    card_family         text not null default '',
    card_issuer         text not null default '',
    card_origin         text not null default '',
    commission_rate     numeric(7, 4),
    commission_amount   bigint not null default 0,
    net_amount          bigint not null default 0,
    points_used         bigint not null default 0,
    customer            jsonb not null default '{}',
    metadata            jsonb not null default '{}',
    return_url          text not null default '',
    description         text not null default '',
    state               jsonb not null default '{}',       -- 3D durumu (kart verisi İÇERMEZ)
    checkout_session_id text,
    created_at          timestamptz not null default now(),
    updated_at          timestamptz not null default now(),
    completed_at        timestamptz
);
create unique index payments_idem_idx on payments (merchant_id, mode, idempotency_key) where idempotency_key is not null;
create index payments_merchant_created_idx on payments (merchant_id, created_at desc);
create index payments_merchant_order_idx on payments (merchant_id, merchant_order_id) where merchant_order_id <> '';
create index payments_merchant_status_idx on payments (merchant_id, status, created_at desc);
create index payments_pending_idx on payments (status, updated_at) where status in ('pending', 'requires_action');
create index payments_created_idx on payments (created_at desc);

-- Her sağlayıcı denemesi (failover dahil) ayrı kaydedilir.
create table payment_attempts (
    id                bigserial primary key,
    payment_id        text not null references payments (id) on delete cascade,
    seq               int not null,
    op                text not null,               -- sale | begin3ds | complete3ds | search
    account_id        text not null,
    provider_code     text not null,
    provider_order_id text not null,
    status            text not null,               -- approved | declined | error | pending | requires_action
    error_kind        text not null default '',
    code              text not null default '',
    message           text not null default '',
    latency_ms        int not null default 0,
    raw               jsonb,
    created_at        timestamptz not null default now()
);
create index payment_attempts_payment_idx on payment_attempts (payment_id, seq);
create unique index payment_attempts_provider_order_idx on payment_attempts (provider_code, provider_order_id) where op in ('sale', 'begin3ds');

-- Kapama / iptal / iade hareketleri.
create table payment_transactions (
    id          text primary key,                  -- txn_...
    payment_id  text not null references payments (id) on delete cascade,
    merchant_id text not null,
    type        text not null check (type in ('capture', 'cancel', 'refund')),
    amount      bigint not null,
    status      text not null check (status in ('approved', 'declined', 'error')),
    code        text not null default '',
    message     text not null default '',
    rrn         text not null default '',
    refs        jsonb not null default '{}',
    created_by  text not null default '',
    created_at  timestamptz not null default now()
);
create index payment_transactions_payment_idx on payment_transactions (payment_id, created_at);
