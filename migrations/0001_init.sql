-- 0001_init.sql — team knowledge base schema
--
-- Run with a PostgreSQL role that can create extensions. The schema is the
-- source of truth for documents, versions, ACLs, metadata, audit and outbox.
-- Search chunks/embeddings are derived data and can be rebuilt.

create extension if not exists pg_trgm;

-- ── identity / authorization abstraction ─────────────────────────────────
-- Policy never references source-team names directly: it references KBGroup.

create table kb_groups (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  description text,
  created_by text,
  created_at timestamptz not null default now()
);

create table kb_group_members (
  kb_group_id uuid not null references kb_groups(id) on delete cascade,
  member_type text not null check (member_type in ('user', 'okta_group')),
  member_id text not null,
  source text not null default 'manual' check (source in ('manual', 'okta_import')),
  created_at timestamptz not null default now(),
  primary key (kb_group_id, member_type, member_id)
);

create table users (
  id text primary key,                    -- stable principal id (e.g. Okta sub)
  email text not null unique,             -- needed for Glean X-Glean-ActAs / UI
  display_name text,
  active boolean not null default true,
  updated_at timestamptz not null default now()
);

-- ── sources / spaces ─────────────────────────────────────────────────────

create table source_connections (
  id uuid primary key default gen_random_uuid(),
  kind text not null check (kind in ('github', 'confluence', 'native')),
  display_name text not null,
  config jsonb not null default '{}'::jsonb,  -- repo/space/selectors; never secrets
  status text not null default 'active' check (status in ('active', 'paused', 'error')),
  last_synced_at timestamptz,
  last_acl_synced_at timestamptz,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  unique (kind, display_name)
);

create table spaces (
  id uuid primary key default gen_random_uuid(),
  name text not null unique,
  source_connection_id uuid not null references source_connections(id),
  default_acl_group_id uuid not null references kb_groups(id), -- explicit, e.g. all-employees
  created_at timestamptz not null default now()
);

create table source_group_mappings (
  source_connection_id uuid not null references source_connections(id) on delete cascade,
  source_group_id text not null,
  kb_group_id uuid not null references kb_groups(id),
  created_at timestamptz not null default now(),
  primary key (source_connection_id, source_group_id)
);

create table source_cursors (
  source_connection_id uuid not null references source_connections(id) on delete cascade,
  scope text not null,                    -- e.g. repo/branch or confluence/space
  cursor jsonb not null default '{}'::jsonb,
  updated_at timestamptz not null default now(),
  primary key (source_connection_id, scope)
);

-- ── documents and their immutable content versions ───────────────────────

create table documents (
  id uuid primary key default gen_random_uuid(),
  space_id uuid not null references spaces(id),
  source_connection_id uuid not null references source_connections(id),
  external_id text not null,              -- repo:path / confluence:pageId / native:[doc_id]
  source_url text not null,
  source_version text,                    -- commit SHA / page version / native version number
  source_updated_at timestamptz,
  title text not null,
  summary text,
  doc_type text not null default 'note',
  domain text[] not null default '{}',
  audience text[] not null default '{}',
  applies_to text[] not null default '{}',
  owner_type text not null check (owner_type in ('user', 'group')),
  owner_id text not null,
  creator_id text not null,
  status text not null default 'draft'
    check (status in ('draft', 'active', 'deprecated', 'superseded', 'source_deleted')),
  acl_mode text not null default 'inherit' check (acl_mode in ('inherit', 'restricted')),
  freshness_policy text not null default 'evergreen'
    check (freshness_policy in ('evergreen', 'review_on_signal', 'scheduled_review')),
  canonical_doc_id uuid references documents(id),
  superseded_by uuid references documents(id),
  reviewed_at timestamptz,
  review_due_at timestamptz,
  content_hash text,
  indexed_version text,
  indexed_at timestamptz,
  lock_version integer not null default 1,   -- optimistic concurrency for UI edits
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  unique (source_connection_id, external_id)
);

create index documents_space_status_idx on documents (space_id, status);
create index documents_owner_idx on documents (owner_type, owner_id);
create index documents_domain_gin on documents using gin (domain);
create index documents_source_updated_idx on documents (source_updated_at desc);

create table document_versions (
  id bigserial primary key,
  doc_id uuid not null references documents(id) on delete cascade,
  source_version text,
  content_markdown text not null,
  content_hash text not null,
  fetched_at timestamptz not null default now(),
  created_by text,                         -- null for connector fetch; user id for native
  change_note text
);

create index document_versions_doc_idx on document_versions (doc_id, id desc);
create index document_versions_hash_idx on document_versions (doc_id, content_hash);

create table document_acl_entries (
  doc_id uuid not null references documents(id) on delete cascade,
  principal_type text not null check (principal_type in ('user', 'group')),
  principal_id text not null,
  added_by text not null,
  added_at timestamptz not null default now(),
  primary key (doc_id, principal_type, principal_id)
);

-- Source-derived effective permission snapshot. valid=false means unknown:
-- the service must deny (fail-closed), never interpret unknown as allow-all.
create table source_acl_snapshots (
  doc_id uuid primary key references documents(id) on delete cascade,
  allow_all boolean not null default false,
  allowed_users text[] not null default '{}',
  allowed_groups text[] not null default '{}',  -- KBGroup ids / names
  valid boolean not null default false,
  computed_at timestamptz,
  invalid_reason text
);

-- ── derived chunks, full-text and dense embeddings ────────────────────────

create table chunks (
  id uuid primary key default gen_random_uuid(),
  doc_id uuid not null references documents(id) on delete cascade,
  version_id bigint not null references document_versions(id) on delete cascade,
  anchor text not null,
  heading_path text[] not null default '{}',
  ordinal integer not null,
  body text not null,
  search_text text not null,              -- heading path + title + summary + body, composed by ingest
  token_count integer,
  content_hash text not null,
  tsv tsvector generated always as (to_tsvector('simple', search_text)) stored,
  unique (version_id, ordinal)
);

create index chunks_doc_idx on chunks (doc_id);
create index chunks_tsv_gin on chunks using gin (tsv);
create index chunks_search_text_trgm on chunks using gin (search_text gin_trgm_ops);

-- ── tags / relations / feedback ──────────────────────────────────────────

create table tags (
  id uuid primary key default gen_random_uuid(),
  namespace text not null,               -- domain | audience | topic | generic
  name text not null,
  aliases text[] not null default '{}',
  active boolean not null default true,
  unique (namespace, name)
);

create table document_tags (
  doc_id uuid not null references documents(id) on delete cascade,
  tag_id uuid not null references tags(id),
  source text not null default 'human' check (source in ('human', 'llm', 'import')),
  confidence numeric,
  state text not null default 'accepted'
    check (state in ('suggested', 'accepted', 'rejected')),
  confirmed_by text,
  confirmed_at timestamptz,
  primary key (doc_id, tag_id)
);

create table document_relations (
  from_doc_id uuid not null references documents(id) on delete cascade,
  to_doc_id uuid not null references documents(id) on delete cascade,
  relation text not null
    check (relation in ('view_of', 'duplicate_of', 'supersedes', 'related')),
  note text,
  created_by text,
  created_at timestamptz not null default now(),
  primary key (from_doc_id, to_doc_id, relation),
  check (from_doc_id <> to_doc_id)
);

create table feedback (
  id bigserial primary key,
  doc_id uuid references documents(id) on delete set null,
  query_id uuid,
  user_id text not null,
  kind text not null check (kind in ('incorrect', 'outdated', 'wrong_scope', 'duplicate', 'other')),
  message text,
  state text not null default 'open' check (state in ('open', 'triaged', 'resolved', 'rejected')),
  created_at timestamptz not null default now(),
  resolved_at timestamptz
);

-- ── audit / observability / work queue ───────────────────────────────────

create table audit_events (
  id bigserial primary key,
  ts timestamptz not null default now(),
  actor_user_id text,
  actor_agent text,                       -- e.g. "cursor" / "mcp" (null for UI actions)
  action text not null,
  resource_type text not null,
  resource_id text not null,
  before jsonb,
  after jsonb,
  request_id text,
  reason text
);

create index audit_events_resource_idx on audit_events (resource_type, resource_id, ts desc);

create table query_logs (
  id uuid primary key default gen_random_uuid(),
  ts timestamptz not null default now(),
  principal_id text not null,
  query text not null,
  filters jsonb not null default '{}'::jsonb,
  result_doc_ids uuid[] not null default '{}',
  latency_ms integer,
  meta jsonb not null default '{}'::jsonb
);

create index query_logs_ts_idx on query_logs (ts desc);

create table outbox (
  id bigserial primary key,
  aggregate_type text not null,
  aggregate_id text not null,
  event_type text not null,
  payload jsonb not null,
  status text not null default 'pending'
    check (status in ('pending', 'processing', 'done', 'failed')),
  attempts integer not null default 0,
  available_at timestamptz not null default now(),
  last_error text,
  created_at timestamptz not null default now()
);

create index outbox_pending_idx on outbox (status, available_at);
