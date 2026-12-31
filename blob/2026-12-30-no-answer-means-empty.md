**English** | [中文](2026-12-30-no-answer-means-empty.zh-CN.md)

# No-answer means an empty result

2026-12-30 (backfilled 2026-12-31)

Early in the evaluation work we had to pick what "the corpus has no
answer" means for scoring purposes. Two definitions were on the table:
the system must return an empty result set, or it may return results as
long as none is relevant. The user picked the strict one —
`expected.no_answer_mode: "empty"` — and the months since have shown
how much that choice mattered.

The reasoning at the time was about failure modes. A knowledge base
that returns plausible-looking wrong documents is worse than one that
returns nothing, because "confidently wrong" is the failure we kept
meeting everywhere: dense retrieval conflating look-alike entities,
reading agents narrating a candidate set into an answer. An empty
result is the only abstention signal a consumer can act on without
understanding anything about scores. Softening the definition to "no
relevant results" would have required every consumer to become a
relevance judge — which is precisely the judgment we knew systems
lack.

What we did not fully foresee was how productive the strictness would
be. The query set includes near-domain hard negatives — renamed-away
ticket prefixes, nonexistent cluster IDs, deleted documents — built to
seduce the system into a plausible answer. Under the strict definition,
our no-answer score on the real corpus is 0.40, against a 1.000 hit
rate on answerable queries. That gap is uncomfortable to show people.
It is also the exact discomfort that forced the two best pieces of
follow-up work: the proof that no threshold can close the gap (see
[mechanism over tuning](2026-12-30-mechanism-over-threshold-tuning.md)),
and the relevance-hint mechanism that grew out of that proof (see
[relevance hint](2026-12-30-relevance-hint-consumer-side-abstention.md)).
A gate we could have passed by softening the definition would have
hidden all of it.

So the 0.40 stays in the reports, unembarrassed. A gate you can pass by
accident teaches nothing; a gate you cannot yet pass tells you where
the missing mechanism lives. If consumers one day adopt hint-based
abstention for real, "empty" may soften into "empty or all-low" —
scored on returned hints rather than result count. The hard negatives
stay either way.
