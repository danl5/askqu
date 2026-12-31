-- 0008_feedback_access.sql
-- Phase 2/3: document feedback queue + source access requests.
-- (Search query logging reuses the existing query_logs table from 0001.)

create table doc_feedback (
  id uuid primary key default gen_random_uuid(),
  document_id uuid not null references documents(id) on delete cascade,
  reporter_user_id text not null,
  -- wrong: factually wrong; outdated: stale; wrong_perspective: right facts,
  -- wrong audience/version; duplicate: overlaps another doc.
  kind text not null check (kind in ('wrong', 'outdated', 'wrong_perspective', 'duplicate')),
  comment text not null default '',
  status text not null default 'open' check (status in ('open', 'resolved')),
  resolved_by text,
  resolved_at timestamptz,
  created_at timestamptz not null default now()
);

create index doc_feedback_open_idx on doc_feedback (status, created_at desc);
create index doc_feedback_doc_idx on doc_feedback (document_id) where status = 'open';

create table source_access_requests (
  id uuid primary key default gen_random_uuid(),
  source_id uuid not null references source_connections(id) on delete cascade,
  requester_user_id text not null,
  message text not null default '',
  status text not null default 'pending' check (status in ('pending', 'approved', 'denied')),
  decided_by text,
  decided_at timestamptz,
  created_at timestamptz not null default now()
);

-- One open request per (source, requester); re-request after a denial is allowed.
create unique index source_access_requests_pending_idx
  on source_access_requests (source_id, requester_user_id) where status = 'pending';
create index source_access_requests_source_idx on source_access_requests (source_id, status, created_at desc);
