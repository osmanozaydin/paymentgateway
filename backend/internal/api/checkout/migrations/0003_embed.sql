-- Gömülü ödeme formu (JS SDK ile iframe): sonuç tam sayfa yönlendirme yerine postMessage ile üst pencereye bildirilir.
alter table checkout_sessions add column embed boolean not null default false;
