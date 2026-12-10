create table users (
    id                   text primary key,                       -- usr_...
    email                text not null,
    name                 text not null default '',
    password_hash        text not null,
    email_verified       boolean not null default false,
    status               text not null default 'active' check (status in ('active', 'disabled')),
    platform_roles       text[] not null default '{}',           -- super_admin | admin | support | finance
    totp_secret_enc      text not null default '',
    totp_pending_enc     text not null default '',
    totp_enabled         boolean not null default false,
    totp_last_step       bigint not null default 0,              -- aynı kodun tekrar kullanımını engeller
    backup_codes         text[] not null default '{}',           -- SHA-256 özetleri
    must_change_password boolean not null default false,
    failed_attempts      int not null default 0,
    locked_until         timestamptz,
    last_login_at        timestamptz,
    created_at           timestamptz not null default now(),
    updated_at           timestamptz not null default now()
);
create unique index users_email_idx on users (lower(email));

create table tenants (
    id         text primary key,                                 -- ten_...
    name       text not null,
    status     text not null default 'active' check (status in ('active', 'disabled')),
    created_at timestamptz not null default now()
);

create table memberships (
    user_id    text not null references users (id) on delete cascade,
    tenant_id  text not null references tenants (id) on delete cascade,
    role       text not null check (role in ('owner', 'admin', 'developer', 'finance', 'viewer')),
    created_at timestamptz not null default now(),
    primary key (user_id, tenant_id)
);
create index memberships_tenant_idx on memberships (tenant_id);

create table sessions (
    id_hash          text primary key,                           -- SHA-256(çerez değeri)
    user_id          text not null references users (id) on delete cascade,
    active_tenant_id text,
    mfa_verified     boolean not null default false,
    ip               text not null default '',
    user_agent       text not null default '',
    created_at       timestamptz not null default now(),
    last_seen_at     timestamptz not null default now(),
    expires_at       timestamptz not null,
    revoked_at       timestamptz
);
create index sessions_user_idx on sessions (user_id) where revoked_at is null;

create table password_resets (
    token_hash text primary key,
    user_id    text not null references users (id) on delete cascade,
    expires_at timestamptz not null,
    used_at    timestamptz
);

create table email_verifications (
    token_hash text primary key,
    user_id    text not null references users (id) on delete cascade,
    expires_at timestamptz not null,
    used_at    timestamptz
);

create table invitations (
    token_hash  text primary key,
    tenant_id   text not null references tenants (id) on delete cascade,
    email       text not null,
    role        text not null check (role in ('admin', 'developer', 'finance', 'viewer')),
    invited_by  text not null default '',
    expires_at  timestamptz not null,
    accepted_at timestamptz,
    created_at  timestamptz not null default now()
);
create index invitations_tenant_idx on invitations (tenant_id);

create table auth_events (
    id         bigserial primary key,
    user_id    text not null default '',
    event      text not null,               -- login_ok | login_failed | logout | password_changed | mfa_enabled ...
    ip         text not null default '',
    user_agent text not null default '',
    meta       jsonb not null default '{}',
    created_at timestamptz not null default now()
);
create index auth_events_user_idx on auth_events (user_id, id desc);
