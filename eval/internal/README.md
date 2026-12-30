# AskQu internal holdout (v0.1)

This is the **internal-like blind holdout** from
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
  'DROP DATABASE IF EXISTS kb_internal_eval; CREATE DATABASE kb_internal_eval;'

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_internal_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbevalseed -fixtures eval/internal/fixture.json \
  -manifest eval/internal/manifest.json -reset -workers 8

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_internal_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbeval -queries eval/internal/queries.jsonl \
  -manifest eval/internal/manifest.json -user alice -k 10 \
  -json eval/internal/report.json

python3 eval/tools/report_stats.py \
  --queries eval/internal/queries.jsonl \
  --report eval/internal/report.json \
  --iterations 2000 --json eval/internal/stats-analysis.json
```

Results, mutation runs and caveats: [REPORT.md](REPORT.md).
