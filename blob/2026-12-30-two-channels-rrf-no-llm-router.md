**English** | [中文](2026-12-30-two-channels-rrf-no-llm-router.zh-CN.md)

# Two channels, RRF, no LLM router

Date: 2026-12-30 (backfilled 2026-12-31) · Status: decided (design, v1)

## Context

AskQu needs both exact matching (identifiers, error codes, paths) and
semantic matching (paraphrase, cross-language). Two architectures were
on the table: run both channels always and fuse, or let an LLM classify
the query and route it to one channel.

## Decision

Run the lexical (full-text/BM25-style) and dense vector channels on every
query and fuse with Reciprocal Rank Fusion (k=60). Never let an LLM
router pick one channel. Both channels share the same ACL filtering, and
fusion happens after.

## Evidence

- The channels' failure modes are complementary: lexical misses
  paraphrases; dense misses out-of-vocabulary identifiers. Pilot OP1 vs
  OP2 made this concrete — dense-only returned *empty* on OOV queries
  (below floor, zero channels), and the lexical channel recovered every
  one of them.
- RRF needs no score calibration between channels (rank-based), which
  matters because lexical and dense scores live on incommensurable
  scales whose relationship shifts per corpus and per embedder backend.
- LLM routing would import the exact failure mode documented in
  [direct-read vs retrieval service](2026-12-31-direct-read-vs-retrieval-service.md):
  a confident narrator making an irreversible early decision with no
  scores attached.

## Trade-offs

- ~2× retrieval work per query. At current scale this is milliseconds;
  noted as the cost of determinism.
- RRF ignores score magnitudes — a runaway top score gets no extra
  weight. Mitigated by per-channel score floors, which also feed the
  relevance hint.
- Fusion can shuffle ranks when channels disagree (observed: 3/70 cases
  moved when a third channel joined; net noise).

## Philosophy

Deterministic redundancy beats learned routing when failure modes are
complementary and the marginal cost is small. Routing is a bet placed
before evidence is gathered; fusion is a bet placed after. Use models to
route only when the channels themselves are expensive — ours are not.

## Revisit when

- Per-query retrieval cost becomes material (much larger indexes), or
- a third channel's addition shows RRF rank-fusion pathologies that
  floors cannot fix.
