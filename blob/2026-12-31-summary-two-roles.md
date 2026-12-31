**English** | [中文](2026-12-31-summary-two-roles.zh-CN.md)

# The summary's two jobs, and a zero that needs careful reading

<p class="essay-meta">2026-12-31 · decided — feature kept, claims scoped</p>

*We measured one of the summary index's two jobs. The number was zero —
and both tempting readings of that zero are wrong.*

The design gives the one-to-two-sentence document summary two different
jobs. Job one is retrieval: an L0 document-level channel, indexing
`title + summary` with its own vector and full-text record, fused with
the chunk channels by RRF. Job two is consumption: a caller reads the
summary first to judge relevance and only fetches the full document when
it looks worthwhile — the progressive-disclosure, token-economy path.

## Job one, measured

After the pilot we finally had both halves of an A/B: the same database,
the same 70 queries, before and after generating all 54 summaries and
embedding them into the L0 index. The result:

| metric | summary-free | summary-rich |
|---|---|---|
| Hit@10 (dev / holdout) | 1.000 / 1.000 | 1.000 / 1.000 |
| MRR | 0.879 | 0.883 |
| no-answer correct | 0.40 | 0.40 |
| leaks | 0 | 0 |

Three of seventy cases changed rank at all — two up, one down. That is
noise.

## Two wrong readings of zero

"The summary index is useless, delete it" overclaims: at 54 documents
the chunk channels already saturate Hit@10, so a third channel had no
headroom in which to show anything, and the experiment is silent about
corpora a hundred times larger, where document-level routing is supposed
to earn its keep. "The summary helps retrieval" is equally unsupported
by this data. What the experiment actually covers is one job at one
scale.

Job two was never touched: no harness exists yet for measuring tokens
per answered question, so that hypothesis lives where open experiments
belong — in the evaluation plan, not in this journal.

## What we decided

Keep the feature, scope the claims. The pipeline costs real
infrastructure — a 4B LLM service, a job queue, freshness tracking —
and what makes that bet reversible is the write discipline we kept from
the start: summaries never overwrite human or stale entries, and they
never leak into the chunk text. If job two turns out worthless too,
removal is a cleanup rather than a surgery.

One more thing this round taught us, and it generalizes: a "no gain"
result is only ever about what was actually measured. Write down which
job each experiment covers, or future-you will cite the wrong half of
the conclusion. If the corpus crosses roughly a thousand documents, or
MCP consumers start complaining about context pressure, this entry is
due for a second round.
