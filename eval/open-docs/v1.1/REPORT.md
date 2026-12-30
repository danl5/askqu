**English** | [中文](REPORT.zh-CN.md)

# v1.1 report — summary-rich variant (2026-12-30)

v1.1 answers the open question left by the v1 freeze: **the v1 corpus had only
5/874 documents with L0 summaries, so "dense-only dominates hybrid" strictly
held only for summary-poor corpora.** Production AskQu is summary-rich by
design. v1.1 re-tests the operating point at full summary coverage.

Dataset: v1 fixture + LLM-generated L0 summaries for all 856 section docs
(`summary_source: "llm"`); 18 `feature/*` mechanism docs byte-identical;
same 420 queries, gold labels, splits, and principals as v1. Provenance and
quality caveat (fixture summaries are an upper bound): see
[README.md](README.md). Fixture diff verified summary-only; `validate.py`
0 errors. Seeded DB `kb_v11_eval`: 874 docs, 861 summaries, summary index
860 (1 stale feature doc correctly dropped), 3 deprecated.

## 2×2 channel ablation (420 cases, k=10, same runner/env as v1)

| Config | Summary index | Hit@10 | Recall | MRR | nDCG | Gate leaks | Feature hit |
| --- | --- | --- | --- | --- | --- | --- | --- |
| hybrid (v1 defaults) | on | 0.854 | 0.831 | 0.549 | 0.609 | 0 | 1.000 |
| hybrid | off | 0.854 | 0.831 | 0.543 | 0.605 | 0 | 0.938 |
| **dense-only (v1 op. point)** | on | **0.934** | **0.919** | **0.746** | **0.777** | 0 | **1.000** |
| dense-only | off | 0.921 | 0.901 | 0.738 | 0.767 | 0 | 0.938 |

"dense-only" = `KB_LEXICAL_MIN_SCORE=999999 KB_DENSE_MIN_SCORE=0.50`
(chunk-dense + summary-dense channels). "Summary off" = `document_summary_index`
truncated after seeding (restored afterwards; revert verified by row count).

Per-split hit: hybrid holdout 0.849 / dev 0.842; dense-only holdout 0.930 /
dev 0.931; dense-only+summary-off holdout 0.924 / dev 0.911. Raw reports:
`report-{hybrid,dense-only,summary-off,dense-only-summary-off}.json`; paired
bootstrap CIs: `stats-analysis.json`.

## Findings

1. **The v1 operating point generalizes to summary-rich corpora.** Dense-only
   still dominates hybrid on every metric at full summary coverage; the paired
   cluster bootstrap CI excludes zero (hit −0.079 [−0.130, −0.036] for hybrid,
   MRR −0.197 [−0.256, −0.142]). The user's challenge to the v1 conclusion is
   resolved: summary coverage does not rescue the lexical channel on this
   corpus.

2. **The summary channel's contribution to general retrieval is small.**
   Removing it costs dense-only hit −0.013 [−0.037, +0.008] and hybrid hit
   ±0.000 [−0.017, +0.016] — CIs include zero. On this corpus the L0 index is
   not a meaningful ranking signal beyond what chunk-dense already finds.

3. **The summary channel remains required for its designed purpose.** The 4
   feature `summary` cases recall docs reachable *only* through L0 (content
   carries no query surface). Without the index: exactly 4 channel misses,
   feature hit 1.000 → 0.938, run exit 1. With it: feature hit 1.000 in both
   configs, 0 leaks everywhere.

4. **Cross-validation of fixture equivalence.** v1.1 dense-only+summary-off
   reproduces the v1 dense-only holdout/dev numbers *exactly* (holdout 0.924,
   dev 0.911) — expected, since v1 was nearly summary-free, and confirming the
   v1.1 queries/fixture differ from v1 only in summaries.

5. **No-answer abstention unchanged** (no_answer correct 0.085 hybrid / 0.119
   dense-only; confusables 45–49 across runs). Still the known mechanism gap
   documented in the v1 report — summaries neither fix nor worsen it.

## Consequences

- The frozen operating point (dense-only, dense floor 0.50) is now validated
  on both summary-poor (v1) and summary-rich (v1.1) corpora. The product
  decision (env-only vs code default, degradation-aware floor separation)
  remains with the user — v1 REPORT next action 4.
- Summary generation in production is justified by L0-only recall and the
  product story (outline/context), not by general retrieval ranking gains —
  at least with upper-bound-quality summaries. A weaker production summarizer
  can only reduce the (already small) ranking effect, so this conclusion is
  conservative in that direction.
- v1.1 joins v1 as a frozen regression pair: any future retrieval change
  should run both fixtures (same queries) at the feature gates.

## Reproduce

```bash
# summaries were generated once via .tmp/gen_summaries.py (Glean batch,
# production-prompt style) and frozen into fixture.json; do not regenerate
# without bumping the dataset version.
createdb kb_v11_eval  # disposable PG, name must contain "eval"
go run ./cmd/kbevalseed -fixtures eval/open-docs/v1.1/fixture.json \
  -manifest eval/open-docs/v1.1/manifest.json \
  -principals eval/open-docs/v1.1/principals.json -reset -workers 4
go run ./cmd/kbeval -queries eval/open-docs/v1.1/queries.jsonl \
  -manifest eval/open-docs/v1.1/manifest.json -user alice -k 10 \
  -json report-hybrid.json            # + env per eval/README.md
```
