**English** | [中文](2026-12-31-evidence-grades-for-technical-decisions.zh-CN.md)

# What round 2 actually settled — and what it didn't

2026-12-31

After the second pilot round we listed the technical decisions we
thought were still open, and the honest answer turned out to be: fewer
than we assumed — in both directions.

**Hybrid retrieval is settled.** Not "we prefer it" settled — proven
settled. Pre-registered gates, dev and holdout both at Hit@10 1.000,
leaks zero, and the dense-only failure mode it fixes is structural
(OOV identifiers produce zero candidates), not something a better
tuned dense path would have caught. Reproduced on two independent
stacks. This is the strongest result the project has.

**Threshold tuning for no-answer is dead.** Also proven, in the
negative: a grid search over score floors on the dev split, under a
hard rule that no answerable query may lose its correct result, found
the optimum is exactly where the defaults already sit. The score bands
of near-domain negatives and weak-but-answerable queries overlap
completely, so no threshold separates them. The full story is in
[mechanism over threshold tuning](2026-12-30-mechanism-over-threshold-tuning.md).
Anyone who feels the urge to retune should read that first.

**The summary index is unproven — which is not the same as refuted.**
Our A/B showed zero retrieval gain at 54 documents, but that experiment
says nothing about larger corpora, and nothing at all about the
summary's second job (progressive disclosure for token economy), which
no experiment has touched. Details in
[the summary's two jobs](2026-12-31-summary-two-roles.md).

**Rerank is not even wrong.** We have no data — it was never designed,
built, or measured. The only thing we can say is that its headroom is
capped from above: Hit@10 is already 1.000 on both corpora, so a
reranker could only polish rank quality (MRR sits at 0.88), and that
only becomes user-visible when a generation layer consumes top-k
results. Until then, building one would be motion without evidence.
When a generator does arrive, the experiment is small: MRR@3 uplift on
the frozen query sets.

The meta-lesson we took from making this list: "no data" is a
legitimate terminal state for a decision, as long as it is written down
with the trigger that would reopen it. A paragraph in a journal is
cheaper than a premature feature, and much cheaper than rediscovering a
refuted idea every six months.
