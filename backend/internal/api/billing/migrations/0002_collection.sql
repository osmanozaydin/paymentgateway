-- Abonelik ücretlerinin kayıtlı karttan otomatik tahsili: dönemler, kart, gecikme durumu ve tahsilat kayıtları.
alter table subscriptions add column status text not null default 'active' check (status in ('active', 'past_due'));
alter table subscriptions add column current_period_start timestamptz;
alter table subscriptions add column current_period_end timestamptz;   -- null = otomatik yenileme yok (ücretsiz / yönetici ataması / eski kayıt)
alter table subscriptions add column card_id text;                     -- platform hesabının kart kasasındaki kart (customer_ref = üye işyeri)
alter table subscriptions add column past_due_since timestamptz;
alter table subscriptions add column retry_count int not null default 0;
alter table subscriptions add column next_retry_at timestamptz;
alter table subscriptions drop constraint subscriptions_source_check;
alter table subscriptions add constraint subscriptions_source_check check (source in ('merchant', 'admin', 'system'));
create index subscriptions_renewal_idx on subscriptions (current_period_end) where current_period_end is not null and price_monthly > 0;

-- Tahsilat kayıtları (ödeme belgesi; resmi fatura ayrıca düzenlenir).
create table billing_invoices (
    id                  text primary key,
    merchant_id         text not null references merchants (id) on delete cascade,
    kind                text not null check (kind in ('new', 'upgrade', 'renewal', 'card_update')),
    plan_code           text not null,
    plan_name           text not null,
    period_start        timestamptz,
    period_end          timestamptz,
    subtotal            bigint not null,          -- kuruş, KDV hariç
    vat_rate            int not null,
    vat                 bigint not null,
    total               bigint not null,
    status              text not null default 'open' check (status in ('open', 'paid', 'failed', 'void')),
    payment_id          text,
    checkout_session_id text,
    checkout_url        text not null default '',
    attempts            int not null default 0,
    last_error          text not null default '',
    pending             jsonb not null default '{}', -- ödeme onaylanınca uygulanacak paket değişikliği (sözleşme onayı dahil)
    created_at          timestamptz not null default now(),
    updated_at          timestamptz not null default now(),
    paid_at             timestamptz
);
create index billing_invoices_merchant_idx on billing_invoices (merchant_id, created_at desc);
create index billing_invoices_open_idx on billing_invoices (created_at) where status = 'open';
create unique index billing_invoices_renewal_idx on billing_invoices (merchant_id, period_start) where kind = 'renewal';
