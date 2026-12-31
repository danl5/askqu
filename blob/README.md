**English** | [中文](README.zh-CN.md)

# blob/ — the AskQu decision journal

Blog-style decision records ("blobs"): one file per decision, written while
the context is still hot. Looser than an ADR — narrative is welcome, and
entries may be amended later with "what we got wrong" follow-ups. A wrong
turn that is written down is worth more than a right turn that is not.

## Conventions

- One decision per file, date-prefixed: `YYYY-MM-DD-slug.md`.
- Bilingual: English canonical `X.md`, Chinese `X.zh-CN.md`, linked at top.
- Suggested sections (not mandatory): Context / Decision / Evidence /
  Trade-offs / Outcome / Philosophy / Revisit when.
- Sanitized: this is a public repo. Private pilot data is cited as
  "private pilot corpus" with numbers only — never name repos, tickets,
  clusters, companies, or internal domains.
- Concluded things only: a blob records findings, insights, and
  decisions. Open questions, untested hypotheses, and planned
  experiments belong to the plan/roadmap docs
  (`docs/eval-dataset-v1-plan.md`, HANDOFF next steps), not here.
- A record is a pause button, not a tombstone: every "rejected" or
  "not now" entry names the trigger that would reopen it. A "revisit
  when" trigger is part of a decision, not an open end.

## Entries

### 2026-12-31 — pilot round 2 follow-ups

- [Two corpora, two answers](2026-12-31-two-corpus-evaluation.md) — the
  public suite and the real repo disagreed about dense-only; both were
  right, about different corpora.
- [Grading the evidence](2026-12-31-evidence-grades-for-technical-decisions.md)
  — hybrid: conclusive; threshold tuning: conclusively rejected; summary:
  unproven; rerank: no data at all.
- [The summary's two jobs](2026-12-31-summary-two-roles.md) — we measured
  the retrieval role (zero gain at 54 docs); the token-economy role is
  still an untested hypothesis.
- [Direct-read agent vs a retrieval service](2026-12-31-direct-read-vs-retrieval-service.md)
  — the null hypothesis of the whole product, tested: 29/31 vs 31/31.

### 2026-12-30 — backfilled earlier decisions

- [Code defaults are not deployment recommendations](2026-12-30-defaults-are-not-recommendations.md)
  — hybrid stays an env flag, not the code default.
- [Two channels, RRF, no LLM router](2026-12-30-two-channels-rrf-no-llm-router.md)
  — deterministic redundancy over learned routing.
- [No-answer means an empty result](2026-12-30-no-answer-means-empty.md) —
  the strictest abstention definition, chosen on purpose.
- [Mechanism over threshold tuning](2026-12-30-mechanism-over-threshold-tuning.md)
  — a proven ceiling closes a branch of the search tree.
- [Relevance hint: abstention is the consumer's job](2026-12-30-relevance-hint-consumer-side-abstention.md)
  — the service provides signal, not verdicts.
