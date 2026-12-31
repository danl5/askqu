**English** | [中文](README.zh-CN.md)

# blob/ — the AskQu decision journal

> Read online: **<https://danl5.github.io/askqu/>**

Essays, not forms. Each file here starts from a real question or a real
surprise, walks through what we actually did, and lands on what we now
believe and why. Some are short, some meander; the shape follows the
story, not a template. What they share: every claim has data or a
reproducible path behind it, and the wrong turns are kept, not edited
out.

Rules of the house:

- Concluded things only. Findings, insights, decisions. Open questions
  and untested experiments belong to the plan docs
  (`docs/eval-dataset-v1-plan.md`, HANDOFF next steps).
- No fixed sections. If a piece needs a table it has one; if it needs
  three paragraphs and nothing else, that's what it gets.
- Every "not now" or "rejected" says what would change our mind —
  woven into the text, not stapled on as a form field.
- Sanitized: this is a public repo. Private pilot data appears as
  "private pilot corpus" with numbers only — never name repos, tickets,
  clusters, companies, or internal domains.
- Bilingual: English canonical `X.md`, Chinese `X.zh-CN.md`. Both are
  written by a person; small divergences of idiom are fine.
- File names: `YYYY-MM-DD-slug.md`, the date being when the conclusion
  formed.

## Entries

### 2026-12-31 — pilot round 2 follow-ups

- [Two corpora, two answers](2026-12-31-two-corpus-evaluation.md) — the
  public suite and the real repo disagreed about dense-only; both were
  right, about different corpora.
- [What round 2 actually settled](2026-12-31-evidence-grades-for-technical-decisions.md)
  — one decision proven, one refuted, one unproven, one not even wrong.
- [The summary's two jobs](2026-12-31-summary-two-roles.md) — we measured
  one of them. The number was zero, and the zero needs careful reading.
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
