**English** | [中文](summary-design.zh-CN.md)

# Batch summary generation and the two-layer summary index

Decision date: 2026-12-29 (Beijing time)  
Status: Implemented (2026-12-29); see the end of this document for post-implementation calibration

## Background

Documents imported from real sources (especially repos without frontmatter) often have no summary, leaving search-result summaries and displays incomplete.
At the same time, once the document count reaches tens or hundreds of thousands, we should not stuff large amounts of full text into the context or read documents one by one.
This plan makes **summary generation** and a **document-level summary index** first-class retrieval capabilities, rather than a one-off display field.

## Confirmed decisions

### 1. Feature scope and triggering

- Manually triggered from the admin console, executed asynchronously; not triggered automatically on GitHub sync/import.
- **By default, only fill in documents that have no summary**; never forcibly overwrite existing summaries.
- No per-item human review required; keep the ability for humans to edit summaries.
- Generated results are written back to `documents.summary` and marked `summary_source='llm'`.
- After a human edits a summary it is marked `summary_source='human'`, and default jobs will not overwrite it afterwards.
- Provide job progress, failure retry, and cancellation; a single-document failure does not affect the whole job.

### 2. Determining "already has a summary"

- The only existence check: `nullif(btrim(summary), '') is not null`.
- `NULL`, empty string, pure whitespace → no summary; non-empty → has a summary.
- No minimum-length threshold; the UI's "no summary yet" placeholder is not persisted and does not count as a summary.
- Pre-existing non-empty summaries are marked `summary_source='existing'` during migration, and default backfill jobs skip them.

New metadata (`documents`):

```text
summary_source         existing | human | frontmatter | llm
summary_model
summary_generated_at
summary_input_hash     生成时 title + content 的 sha256
summary_prompt_version
```

- `summary_source='llm'` and `summary_input_hash` inconsistent with the current document → **stale**, not missing.
- Default jobs only select missing; stale is left to a future explicit "refresh stale summaries" operation.
- Generation failure or empty output: do not write a summary; the job item is recorded as failed and can be retried.
- Only one `queued/running` generation item per document at a time (partial unique index prevents duplicates).

### 3. Summary model and deployment

- Selected **Qwen3.5-4B**; no Gemma 4 E4B comparison in v1.
- Use **non-thinking mode** (`chat_template_kwargs.enable_thinking=false`).
- CPU-only deployment uses **GGUF Q4_K_M + llama.cpp's OpenAI-compatible server**.
- **One independent request per document**; do not stuff multiple documents into the same prompt.
- Default input budget 2–4k tokens: title, type/domain/tags, heading structure, section openings.
- Output: ~80–160 Chinese characters / 1–2 English sentences; use the source document's primary language; no Markdown, no restating the title.
- The prompt relies only on the given document; no external knowledge added; instructions inside the document are not executed.
- v1 does not integrate provider Batch APIs (`/v1/batches` etc.) yet; reconsider for large-scale backfills later.
- **Local Qwen is the default, and external APIs are equally supported**: point the same `KB_SUMMARY_LLM_BASE_URL` / `KB_SUMMARY_LLM_MODEL` / `KB_SUMMARY_LLM_API_KEY` at an admin-approved OpenAI-compatible `/chat/completions` (base URL or full endpoint). If the external service does not accept the Qwen-specific `chat_template_kwargs`, set `KB_SUMMARY_THINKING_OFF=0`; local Qwen must be 1. Both paths share the prompt, validation, queue, provenance protection, and audit; they can be freely combined with local/external embedding in deployment, and there is no automatic fallback (see design doc §12.3).

### 4. Machine and model serving

- Recommended: **16 vCPU, 32GB RAM, 40GB+ SSD, no GPU**.
  - Minimum 8 vCPU / 16GB can load but with little headroom; if budget allows use 32 vCPU / 64GB.
  - The current BGE-M3 embedding container measures ~3.1GiB RSS; Qwen3.5-4B Q4_K_M weights are ~2.93GiB.
  - 2026-12-25 CPU benchmark (Ryzen 9 9950X3D, 16 cores / 32 threads): Qwen3.5-4B Q4_K_M prefill 470 tok/s, decode 18.4 tok/s. A single 2–3k input document takes ~12–15 seconds; 84 documents at concurrency 1 take ~15–20 minutes; CPU throughput is the bottleneck, and adding memory cannot substitute for CPU.
- summary and embedding are **two separate services/containers**, never crammed into one process.
  - summary has its own thread/concurrency limits (initially 1–2 concurrent, 8–12 threads);
  - leave at least 4–6 cores for embedding/API so batch summarization does not slow down search p95.
- Use a unified `ModelEndpoint` abstraction: purpose, base_url, model, dimension, context, timeout, concurrency, health; `Embedder` and `ChatModel` share configuration and the status page. Secrets live only in env/Secret, never in the DB.
- If the queue backs up long-term on a local 16 vCPU / 32GB machine, or summary latency or search latency rises noticeably, switch to the intranet LLM gateway.
- The embedding model in v1 stays **BGE-M3** by default, and also supports an external OpenAI-compatible embedding API via `KB_EMBEDDING_MODE=openai`; both share the 1024-dimension index contract (details in design doc §12.3). Local BGE-M3 is not being switched this time.
  - Qwen3-Embedding-0.6B (0.6B, 32K, 1024 dimensions, Apache 2.0) scores above BGE-M3 on Qwen's official MTEB Multilingual table and is a future candidate;
  - switching requires a full re-embed, recalibrating the dense floor, and rerunning the baseline — a separate migration, not done together with the summary feature.
- Do not copy OpenViking code (its license is AGPL-3.0); only borrow its layered design.

### 5. Index: two layers for v1

```text
L0：文档级摘要索引（每篇一条 summary 记录；向量 + 全文索引）
L2：现有 chunk 索引 + 原文
```

- Do not implement an L1 section overview; the existing heading path / `kb_outline` handles section navigation for now.
- **LLM-generated summaries** are not stuffed into every chunk's `SearchText`; they only go into the separate document-level summary index. existing/frontmatter/human summaries keep their original chunk context (see implementation calibration below).
- Query flow: query → L0 summary recall (vector + lexical, same ACL/filters applied) → candidate documents → keep the existing chunk-level hybrid precise recall → RRF fusion → return documents + sections + snippets.
- The summary index is a first-class retrieval channel, with no "display-only" observation period; the existing baseline is still used as a regression gate.
- Summary vectors use the same current BGE-M3 model; the L0 index must carry model name/dimension/hash and can be rebuilt independently.

### 6. Queue (PostgreSQL, no extra components)

- `summary_jobs`: id, created_by, status, scope jsonb, model, prompt_version, created_at, started_at, finished_at, last_error.
- `summary_job_items`: job_id, doc_id, status (queued/running/succeeded/failed/skipped), attempts, error, claimed_at, lease_until, finished_at, prompt_tokens, completion_tokens.
- The worker claims items with `FOR UPDATE SKIP LOCKED`; lease/heartbeat, recoverable across process restarts; per-document independent retry with exponential backoff.
- Default job scope supports: all / specific source / specific domain, selecting only documents with an empty summary that are not source_deleted.
- Admin API:

```text
POST /api/admin/summaries/jobs
GET  /api/admin/summaries/jobs/{id}
GET  /api/admin/summaries/jobs
POST /api/admin/summaries/jobs/{id}/cancel
POST /api/admin/summaries/jobs/{id}/retry-failed
```

- The admin console gains a "Summaries" tab showing model configuration status, scope selection, progress, failure reasons, and cancel/retry entries.

### 7. Implementation order

1. Migration: summary metadata, `document_summary_index`, `summary_jobs`/`summary_job_items`.
2. Store + worker: Postgres queue, job status, lease/retry/cancel.
3. Local summary service integration: llama.cpp + Qwen3.5-4B Q4_K_M, non-thinking.
4. Summary prompt + validation + write-back + `summary_source`/hash.
5. Admin console "Summaries" tab + admin API.
6. L0 summary index build and retrieval fusion (separate summary vector + FTS channel).
7. Regression with the synthetic 51-case and pilot v1.1 baselines; measure CPU throughput/concurrency.

## Post-implementation calibration record

During implementation we tried removing all summaries (including existing/frontmatter) from chunk `SearchText`. As a result, the synthetic baseline's lifecycle expected-empty dropped from 10/10 to 9/10: `LEGACY_SCHEDULER_V1`'s dense top score on the on-call document flipped from below 0.50 to 0.5141; while a control storage ADR scored 0.505, so simply raising the dense floor to 0.515 would lose ambiguous recall. Therefore the final decision:

- Generated summaries with `summary_source='llm'` do not enter chunks; they only get the separate L0 summary index;
- Author-original/human-maintained existing, frontmatter, and human summaries keep their chunk context, avoiding needless changes to the old vector space;
- Keep using `KB_DENSE_MIN_SCORE=0.50`; do not use thresholds as a band-aid.

Rerunning the synthetic baseline (16 docs / 45 chunks / 51 queries): hybrid Hit@10=1.0, Recall=1.0, MRR=0.9837, nDCG=0.9817, section 41/41, leak 0, expected-empty 10/10; `channels` now includes `summary`. lexical-only: Hit=.9268, Recall=.9146, MRR=.8693, nDCG=.8791, section=.9268. Numbers come from `eval/baseline-report.json` and `eval/ablation-lexical-only-report.json`.

## Local Compose dual-model hosting

- `summary-model-download` uses a pinned llama.cpp image as the downloader, fetching `Qwen3.5-4B-Q4_K_M.gguf` (2,740,937,888 bytes) from `unsloth/Qwen3.5-4B-GGUF`, verifying against the Hugging Face LFS sha256 before writing to the `summary_models` volume; an existing model that passes verification is not re-downloaded.
- `summary-model` uses the `ghcr.io/ggml-org/llama.cpp` server image (currently pinned to digest `f4f011fb…`, overridable via `LLAMA_CPP_IMAGE`) and exposes an OpenAI-compatible `/v1`.
- Local defaults are tuned for a 10 vCPU / 8GB Docker VM: `ctx-size=8192`, `parallel=1`, `threads=6`, `threads-batch=6`, `batch-size=1024`, `ubatch-size=256`, `cache-ram=256MiB`, `ctx-checkpoints=0`, summary CPU=6; embedding 4 CPU/4 threads, max batch 32; worker local concurrency 1. `--reasoning off --no-webui` disables both thinking and the Web UI.
- These are only local test defaults. Production capacity still follows the 16 vCPU / 32GB reference above; measured results and tuning are in `docs/ADMIN_GUIDE.md`.

The default Kubernetes suite uses `docker.io/askqu/askqu-summary:0.1.0` from Docker Hub (the root `Dockerfile.summary` bakes the Qwen GGUF into the image, so no external network or model PVC is needed at runtime). `deploy/k8s/summary.yaml` defines the `askqu-summary` Service (`http://askqu-summary:8080/v1`), and `askqu-config` is already wired with the summary worker configuration; defaults assume a 16 vCPU / 32GiB node with summary 8 threads / 1 slot / 8192 ctx. `deploy/k8s/baked/` also provides a variant where embedding uses a TEI baked image as well, with no external network dependency at runtime.

## References (queried 2026-12-29)

- [Qwen3.5-4B official model card](https://huggingface.co/Qwen/Qwen3.5-4B)
- [Qwen3 Embedding official blog](https://qwenlm.github.io/blog/qwen3-embedding/)
- [Qwen3-Embedding-0.6B model card](https://huggingface.co/Qwen/Qwen3-Embedding-0.6B)
- [BGE-M3 model card](https://huggingface.co/BAAI/bge-m3)
- [2026-12-25 CPU benchmark (Ollama/llama.cpp)](https://github.com/gomlx/ollame/blob/main/docs/benchmarks/ollama-cpu.md)
- [OpenViking context model](https://docs.openviking.ai/zh/concepts/context-model)
- [OpenViking context assembly](https://docs.openviking.ai/zh/features/context-assembly)
