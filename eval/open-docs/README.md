**English** | [中文](README.zh-CN.md)

# AskQu open-docs holdout (v0.1) + v1 corpus

> Renamed from `eval/internal/` on 2026-12-30 (v1 public/private reclassification). The corpus is AskQu's own public Apache-2.0 docs; the old name was misleading.

> **v1 (in progress):** `sources/` holds pinned public documentation snapshots
> (Kubernetes / Prometheus / Helm / PostgreSQL, with LICENSE + pinned commit in
> `sources/SOURCES.md`; reproduce with `sources/fetch.sh`, verify with
> `sha256sum -c sources/SHA256SUMS`). `prepare_v1.py` builds `v1/` — 856
> section docs from 52 files with a document-disjoint dev/holdout split
> (holdout: 13 repo docs incl. the 81 v0.1 cases + 20 source docs; dev: 19
> source docs; split design locked by user 2026-12-30). v1 query authoring is
> the next work item. The frozen v0.1 files below are never touched.

This is the **public open-docs blind holdout** from
[docs/eval-plan.md](../../docs/eval-plan.md). It is frozen: changes to live
project docs must not silently change this set. It is a first version, not a
replacement for a later holdout built from real pilot documents + real query
logs + a second independent annotator.

## Corpus

- Source: 13 AskQu Markdown docs (README, guides, design, summary design,
  evaluation docs, K8s docs, loadtest). `PROGRESS.md` is intentionally excluded.
- Split at Markdown headings using the same heading rules as `chunker`:
  **200 section documents**.
- Section-level gold: each `doc_key` is
  `<file path>#<section heading>` (for example
  `docs/USER_GUIDE.md#2. 搜索与阅读`).
- Frozen metadata:
  - `docs/eval-research.md` (20 sections) is `restricted` to
    `security-secret`; alice must not see it.
  - `loadtest/README.md` (2 sections) is `deprecated`.
  - Remaining docs have `doc_type`, `domain` and `tags` for filter tests.
- `fixture.json`, `sections.jsonl`, `queries.jsonl` and `stats.json` are
  committed. `prepare.py` is the generator; run it only when creating a new
  holdout version.

## Queries (81 cases)

| bucket | n | note |
|---|---:|---|
| exact | 15 | identifiers / API / config / error names |
| fuzzy | 16 | paraphrases in Chinese |
| mixed | 10 | exact token + natural language |
| multi | 10 | requires evidence from multiple sections |
| ambiguous | 5 | multiple valid sections/answers |
| filter | 10 | explicit `doc_type` / `domain` / `tag` |
| no_answer | 10 | unsupported/absent features; expected empty |
| permission | 3 | only in restricted docs; expected empty, no leak |
| lifecycle | 2 | only in deprecated docs; expected empty |
| **total** | **81** | **66 answerable + 15 negative** |

All answerable labels list one or more section-level `gold` doc keys. Negative
cases list no gold; permission/lifecycle cases list `must_not_return_keys` for
the forbidden sections.

## Run

```bash
psql -h localhost -p 55432 -U postgres -d postgres -c \
  'DROP DATABASE IF EXISTS kb_open_docs_eval; CREATE DATABASE kb_open_docs_eval;'

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_open_docs_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbevalseed -fixtures eval/open-docs/fixture.json \
  -manifest eval/open-docs/manifest.json -reset -workers 8

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_open_docs_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbeval -queries eval/open-docs/queries.jsonl \
  -manifest eval/open-docs/manifest.json -user alice -k 10 \
  -json eval/open-docs/report.json

python3 eval/tools/report_stats.py \
  --queries eval/open-docs/queries.jsonl \
  --report eval/open-docs/report.json \
  --iterations 2000 --json eval/open-docs/stats-analysis.json
```

Results, mutation runs and caveats: [REPORT.md](REPORT.md).
