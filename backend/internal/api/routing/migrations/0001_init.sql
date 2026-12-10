-- Yönlendirme kuralları: koşullara uyan ödemeler için sıralı "adımlar" hesap adaylarını üretir.
create table routing_rules (
    id          text primary key,
    merchant_id text not null,
    name        text not null,
    priority    int  not null default 100,     -- küçük = önce değerlendirilir
    active      boolean not null default true,
    conditions  jsonb not null default '{}',   -- issuers, cardTypes, origins, brands, currencies, min/maxAmount, min/maxInstallment
    steps       jsonb not null default '[]',   -- [{type: issuer_bank|account|priority|lowest_cost|weighted, accountId?, accountIds?}]
    failover    jsonb not null default '{"enabled": true, "maxAttempts": 3}',
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    unique (merchant_id, name)
);
create index routing_rules_merchant_idx on routing_rules (merchant_id, priority);
