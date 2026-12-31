**English** | [中文](2026-12-30-relevance-hint-consumer-side-abstention.zh-CN.md)

# Relevance hint: abstention is the consumer's job

Date: 2026-12-30 (backfilled 2026-12-31) · Status: decided (mechanism shipped, validated)

## Context

[Mechanism over tuning](2026-12-30-mechanism-over-threshold-tuning.md)
proved no score threshold can separate near-domain negatives from
low-scoring answerable queries. If the service cannot decide "don't
answer", where does abstention live?

## Decision

The retrieval API attaches a per-result **relevance hint**
(high / medium / low / none, derived from score distributions against
per-channel floors) and returns it alongside results. The *consumer* —
MCP client, UI, a future generator — decides whether to answer, hedge,
or refuse. The service provides signal, not verdicts.

## Evidence

Validated on the real pilot corpus: 12 confusable returns (results that
looked plausible but were not the gold answer) — **zero** were labeled
`high`, while `high` covered 42% of true hits. The trap set broke down
as low 8, medium 3, none 1. A consumer with the policy "refuse anything
below high" would have rejected all 12 traps and kept a large share of
true answers. Zero false confidence is the property thresholds could
never buy.

## Trade-offs

- Responsibility is pushed to every consumer. A lazy consumer ignores
  the hint and gets the old behavior (plausible wrong answers). This is
  accepted deliberately: the service does not know each consumer's risk
  tolerance.
- Hint thresholds are calibrated per embedder backend — CPU and MPS
  embedders produce slightly different numbers for identical text, so a
  deployment that switches backends must recalibrate. Thresholds follow
  the embedder, not the repo.

## Philosophy

Separation of concerns: retrieval knows scores; products know risk. A
service that abstains *for* you also answers *for* you — and a wrong
abstention at the service layer is unrecoverable for the consumer,
while a wrong consumer policy is one consumer's problem. Ship signal
first; let policies be competitive and replaceable.

## Revisit when

- Evidence that mainstream consumers ignore the hint → consider an
  opt-in server-side abstain mode (never the default).
- Score calibration stabilizes across embedder backends → simplify the
  hint bands.
