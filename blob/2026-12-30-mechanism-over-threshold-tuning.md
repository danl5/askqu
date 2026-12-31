**English** | [中文](2026-12-30-mechanism-over-threshold-tuning.zh-CN.md)

# Mechanism over threshold tuning

Date: 2026-12-30 (backfilled 2026-12-31) · Status: decided (tuning branch closed)

## Context

On the real pilot corpus the no-answer correct rate stuck at 0.40: the
system kept returning plausible documents for near-domain hard negatives
(renamed-away prefixes, nonexistent entities). The natural instinct was
to tune the score floors until the negatives fell below them.

## Decision

Rejected — and the rejection is backed by a proof, not a taste. We ran a
grid search over floor values on the **dev split only**, under a hard
zero-casualty constraint (no answerable query may lose its correct
result). The optimum was exactly what the default floors already achieve
(4/10 no-answer correct). Every additional correct rejection cost at
least one answerable casualty.

## Evidence

The score distributions explain why: near-domain negatives reach dense
top scores of 0.55–0.70, fully overlapping the low zone of answerable
queries. When bands overlap, no threshold separates them. The
information that would separate them ("this ticket prefix was renamed
away", "this cluster never existed") is simply not present in the
score — it lives in world knowledge and in the corpus's change history.

Therefore: mechanism problem, mechanism solution. The mechanism that
emerged is the relevance hint with consumer-side abstention (see
[relevance hint](2026-12-30-relevance-hint-consumer-side-abstention.md)).

## Trade-offs

- Discipline cost: the entire search ran on dev only; the holdout stayed
  frozen. Tuning on a holdout would have produced a prettier number and
  a worthless conclusion.
- Closing the tuning branch meant accepting 0.40 as the current ceiling
  and shipping that fact in the report — uncomfortable, but honest.

## Philosophy

A proven ceiling is a gift: it closes a whole branch of the search tree
and redirects effort to where information actually exists. "You cannot
get there by tuning" is a result worth exactly as much as a positive
one — and it is far more durable, because it is a property of the score
space, not of one run.

## Revisit when

The scoring model itself changes (a reranker, a different embedder, new
channels) — the overlap proof must then be redone from scratch, because
it is a proof about *this* score distribution.
