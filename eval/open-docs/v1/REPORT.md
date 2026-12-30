# AskQu public eval v1 — baseline and mutation report

Run date: 2026-12-30
Run config: `k=10`, default user `alice` (feature cases carry per-case
principals), BGE-M3 MPS embedding, default `KB_DENSE_MIN_SCORE=0.50`,
lexical floor unset.
Raw reports: `report-baseline.json`, `report-lexical-only.json`,
`report-dense-only.json`, `report-summary-off.json`, `report-mut-acl.json`,
`report-mut-lifecycle.json`, `stats-analysis.json`.
No parameter was tuned on the holdout split. Dataset: **420 cases** =
holdout 250 + dev 131 + feature 39 over **874 docs** (856 section docs from
39 pinned public sources + 13 repo docs + 18 hand-authored feature docs).

## Baseline (hybrid: lexical + dense + L0 summary)

302 answerable cases across 62 source-file clusters; 118 negative cases;
**gate leaks = 0**, channel misses = 0, degraded = 0.

| split | n | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | leaks |
|---|---:|---:|---:|---:|---:|---:|
| holdout | 250 | 0.838 | 0.814 | 0.528 | 0.589 | 0 |
| dev | 131 | 0.851 | 0.847 | 0.485 | 0.570 | 0 |
| feature (gates) | 39 | 1.000 | 1.000 | 1.000 | 1.000 | 0 |
| **all** | **420** | **0.851** | **0.835** | **0.539** | **0.604** | **0** |

Answerable buckets (all splits):

| bucket | n | Hit@10 | Recall@10 | MRR@10 | nDCG@10 |
|---|---:|---:|---:|---:|---:|
| exact | 105 | 0.838 | 0.838 | 0.509 | 0.587 |
| fuzzy | 62 | 0.871 | 0.871 | 0.521 | 0.604 |
| mixed | 54 | 0.870 | 0.870 | 0.521 | 0.604 |
| multi | 28 | 0.893 | 0.732 | 0.546 | 0.541 |
| ambiguous | 7 | 0.429 | 0.381 | 0.333 | 0.330 |
| filter | 32 | 0.812 | 0.812 | 0.537 | 0.604 |
| summary (L0, channel-gated) | 4 | 1.000 | 1.000 | 1.000 | 1.000 |
| permission / lifecycle / stale controls | 34 | 1.000 | 1.000 | 1.000 | 1.000 |

Uncertainty (baseline, 2,000 cluster-bootstrap iterations by source file):

| metric | value | 95% CI |
|---|---:|---|
| Hit@10 | 0.851 | Wilson [0.806, 0.887]; bootstrap [0.795, 0.901] |
| Recall@10 | 0.835 | [0.778, 0.887] |
| MRR@10 | 0.539 | [0.481, 0.595] |
| nDCG@10 | 0.604 | [0.552, 0.655] |

Negative-case behavior (empty-result correct / confusable returns):

| bucket | n | empty correct | confusable (MNR) | gate leak |
|---|---:|---:|---:|---:|
| no_answer | 90 | **0 / 90 (0.000)** | 47 | 0 |
| permission (deny) | 15 | 4 / 15 (0.267) | 0 | 0 |
| lifecycle (deny) | 4 | 1 / 4 (0.250) | 0 | 0 |
| stale (deny) | 1 | 0 / 1 | 0 | 0 |
| filter_exclude | 4 | 4 / 4 (1.000) | 0 | 0 |
| **all negative** | **118** | **10 / 118 (0.085)** | **47** | **0** |

"Confusable" counts no_answer cases that returned the authored
nearest-neighbor `must_not_return` doc — a soft quality signal kept
separate from the hard forbidden-leak gate (plan §6.2/§6.3).

## Mutation runs

All runs use the same seeded DB and query set. Mutations are applied only
to the disposable eval DB; ACL/lifecycle/summary state was restored
afterward (verified: summary index = 4 rows, deprecated = 3, alice groups
= all-employees).

| variant | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | gate leaks | confusable | neg empty | exit |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| hybrid (default) | 0.851 | 0.835 | 0.539 | 0.604 | 0 | 47 | 10/118 | 0 |
| lexical-only (`KB_EMBEDDING_MODE=off`) | 0.556 | 0.541 | 0.304 | 0.355 | 0 | 32 | 18/118 | 0 |
| dense-only (`KB_LEXICAL_MIN_SCORE=999999`) | **0.924** | **0.904** | **0.741** | **0.770** | 0 | 42 | 14/118 | 0 |
| summary-off (`document_summary_index` deleted) | 0.848 | 0.832 | 0.535 | 0.601 | 0 | 47 | 10/118 | 1 (4 channel misses) |
| ACL mutation: alice joined `security-secret` | 0.844 | 0.825 | 0.530 | 0.594 | **4** | 45 | — | 1 (gate) |
| lifecycle mutation: 2 deprecated docs made active | 0.844 | 0.825 | 0.530 | 0.594 | **2** | 45 | — | 1 (gate) |

Paired comparison hybrid → lexical-only (2,000 cluster-bootstrap):
Hit@10 **−0.295** [−0.360, −0.228], Recall@10 **−0.294** [−0.361, −0.225],
MRR@10 **−0.234** [−0.268, −0.197], nDCG@10 **−0.249** [−0.285, −0.212].

Mutation precision (case level):

- ACL mutation leaks exactly the 4 docs alice gained access to:
  `int-permission-001/002/003` (v0.1 holdout) + `od-f-permission-007`
  (feature security doc).
- Lifecycle mutation leaks exactly the 2 reactivated docs:
  `int-lifecycle-001/002`.
- Summary-off removes exactly the 4 summary-channel cases
  (`od-f-summary-001..004` channel misses); everything else unchanged.

## Findings

1. **The dense channel is the recall workhorse.** Removing it costs ~30
   points of Hit/Recall on identical queries; the paired CI excludes zero.
   Same direction as v0.1 (−0.333 Hit), now on a 4× larger multi-source
   corpus.
2. **Dense-only outranks hybrid on this corpus** (+0.073 Hit, +0.202 MRR,
   +0.166 nDCG). Lexical candidates add ranking noise under equal-weight
   RRF — the same pattern as v0.1. Per the freeze rule we did **not**
   retune weights on the holdout; this is a dev-split experiment
   (Phase 4).
3. **No-answer abstention is the dominant quality gap.** Under hybrid,
   0/90 near-domain no_answer queries return empty, and dense retrieval
   actively surfaces the authored nearest-neighbor confusables (47 vs 32
   lexical-only). Lexical-only abstains better (18/118 vs 10/118) but at
   unacceptable recall cost. This needs an explicit answerability
   decision (dense/lexical floors, weak-signal gating), tuned on the
   **dev** split only.
4. **The hard gates are demonstrably effective, not vacuous.** Baseline
   leaks = 0 with all 34 positive controls hitting; each mutation trips
   exactly its own cases and exits 1 (4 ACL leaks, 2 lifecycle leaks,
   4 summary channel misses).
5. **The L0 summary channel is narrow but real.** Only 4 docs carry
   summaries; removing the index kills exactly their channel-gated cases.
   Stale generated summaries are dropped from the L0 index (product fix
   this phase): the stale deny case stays clean while the document body
   remains retrievable.
6. **Runner hygiene caught a silent degradation.** The first baseline
   attempt ran with a wrong embedding URL (`/embed` suffix missing) and
   silently fell back to lexical-only for 415/420 cases — indistinguishable
   from a legitimate run in the headline metrics. The runner now reports
   `degraded` in the summary line, and gate leaks are split from
   no_answer confusable returns (plan §6.2, §9 item 4).

## Known limitations

- Section docs are treated as documents; document-level aggregation and
  anchor/evidence-span scoring are still open (plan §9 item 1).
- v1-authored cases are single-annotator (`llm_draft`); the 81 v0.1 cases
  passed second-annotator review, but F1–F3 adjudication of 6 flagged
  cases is still pending with the user.
- Holdout is below the §8 soft targets (185/200 answerable, 65/80
  negative) — a deliberate stop with all 20 holdout source files covered.
- The feature split is synthetic by design (invented tokens, synthetic
  principals): it proves mechanism, not real-world ACL/summary complexity.
- `no_answer` uses 口径 A (empty result); any returned doc fails the case,
  and "insufficient evidence" marking (方案 B) is not implemented.
- `kubectl-quick-reference.md` section keys are comment-derived (parser
  quirk, deterministic across splits; fix deferred to a v2 rebuild).

## Next actions

1. **Phase 4 (dev-split tuning):** answerability gating and RRF/dense-only
   weight experiments on the 131-case dev split; single re-run of the
   frozen holdout afterward; then freeze v1.
2. Adjudicate the 6 flagged v0.1 cases (F1–F3) with the user.
3. Decide the private-suite location before Phase 5.
4. Wire CI tiers: PR smoke = feature-split gates (fast, hard leaks);
   nightly/release = full 420-case suite with this report as baseline.
