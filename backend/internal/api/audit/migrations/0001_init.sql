create table audit_logs (
    id          bigserial primary key,
    actor_id    text not null default '',
    actor_email text not null default '',
    actor_role  text not null default '',
    merchant_id text not null default '',
    action      text not null,
    entity      text not null default '',
    entity_id   text not null default '',
    meta        jsonb not null default '{}',
    ip          text not null default '',
    created_at  timestamptz not null default now()
);
create index audit_logs_merchant_idx on audit_logs (merchant_id, id desc);
create index audit_logs_action_idx on audit_logs (action, id desc);
