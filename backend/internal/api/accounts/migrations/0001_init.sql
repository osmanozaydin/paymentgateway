-- Üye işyerinin tanımladığı sanal POS / ödeme kuruluşu hesapları.
create table provider_accounts (
    id                   text primary key,
    merchant_id          text not null,
    provider_code        text not null,
    name                 text not null,
    environment          text not null check (environment in ('test', 'live')),
    credentials_enc      text not null,                       -- AES-GCM ile şifreli JSON
    status               text not null default 'active' check (status in ('active', 'disabled')),
    priority             int  not null default 100,           -- küçük = önce
    weight               int  not null default 1 check (weight >= 0),
    currencies           text[] not null default '{TRY}',
    min_amount           bigint not null default 0,           -- kuruş
    max_amount           bigint,                              -- kuruş, null = sınırsız
    secure_mode          text not null default 'required' check (secure_mode in ('required', 'optional', 'off')),
    settings             jsonb not null default '{}',
    last_verified_at     timestamptz,
    last_verify_ok       boolean,
    last_verify_message  text not null default '',
    created_at           timestamptz not null default now(),
    updated_at           timestamptz not null default now(),
    unique (merchant_id, name)
);
create index provider_accounts_merchant_idx on provider_accounts (merchant_id, environment, status);

-- Komisyon matrisi: kart türü × köken × taksit (1..12).
create table commission_rates (
    id          bigserial primary key,
    account_id  text not null references provider_accounts (id) on delete cascade,
    card_type   text not null check (card_type in ('credit', 'debit', 'prepaid')),
    origin      text not null check (origin in ('domestic', 'foreign')),
    installment int  not null check (installment between 1 and 12),
    rate        numeric(7, 4) not null check (rate >= 0 and rate <= 100),   -- yüzde
    fixed_fee   bigint not null default 0 check (fixed_fee >= 0),           -- kuruş
    payout_days int  not null default 1 check (payout_days >= 0),           -- valör (gün)
    unique (account_id, card_type, origin, installment)
);
