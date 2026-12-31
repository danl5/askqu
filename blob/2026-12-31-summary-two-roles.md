**English** | [中文](2026-12-31-summary-two-roles.zh-CN.md)

# The summary's two jobs: measured retrieval, unmeasured token economy

Date: 2026-12-31 · Status: decided (feature kept; retrieval claims scoped to pilot scale)

## Context

The design gives the 1–2 sentence document summary **two** distinct jobs:

1. **Retrieval** — an L0 document-level channel (independent vector + FTS
   over `title + summary`, RRF-fused with the chunk channels);
2. **Consumption** — "relevance judgment, progressive reading": a caller
   (MCP agent, UI, future generator) reads the summary first and only
   fetches the full document when needed. This is the token-economy path.

After pilot round 2 we could finally ask: does the summary pull its
weight?

## Decision

Keep the feature, but scope the claims honestly: the retrieval role is
measured and shows no gain at pilot scale; the token-economy role is a
real but **untested** hypothesis. Do not sell the summary index as a
retrieval win, and do not delete it as proven useless — both would
overclaim what the experiment says.

## Evidence

Paired A/B on the private pilot corpus: identical 70-case query set, same
database, before vs after generating all 54/54 summaries (summary index
fully populated with embeddings):

| metric | summary-free | summary-rich |
|---|---|---|
| Hit@10 (dev / holdout) | 1.000 / 1.000 | 1.000 / 1.000 |
| MRR (overall) | 0.879 | 0.883 (+0.004) |
| no-answer correct | 0.40 | 0.40 |
| leaks | 0 | 0 |

3 of 70 cases changed rank (2 improved, 1 worsened; notably the weakest
semantic match in the set was boosted by its summary). Net: noise-level
delta on every gate.

**What was not measured:** the consumption-side token-economy question
(tokens per answered question, summary-first vs chunk-dump returns).
That is an open experiment, and open experiments live in the plan docs —
it is tracked in `docs/eval-dataset-v1-plan.md` §9, not in this journal.

## Trade-offs

- At 54 docs, chunk-level hybrid already saturates Hit@10 — there is no
  headroom for a third channel, so "zero gain" here says little about
  5k-doc corpora where doc-level routing should matter more.
- The summary pipeline costs real infrastructure (a 4B LLM service, a
  job queue, freshness tracking). Keeping it for an unproven role is a
  bet; the write discipline (never overwrite human/stale summaries,
  never pollute chunks) keeps the bet reversible.

## Philosophy

A "no gain" result must be scoped to what was actually measured. Absence
of evidence at 54 documents is not evidence of absence at 5,000 — and a
feature's second job is not refuted by an experiment about its first.
Write down which role each experiment covers, or future-us will cite the
wrong half of the result.

## Revisit when

- Corpus ≥ ~1k documents: rerun the retrieval A/B — doc-level routing has
  headroom there.
- MCP/agent consumers report context pressure → the open token-economy
  experiment tracked in `docs/eval-dataset-v1-plan.md` §9 becomes urgent.
