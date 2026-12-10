-- BIN (kartın ilk 6-8 hanesi) → banka / marka / tür bilgisi.
create table bins (
    bin         text primary key check (bin ~ '^[0-9]{6,8}$'),
    brand       text not null default '',   -- visa | mastercard | maestro | troy | amex | diners | discover | jcb | unionpay
    card_type   text not null default 'credit' check (card_type in ('credit', 'debit', 'prepaid')),
    family      text not null default '',   -- bonus | world | maximum | axess | paraf ... (varsa)
    issuer_key  text not null default '',   -- garanti | isbank | akbank | yapikredi ...
    issuer_name text not null default '',
    country     text not null default 'TR',
    source      text not null default 'seed',  -- seed | import | provider
    updated_at  timestamptz not null default now()
);
create index bins_issuer_idx on bins (issuer_key);
