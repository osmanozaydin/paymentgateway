create table oidc_clients (
    client_id        text primary key,
    name             text not null,
    secret_hash      text not null default '',              -- boş = public istemci (yalnızca PKCE)
    redirect_uris    text[] not null,
    post_logout_uris text[] not null default '{}',
    requires         text not null default 'any' check (requires in ('any', 'tenant', 'staff')),
    created_at       timestamptz not null default now(),
    updated_at       timestamptz not null default now()
);

create table oidc_codes (
    code_hash      text primary key,
    client_id      text not null,
    user_id        text not null,
    tenant_id      text not null default '',
    session_hash   text not null default '',
    redirect_uri   text not null,
    code_challenge text not null,
    nonce          text not null default '',
    scope          text not null default '',
    auth_time      timestamptz not null default now(),
    amr            text[] not null default '{}',
    expires_at     timestamptz not null,
    used_at        timestamptz
);
create index oidc_codes_expires_idx on oidc_codes (expires_at);

create table oidc_refresh_tokens (
    token_hash   text primary key,
    family_id    text not null,
    client_id    text not null,
    user_id      text not null,
    tenant_id    text not null default '',
    session_hash text not null default '',
    scope        text not null default '',
    amr          text[] not null default '{}',
    expires_at   timestamptz not null,
    rotated_at   timestamptz,
    revoked_at   timestamptz,
    created_at   timestamptz not null default now()
);
create index oidc_refresh_family_idx on oidc_refresh_tokens (family_id);
create index oidc_refresh_session_idx on oidc_refresh_tokens (session_hash);
create index oidc_refresh_user_idx on oidc_refresh_tokens (user_id);

create table oidc_keys (
    kid         text primary key,
    alg         text not null default 'ES256',
    private_enc text not null,                              -- AES-GCM ile şifreli PKCS#8 PEM
    public_jwk  jsonb not null,
    created_at  timestamptz not null default now(),
    retired_at  timestamptz
);
