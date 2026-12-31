-- Source ownership, soft delete, per-source secrets, and sync run history.
-- docs/source-management.md P0.

alter table source_connections
  add column if not exists owner_user_id text,
  add column if not exists created_by text not null default 'system',
  add column if not exists description text not null default '',
  add column if not exists deleted_at timestamptz;

-- Per-source credentials (e.g. a GitHub PAT), AES-256-GCM encrypted at rest
-- with KB_SECRET_KEY. One active secret per source; write-only over the API.
create table if not exists source_secrets (
  source_connection_id uuid primary key references source_connections(id) on delete cascade,
  kind text not null,
  ciphertext bytea not null,
  updated_at timestamptz not null default now()
);

-- One row per sync execution (periodic or manual), for the source detail UI.
create table if not exists source_sync_runs (
  id uuid primary key default gen_random_uuid(),
  source_connection_id uuid not null references source_connections(id) on delete cascade,
  started_at timestamptz not null default now(),
  finished_at timestamptz,
  status text not null default 'running', -- running | success | error
  added int not null default 0,
  updated int not null default 0,
  deleted int not null default 0,
  unchanged int not null default 0,
  error text not null default ''
);

create index if not exists source_sync_runs_source_started
  on source_sync_runs (source_connection_id, started_at desc);
