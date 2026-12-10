-- E-posta doğrulaması zorunlu hale geliyor (PGW_REQUIRE_EMAIL_VERIFICATION).
alter table email_verifications add column created_at timestamptz not null default now();
create index email_verifications_user_idx on email_verifications (user_id, created_at desc);

-- Bu özellikten önce kayıt doğrulaması yoktu; mevcut kullanıcılar kilitlenmesin diye doğrulanmış sayılır.
-- İstisna: 8 Aralık 2026 ve sonrasında açılan hesaplar. Bunlar tek bir IP'den yapılan otomatik toplu kayıt
-- saldırısıyla oluşturuldu; e-postalarını doğrulamadan panele/API'ye erişemezler.
update users set email_verified = true where email_verified = false and created_at < '2026-12-08T00:00:00Z';
