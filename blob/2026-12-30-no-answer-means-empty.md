**English** | [中文](2026-12-30-no-answer-means-empty.zh-CN.md)

# No-answer means an empty result

Date: 2026-12-30 (backfilled 2026-12-31) · Status: decided (Phase 0, by the user)

## Context

How should evaluation score a query whose answer is not in the corpus?
Two definitions were considered: **(A)** the system must return an empty
result set; **(B)** results may come back as long as none is relevant.
The query set includes near-domain hard negatives — renamed-away ticket
prefixes, nonexistent cluster IDs, deleted documents — designed to tempt
the system into plausible-looking wrong answers.

## Decision

Definition A, encoded as `expected.no_answer_mode: "empty"` in the eval
schema. Chosen by the user in Phase 0.

## Reasoning

A knowledge base that returns plausible-looking wrong documents is worse
than one that returns nothing. "Confidently wrong" is the failure mode we
keep meeting everywhere — dense retrieval conflating look-alike entities,
reading agents narrating candidates into answers. An empty result is the
only unambiguous abstention signal a consumer can gate on without
understanding scores.

## Trade-offs

- Strictness: near-domain negatives must return *literally nothing* to
  count as correct. This makes the no-answer gate the hardest one we have
  (0.40 on the real corpus, vs 1.000 hit rate on answerable queries).
- The strictness is deliberate and productive: it is what exposed that
  thresholds cannot reach the bar (see
  [mechanism over tuning](2026-12-30-mechanism-over-threshold-tuning.md)),
  which forced the relevance-hint mechanism into existence (see
  [relevance hint](2026-12-30-relevance-hint-consumer-side-abstention.md)).
  A softer definition would have hidden the gap.

## Philosophy

Define the hard case honestly and let it hurt. A gate you can pass by
accident teaches nothing; a gate you cannot yet pass tells you exactly
where the missing mechanism is. The 0.40 is not an embarrassment — it is
a pointer.

## Revisit when

Consumers adopt hint-based abstention in practice — then "empty" may
soften to "empty or all-low-relevance", scored via returned hints rather
than result count. The hard-negative cases stay either way.
