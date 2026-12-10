-- Başarı oranına göre yönlendirme (success_rate) son 24 saatin denemelerini hesap bazında sayar.
create index if not exists payment_attempts_created_idx on payment_attempts (created_at, account_id) where op in ('sale', 'complete3ds');
