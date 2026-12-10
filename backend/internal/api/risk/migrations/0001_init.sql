-- Risk kuralları: yönlendirmeden önce değerlendirilir. Koşulları (ve varsa hız sınırını) tutan ilk etkin kural uygulanır.
create table risk_rules (
    id          text primary key,
    merchant_id text not null,
    name        text not null,
    priority    int  not null default 100,
    active      boolean not null default true,
    action      text not null check (action in ('block', 'require_3ds')),
    conditions  jsonb not null default '{}',
    velocity    jsonb,                          -- {key: card|ip|email, max, windowMinutes}
    hits        bigint not null default 0,
    last_hit_at timestamptz,
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    unique (merchant_id, name)
);
create index risk_rules_merchant_idx on risk_rules (merchant_id, priority);
