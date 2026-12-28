-- 0002_embeddings.sql — pgvector dense index (optional at first boot)
--
-- v1 pins the dense vector to 1024 dimensions (BGE-M3 candidate). Changing the
-- embedding model/dimension requires a new index generation and backfill.
-- Kept separate from 0001 so the control-plane schema can be tested on a
-- PostgreSQL without pgvector installed.

create extension if not exists vector;

create table chunk_embeddings (
  chunk_id uuid not null references chunks(id) on delete cascade,
  model text not null,
  embedding vector(1024) not null,
  created_at timestamptz not null default now(),
  primary key (chunk_id, model)
);

create index chunk_embeddings_hnsw
  on chunk_embeddings using hnsw (embedding vector_cosine_ops);
