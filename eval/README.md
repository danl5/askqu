**English** | [中文](README.zh-CN.md)

# Retrieval evaluation dataset

Evaluations use JSONL: each line is a single JSON object representing one query. It corresponds to the evaluation spec in `docs/askqu-design.md` §11.

**See [BASELINE.md](BASELINE.md) for the official 1.0 baseline**: a fixed 16-document corpus, 51 queries, reproducible seeding, a full report, and a lexical-only ablation.

The current baseline only serves as a PR-level quick regression; for conclusions on external public datasets and the self-built blind-test plan, see [docs/eval-research.md](../docs/eval-research.md).

## Tiered evaluation (2026-12-30)

For the build plan, see [docs/eval-plan.md](../docs/eval-plan.md). The three tiers currently in place:

> 2026-12-30 plan adjustment: the project is open source, so public test sets cannot use internal team material. The former `eval/internal/` was based on the AskQu public repository docs (Apache-2.0) and was renamed directly to the public `eval/open-docs/` in v1 Phase 0 (the old path keeps a pointer README); real pilot data only goes into the private suite and is not committed. See [Public/private evaluation methodology and v1 plan](../docs/eval-dataset-v1-plan.md) for details.

| Tier | Data / entry | Role |
|---|---|---|
| L1 quick regression | [queries.1.0.jsonl](queries.1.0.jsonl) / [fixtures/corpus.1.0.json](fixtures/corpus.1.0.json) | 16 docs / 51 cases; PR-level smoke, not valid as external effectiveness evidence |
| L2 public anchor | [qasper-public/README.md](qasper-public/README.md) / [REPORT.md](qasper-public/REPORT.md) | QASPER validation, 4,352 section docs / 895 answerable; evidence retrieval with known paper context |
| L3 public-docs holdout | [open-docs/README.md](open-docs/README.md) / [REPORT.md](open-docs/REPORT.md) | AskQu public-docs frozen corpus, 200 section docs / 81 cases (66 answerable + 15 negative); primary acceptance for v0.1 |

Confidence intervals and paired comparisons:

```bash
python3 eval/tools/report_stats.py \
  --queries eval/queries.1.0.jsonl --report eval/baseline-report.json
python3 eval/tools/report_stats.py \
  --queries eval/open-docs/queries.jsonl --report eval/open-docs/report.json \
  --compare eval/open-docs/ablation-lexical-only.json
```

## Fields

| Field | Required | Meaning |
|---|---|---|
| `id` | yes | Stable case ID, e.g. `q-exact-001` |
| `query` | yes | The real user phrasing; do not use a document title directly as the question |
| `bucket` | yes | `exact` / `fuzzy` / `mixed` / `ambiguous` / `filter` / `no_answer` / `permission` / `lifecycle` |
| `gold` | required for buckets with non-empty results | Array: `{"doc_key":"…","anchor":"…","facts":["…"]}`; fixed fixtures use `doc_key` (resolved to doc_id via the manifest), or write `doc_id` directly; `anchor` is optional but strongly recommended |
| `acceptable_docs` | no | doc_ids of other acceptable documents |
| `must_not_return` | no | IDs of documents this principal is not allowed to see, or whose return would constitute a privilege violation; any occurrence counts as a leak |
| `must_not_return_keys` | no | must_not_return document keys resolved via the manifest (for fixed fixtures) |
| `doc_type` / `domain` / `audience` / `applies_to` / `tag` | no | Filter conditions passed to the retrieval service; filters can only narrow already-authorized candidates |
| `notes` | no | Annotation notes / reasons for ambiguity |

`doc_id` is the internal ID returned by `/api/docs` or `/api/docs/{id}`. `anchor` is the section anchor in `kb_outline` / search results.

`doc_key` is for fixed corpora: `kbevalseed` writes a manifest storing the `doc_key -> doc_id` mapping,
and `kbeval -manifest ...` resolves it before running.
When no manifest is provided, `doc_key` cases are rejected instead of being silently counted as no-answer.

## Running

```bash
KB_DATABASE_URL="postgres://postgres@localhost:5432/kb?sslmode=disable" \
go run ./cmd/kbeval -queries eval/queries.jsonl -user alice -k 10 -json eval/report.json
```

Seed + run for the fixed baseline:

```bash
KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbevalseed -fixtures eval/fixtures/corpus.1.0.json \
  -manifest eval/baseline-manifest.json -reset

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbeval -queries eval/queries.1.0.jsonl \
  -manifest eval/baseline-manifest.json -user alice -k 10 \
  -json eval/baseline-report.json
```

`kbevalseed -reset` runs `drop schema public cascade` and only accepts a disposable
database whose URL path contains `eval`. `KB_DENSE_MIN_SCORE` defaults to 0.50; setting
it to 0 disables the dense similarity threshold for comparison/calibration (see the
dense-score floor in [BASELINE.md](BASELINE.md)).
Retrieval channels match the product by default: hybrid (lexical + dense) with no
lexical floor — the real-corpus pilot operating point. `KB_LEXICAL_MIN_SCORE=999999`
runs dense-only, which is how the frozen v1/v1.1 dense-only reports are reproduced;
`KB_LEXICAL_MIN_SCORE=0` is the explicit spelling of the default hybrid.

Available thresholds (example):

```bash
go run ./cmd/kbeval ... -min-hit 0.9 -min-recall 0.8 -min-no-answer 0.7
```

By default, any `must_not_return` hit exits with a non-zero status (permission/lifecycle gate).

## Metrics

- Document-level `Hit@K`, `Recall@K`, `MRR`, binary `nDCG@K`;
- Section hit when an anchor is specified;
- `LeakCount` / `LeakedDocs`: a returned `must_not_return` is a leak;
- `no_answer`: returning empty is correct; returning anything is recorded as a false positive;
- Everything is reported grouped by `bucket`, so overall averages do not hide failures in key areas.

## Minimum recommendations

- At least 15–30 cases per bucket; 60–120+ in total;
- At least two people annotate/review; record disagreements;
- Rerun the same set after every change to chunking, embedding, RRF, metadata filter, or permission policy;
- Add cases for new domains independently while regressing the old cases;
- Version the evaluation set together with the document versions; do not adjust the answers to follow the implementation.

## Template

`queries.example.jsonl` contains only two placeholder samples; copy it to `queries.jsonl` and replace them with real `doc_id` / anchor values before using it for gating.
