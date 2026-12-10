-- Tekrarlayan ödeme planları: kayıtlı karttan belirli aralıklarla üye işyeri başlatımlı (3D'siz) tahsilat.
create table recurring_payments (
    id              text primary key,
    merchant_id     text not null,
    mode            text not null check (mode in ('test','live')),
    card_id         text not null,
    customer_ref    text not null default '',
    amount          bigint not null check (amount > 0),
    currency        text not null default 'TRY',
    description     text not null default '',
    interval_unit   text not null check (interval_unit in ('day','week','month','year')),
    interval_count  int not null default 1 check (interval_count between 1 and 365),
    anchor_at       timestamptz not null,               -- dönem tarihleri buna göre hesaplanır (kayma olmaz)
    next_run_at     timestamptz,
    status          text not null default 'active' check (status in ('active','paused','past_due','cancelled','completed')),
    run_count       int not null default 0,             -- başarılı tahsilat sayısı
    max_runs        int,                                -- null = süresiz
    retry_count     int not null default 0,             -- mevcut dönemdeki başarısız deneme sayısı
    max_retries     int not null default 3,
    retry_hours     int not null default 24,
    last_payment_id text,
    last_error      text not null default '',
    metadata        jsonb not null default '{}',
    locked_until    timestamptz,
    created_by      text not null default '',
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    cancelled_at    timestamptz
);
create index recurring_payments_merchant on recurring_payments (merchant_id, mode, created_at desc);
create index recurring_payments_due on recurring_payments (next_run_at) where status = 'active';
create index recurring_payments_card on recurring_payments (card_id);

-- Her tahsilat denemesi.
create table recurring_runs (
    id            bigserial primary key,
    recurring_id  text not null references recurring_payments(id) on delete cascade,
    cycle         int not null,
    attempt       int not null,
    payment_id    text,
    status        text not null,
    amount        bigint not null,
    error         text not null default '',
    created_at    timestamptz not null default now()
);
create index recurring_runs_recurring on recurring_runs (recurring_id, id desc);
