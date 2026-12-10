-- Ödeme sayfasından kart kaydı (tekrarlayan ödeme / abonelik için).
alter table checkout_sessions add column save_card boolean not null default false;
alter table checkout_sessions add column customer_ref text not null default '';
