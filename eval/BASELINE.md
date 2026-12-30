**English** | [中文](BASELINE.zh-CN.md)

# 1.0 retrieval baseline (2026-12-29)

This is a fixed, repeatable retrieval-quality baseline for the 1.0 core. It is
deliberately separate from real pilot content: the same 16-document corpus and
51 queries can be reseeded into a disposable database and run in seconds.

## Reproduction

Use a disposable database whose URL path contains `eval` — `kbevalseed -reset`
refuses to drop any other database. Start the local BGE-M3 embedding service
first (see [README](../README.md#本地语义检索bge-m3--pgvector)).

```bash
KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
KB_EMBEDDING_MODEL="BAAI/bge-m3" KB_EMBEDDING_DIM=1024 \
go run ./cmd/kbevalseed \
  -fixtures eval/fixtures/corpus.1.0.json \
  -manifest eval/baseline-manifest.json -reset

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
KB_EMBEDDING_MODEL="BAAI/bge-m3" KB_EMBEDDING_DIM=1024 \
go run ./cmd/kbeval \
  -queries eval/queries.1.0.jsonl \
  -manifest eval/baseline-manifest.json \
  -user alice -k 10 -json eval/baseline-report.json
```

`kbevalseed` creates `alice` in `all-employees`, a `security-secret` group,
16 active/deprecated/restricted documents, chunks, embeddings and a
doc-key -> UUID manifest. Queries reference `doc_key` (not ephemeral UUIDs)
and get resolved through the manifest.

## Files

- [fixtures/corpus.1.0.json](fixtures/corpus.1.0.json) — 16 docs, 45 chunks,
  6 domains, 7 doc types, tags; 1 restricted doc and 1 deprecated doc
- [queries.1.0.jsonl](queries.1.0.jsonl) — 51 golden cases
- [baseline-manifest.json](baseline-manifest.json) — doc-key -> UUID + anchor map from the run
- [baseline-report.json](baseline-report.json) — full per-case report
- [ablation-lexical-only-report.json](ablation-lexical-only-report.json) — same queries with dense disabled

## Coverage (51 cases)

| bucket | n | what it covers |
|---|---:|---|
| exact | 11 | error codes, symbols, paths, commands, metrics; section anchor |
| fuzzy | 11 | paraphrases; 2 Chinese queries (dense-only) |
| mixed | 8 | identifier + context |
| ambiguous | 5 | two valid docs; both gold docs carry anchors |
| filter | 6 | domain / doc_type / tag / applies_to; filters exclude must-not-return docs |
| no_answer | 5 | words not in corpus; expect empty |
| permission | 3 | restricted doc must never be returned to alice (must_not_return) |
| lifecycle | 2 | deprecated doc must not be returned |

Every answerable case has at least one anchor (41 checked sections). All
filter cases carry `must_not_return` distractors. The `channels` /
`degraded` fields are recorded per case by `kbeval`.

## Result — hybrid (default)

`51 cases; 41 answerable; 10 expected-empty`:

| metric | value |
|---|---:|
| Hit@10 (answerable) | 1.000 |
| Mean recall@10 | 1.000 |
| MRR | 0.984 |
| nDCG@10 | 0.982 |
| section hit | 41/41 = 1.000 |
| leak count | 0 |
| no-answer correct | 10/10 = 1.000 (5 no_answer + 3 permission + 2 lifecycle) |

| bucket | Hit@10 | Recall@10 | MRR | nDCG@10 | section hit | expected-empty correct | leaks |
|---|---:|---:|---:|---:|---:|---:|---:|
| exact | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | — | 0 |
| fuzzy | 1.000 | 1.000 | 0.939 | 0.955 | 1.000 | — | 0 |
| mixed | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | — | 0 |
| ambiguous | 1.000 | 1.000 | 1.000 | 0.950 | 1.000 | — | 0 |
| filter | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | — | 0 |
| no_answer | — | — | — | — | — | 5/5 | 0 |
| permission | — | — | — | — | — | 3/3 | 0 |
| lifecycle | — | — | — | — | — | 2/2 | 0 |

A few ranking imperfections remain and are intentionally left in the baseline:
`q-ambig-004` returns its second gold document at rank 6 (nDCG 0.832);
`q-ambig-005` returns its second gold document at rank 3 (nDCG 0.920);
`q-fuzzy-002` puts the refund reference at rank 3 behind the payment retry
runbook and gateway FAQ (MRR 0.333). Hit and recall remain 1.0, and these
signals are not hidden by the overall average.

This hybrid run includes the document-level L0 summary channel: `channels`
contains `summary`. Authored/frontmatter summaries remain in chunk context;
LLM-generated summaries are excluded from chunk `SearchText` and live in the
L0 index only (see [docs/summary-design.md](../docs/summary-design.md)).

## Dense-score floor

Without a score floor, the dense channel returns its top-40 neighbors for
**every** query; the first baseline had 0/5 no_answer correct and non-leak
negative buckets returned arbitrary public docs. A calibrated floor of
`KB_DENSE_MIN_SCORE=0.50` (default, see `internal/retrieval/config.go`) maps
the fixture to 10/10 expected-empty cases correct with 0 leaks, while
answerable recall stays at 1.0. This threshold was chosen on this fixture;
re-check it when changing the embedding model, and use a separate holdout set
before treating absolute numbers as general quality.

## Lexical-only ablation (KB_EMBEDDING_MODE=off)

Hit@10 0.927, recall 0.915, MRR 0.869, nDCG@10 0.879, section hit 0.927; no-answer 10/10,
leak 0. Dense improves fuzzy/symbol coverage (e.g. `RefundService.createRefund`,
both Chinese queries). This ablation also confirms degradation is safe and
does not leak.

## Stability

The baseline was run twice against the same seeded database; both JSON reports
were byte-identical (sha256 `1c223c5fc54f64cd3a4bdc723ad8e78eb980d454e97598c6c659395b1051a912`).
`kbevalseed` derives stable UUIDs from `doc_key`, so a reseed reproduces the
same IDs, tie-breaking and report. `baseline-report.json` remains a snapshot;
rerun with a fresh manifest after changing the fixture.

## Not covered here

- real user queries / real corpus quality; this is a fixed regression fixture
- Glean fallback (covered by its own mock tests)
- exact metric thresholds for release gates; suggested first gate:
  `-min-hit 1.0 -min-recall 0.95` plus default fail-on-leak
- long-term drift/holdout datasets and multiple annotators
