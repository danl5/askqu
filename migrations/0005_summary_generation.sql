-- 0005_summary_generation.sql — LLM summaries and the document-level L0 index
--
-- Summary generation is manual and asynchronous. The default job only selects
-- documents whose summary is empty after trimming. Existing summaries are
-- left untouched and marked as "existing"; LLM-written summaries carry their
-- model and input hash so they can be identified and refreshed consciously.

alter table documents
  add column if not exists summary_source text,
  add column if not exists summary_model text,
  add column if not exists summary_generated_at timestamptz,
  add column if not exists summary_input_hash text,
  add column if not exists summary_prompt_version text;

update documents
set summary_source = 'existing'
where summary_source is null and nullif(btrim(summary), '') is not null;

create index if not exists documents_missing_summary_idx
  on documents (id)
  where coalesce(btrim(summary), '') = '';

-- L0 document-level summary index. This is intentionally separate from chunks:
-- a summary is a short whole-document representation used for candidate recall,
-- while chunks remain the L2 evidence-bearing index.
create table if not exists document_summary_index (
  doc_id uuid primary key references documents(id) on delete cascade,
  search_text text not null,
  summary_text text not null,
  source_hash text not null default '',
  embedding vector(1024),
  embedding_model text not null default '',
  tsv tsvector generated always as (to_tsvector('simple', search_text)) stored,
  updated_at timestamptz not null default now()
);

create index if not exists document_summary_index_tsv_gin
  on document_summary_index using gin (tsv);

create index if not exists document_summary_index_hnsw
  on document_summary_index using hnsw (embedding vector_cosine_ops);

create table if not exists summary_jobs (
  id uuid primary key default gen_random_uuid(),
  created_by text not null,
  status text not null default 'running'
    check (status in ('running', 'succeeded', 'partial', 'failed', 'cancelled')),
  scope jsonb not null default '{}'::jsonb,
  model text not null default '',
  prompt_version text not null default '',
  created_at timestamptz not null default now(),
  started_at timestamptz not null default now(),
  finished_at timestamptz,
  last_error text not null default ''
);

create table if not exists summary_job_items (
  job_id uuid not null references summary_jobs(id) on delete cascade,
  doc_id uuid not null references documents(id) on delete cascade,
  status text not null default 'queued'
    check (status in ('queued', 'running', 'succeeded', 'failed', 'skipped')),
  attempts int not null default 0,
  error text not null default '',
  claimed_at timestamptz,
  lease_until timestamptz,
  finished_at timestamptz,
  prompt_tokens int not null default 0,
  completion_tokens int not null default 0,
  primary key (job_id, doc_id)
);

create index if not exists summary_job_items_claim_idx
  on summary_job_items (status, job_id);

-- Two jobs must not generate the same document's summary at the same time.
create unique index if not exists summary_job_items_active_doc_idx
  on summary_job_items (doc_id)
  where status in ('queued', 'running');
