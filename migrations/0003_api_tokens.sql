-- Per-user access tokens for API/MCP clients. Only a SHA-256 hash is stored;
-- the raw token is shown once at creation time.

create table api_tokens (
  id uuid primary key default gen_random_uuid(),
  user_id text not null references users(id) on delete cascade,
  name text not null,
  token_hash text not null unique,
  token_prefix text not null,
  created_at timestamptz not null default now(),
  expires_at timestamptz,
  revoked_at timestamptz,
  last_used_at timestamptz
);

create index api_tokens_user_idx on api_tokens (user_id);
create index api_tokens_lookup_idx on api_tokens (token_hash);
