-- Kart kasası: tekrarlayan / tek tıkla ödeme için saklanan kartlar.
-- Kart numarası yalnızca AES-256-GCM ile şifreli (AAD = kart kimliği) tutulur; CVV hiçbir koşulda saklanmaz.
create table cards (
    id            text primary key,                  -- card_...
    merchant_id   text not null,
    mode          text not null check (mode in ('test', 'live')),
    customer_ref  text not null default '',          -- üye işyerinin kendi müşteri kimliği
    status        text not null check (status in ('pending', 'active', 'deleted')),
    pan_enc       text not null,
    fingerprint   text not null,                     -- anahtarlı HMAC(PAN): aynı kartın tekrar kaydını tanır
    bin           text not null default '',
    last4         text not null default '',
    brand         text not null default '',
    card_type     text not null default '',
    issuer        text not null default '',
    origin        text not null default '',
    exp_month     text not null,
    exp_year      text not null,
    holder        text not null default '',
    payment_id    text,                              -- kaydı başlatan ödeme (pending iken)
    last_used_at  timestamptz,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now()
);
create index cards_customer_idx on cards (merchant_id, mode, customer_ref, created_at desc) where status = 'active';
create unique index cards_unique_active_idx on cards (merchant_id, mode, customer_ref, fingerprint) where status = 'active';
create index cards_pending_idx on cards (payment_id) where status = 'pending';

alter table payments add column card_id text;
