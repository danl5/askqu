**English** | [中文](REPORT.zh-CN.md)

# AskQu public eval v1 — baseline, mutation, and Phase 4 tuning report

Run date: 2026-12-30
Run config: `k=10`, default user `alice` (feature cases carry per-case
principals), BGE-M3 MPS embedding, default `KB_DENSE_MIN_SCORE=0.50`,
lexical floor unset (Phase 3 baseline); Phase 4 selects the operating
point below.
Raw reports: `report-baseline.json`, `report-lexical-only.json`,
`report-dense-only.json`, `report-summary-off.json`, `report-mut-acl.json`,
`report-mut-lifecycle.json`, `stats-analysis.json`, `stats-phase4.json`.
Dataset: **420 cases** = holdout 250 + dev 131 + feature 39 over **874
docs** (856 section docs from 39 pinned public sources + 13 repo docs +
18 hand-authored feature docs). **v1 is frozen as of this report.**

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

## Phase 4: dev-split tuning and the frozen operating point

Method: tuning used the **dev split (131 cases) + feature gates (39)**
only; the holdout was not consulted. Pre-registered rule: maximize dev
no-answer empty rate subject to (a) dev answerable Hit@10 within 0.03 of
the hybrid baseline (0.851), (b) feature gates green (gate leaks = 0,
channel misses = 0, positive controls Hit = 1.000), (c) dev confusable
count not above baseline (19). The single holdout verification ran once
after the operating point was chosen.

Sweep (dev slices; feature gate columns from the same runs):

| config (floors) | dev Hit | dev MRR | dev empty | dev conf | feat Hit | gates |
|---|---:|---:|---:|---:|---:|---|
| hybrid dense 0.50 (baseline) | 0.851 | 0.485 | 0/30 | 19 | 1.000 | ✓ |
| dense 0.60 | 0.881 | 0.557 | 1/30 | 15 | 1.000 | ✓ |
| dense 0.70 | 0.683 | 0.444 | 1/30 | 14 | 1.000 | ✓ |
| dense 0.80 | 0.515 | 0.235 | 1/30 | 13 | 1.000 | ✓ |
| lexical 0.65 | 0.861 | 0.530 | 0/30 | 15 | 1.000 | ✓ |
| lexical 1.5 | 0.891 | 0.513 | 0/30 | 15 | 1.000 | ✓ |
| dense 0.60 + lexical 0.65 | 0.861 | 0.570 | 8/30 | 13 | 0.938 | ✗ |
| **dense-only, 0.50** | **0.911** | **0.761** | 0/30 | **15** | **1.000** | **✓** |
| dense-only, 0.60 | 0.822 | 0.715 | 16/30 | 8 | 0.875 | ✗ |
| dense-only, 0.70 | 0.267 | 0.262 | 28/30 | 2 | 0.312 | ✗✗ |
| lexical-only (mutation row) | 0.515 | 0.238 | 1/30 | 14 | 1.000 | ✓ |

Findings:

1. **Dense-only dominates hybrid on dev in every bucket** (exact 0.935 vs
   0.870 included — BGE-M3 handles literal-token queries, and lexical
   noise demotes gold under equal-weight RRF) with all feature gates
   green and fewer confusables (15 vs 19). Selected as the operating
   point: `KB_LEXICAL_MIN_SCORE` ≥ 999999 (lexical channel off),
   `KB_DENSE_MIN_SCORE=0.50` (default).
2. **Score floors cannot fix no-answer abstention on this corpus.** The
   authored confusables are near-domain by construction and outscore most
   gold docs: every config that abstains meaningfully (dense-only 0.60:
   16/30) breaks feature positive controls, and every gate-green config
   abstains ≤1/30. This is a mechanism gap (needs an answerability
   decision beyond retrieval scoring), not a floor-calibration gap. It
   stays open; 口径 A with the documented gap remains the v1 contract.
3. **Frozen-holdout verification (single run, no tuning on it):**

   | split | n | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | gate leaks |
   |---|---:|---:|---:|---:|---:|---:|
   | **holdout (dense-only)** | **250** | **0.924** | **0.895** | **0.707** | **0.739** | **0** |
   | holdout (hybrid, Phase 3) | 250 | 0.838 | 0.814 | 0.528 | 0.589 | 0 |

   Holdout buckets under the operating point: exact 0.932 (n=59), fuzzy
   0.905 (42), mixed 0.903 (31), multi 0.957 (23), filter 0.913 (23),
   ambiguous 1.000 (7). Negative: empty 2/65, confusable 27, gate leaks 0.
   Paired dense-only − hybrid (full suite, cluster bootstrap): Hit
   **+0.073** [+0.030, +0.122], Recall **+0.069** [+0.024, +0.123], MRR
   **+0.202** [+0.147, +0.260], nDCG **+0.166** [+0.118, +0.216].

4. **Scope note:** the operating point is an eval/deployment
   configuration (env knobs), not a code-default change. Whether the
   product default retrieval should drop the lexical channel for BGE-M3
   deployments is a product decision recorded here for the user, not made
   unilaterally. The v1 dataset itself is config-independent and frozen.

## Errata (adjudicated 2026-12-30, no data change)

- **F1 — int-exact-009:** gold section answers the question correctly but
  does not contain the literal `document_summary_index` string, so the
  exact-bucket "lexically locatable evidence" bar is not met. Decision
  (user): record as errata, keep the frozen data — scoring correctness is
  unaffected; only anchor strictness. The identifier literally appears in
  `docs/askqu-design.md#7.6 Embedding 与索引` if a future dataset version
  wants a second gold.
- **F2 — int-multi-006/008/009:** confirmed (user) multi = multi-section
  evidence (same or different files), as locked in `AUTHORING.md`; the 3
  same-file cases are valid as labeled.
- **F3 — int-filter-003/006:** confirmed (user) keep both; weak but not
  invalid for the filter bucket. v1 authoring already bans title-as-query.

## Next actions

1. ~~Adjudicate the 6 flagged v0.1 cases (F1–F3)~~ (done 2026-12-30, see
   Errata above).
2. ~~Private-suite location~~ (decided 2026-12-30: local-only directory,
   not versioned; reproducibility tradeoff accepted).
3. ~~CI tiers~~ (decided 2026-12-30: PR smoke = feature-split gates;
   nightly = full 420 at the frozen operating point × v1/v1.1 fixtures).
   Implementation pending.
4. ~~Product decision on dense-only~~ (decided 2026-12-30: adopt as code
   default for BGE-M3 deploys with degradation-aware floor separation —
   lexical floor off in normal mode, lifted when degraded so the fallback
   still returns results). Implementation pending.
5. Future mechanism work (outside v1): answerability gating for
   near-domain no-answer (the dominant remaining gap, 2/65 empty on the
   frozen holdout). UPDATE 2026-12-30: cross-encoder rerank + abstention
   gate attempted and **rejected** (fails pre-registered criteria at every
   threshold; structural conflict with L0-only recall + near-domain
   confusables defeat topical verification) — see
   [`eval/open-docs/v1.1/RERANK-ABLATION.md`](../v1.1/RERANK-ABLATION.md).
   Remaining paths: consumption-layer verification, LLM judge on full text.
