**English** | [中文](2026-12-31-evidence-grades-for-technical-decisions.zh-CN.md)

# Grading the evidence: hybrid (proven), tuning (refuted), summary (unproven), rerank (no data)

Date: 2026-12-31 · Status: decided (decision-making policy)

## Context

After pilot round 2 we asked a meta-question: which pending technical
decisions now have *conclusive* evidence, and which are still guesses?
The candidates: enable hybrid retrieval, tune thresholds for no-answer
queries, build the L0 summary index into the default path, add a reranker.

## Decision

Grade every decision by evidence strength and act only on the top grade:

| decision | grade | basis |
|---|---|---|
| **hybrid ON** (`KB_LEXICAL_MIN_SCORE=0`) | **conclusive** | pre-registered gates; dev+holdout both 1.000; dense-only failure is structural (OOV zero-channel), not tunable; reproduced on two independent stacks |
| **threshold tuning for no-answer** | **conclusively rejected** | zero-casualty grid search on dev: ceiling = what defaults already achieve; score bands overlap completely (see [mechanism over tuning](2026-12-30-mechanism-over-threshold-tuning.md)) |
| **summary / L0 index on by default** | **justified to defer; not refuted** | paired A/B showed zero retrieval gain at 54 docs — but only the retrieval role was measured, at one small scale (see [the summary's two jobs](2026-12-31-summary-two-roles.md)) |
| **rerank** | **no data at all** | never designed, never built, never measured |

## Evidence and reasoning

Rerank deserves an honest paragraph, because "no data" cuts both ways: we
cannot argue for it, and we cannot argue against it. What we *can* say is
that its headroom is capped: Hit@10 is already 1.000 on both corpora, so a
reranker could only improve rank quality (MRR ≈ 0.88) — which matters only
when a downstream generator consumes top-k results. Until answer
generation is the bottleneck, rerank is YAGNI; when it becomes one, the
experiment is small (measure MRR@3 uplift on the frozen query sets).

Equally important is what the grades forbid: shipping hybrid-off for an
identifier-dense deployment (ignoring conclusive evidence) or building a
reranker now (acting on zero evidence). Both are the same error in
opposite directions.

## Trade-offs

- Acting without evidence wastes effort on saturated metrics; refusing to
  act despite evidence ships known failure modes. The grading table makes
  both errors visible before they happen.
- "No data" entries risk becoming permanent procrastination — hence the
  revisit triggers below.

## Philosophy

"No data" is a valid terminal state for a decision, as long as it is
recorded and carries a reopen trigger. A journal entry is cheaper than a
premature feature — and far cheaper than rediscovering a refuted idea
(looking at you, threshold tuning) every six months.

## Revisit when

- **rerank**: a generation layer consumes top-k results and MRR@3 becomes
  the user-visible bottleneck.
- **summary**: corpus ≥ ~1k docs, or consumers report context pressure
  (see the summary entry).
- **threshold tuning**: only if the scoring model itself changes — the
  overlap proof must then be redone from scratch.
