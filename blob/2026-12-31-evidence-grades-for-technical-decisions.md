**English** | [中文](2026-12-31-evidence-grades-for-technical-decisions.zh-CN.md)

# What round 2 actually settled — and what it didn't

<p class="essay-meta">2026-12-31 · decision policy</p>

*After the second pilot round we listed the technical decisions we
thought were still open. The honest answer was shorter than we
assumed — in both directions: what deserved to be settled was settled,
and what deserved to be killed was killed.*

### Hybrid retrieval: proven

This is not "we prefer it" settled; it is proven settled. Under
pre-registered gates, dev and holdout both came in at Hit@10 1.000 with
zero leaks, and the dense-only failure mode it fixes is structural —
OOV identifiers produce zero candidates — so no amount of tuning the
dense path would have avoided it. The result reproduced on two
independent stacks. It is the strongest result the project has.

### Threshold tuning for no-answer: refuted

Also proven, but in the negative direction. We grid-searched score
floors on the dev split under a hard rule that no answerable query may
lose its correct result, and the optimum turned out to be exactly where
the defaults already sit. The score bands of near-domain negatives and
weak-but-answerable queries overlap completely, so no threshold can
separate them. The full story is in
[mechanism over threshold tuning](2026-12-30-mechanism-over-threshold-tuning.md).
Anyone who feels the urge to retune should read that first.

### The summary index: unproven

Note that unproven is not the same as refuted. Our A/B showed zero
retrieval gain at 54 documents, but that experiment says nothing about
larger corpora, and nothing at all about the summary's second job —
progressive disclosure for token economy — because no experiment has
touched it. Details in
[the summary's two jobs](2026-12-31-summary-two-roles.md).

### Rerank: not even wrong

We have no data: it was never designed, built, or measured. The only
thing we can say is that its headroom is capped from above — Hit@10 is
already 1.000 on both corpora, so a reranker could only polish rank
quality (MRR sits at 0.88), and that only becomes user-visible once a
generation layer consumes top-k results. Building one before then would
be motion without evidence. When a generator does arrive, the
experiment is small: MRR@3 uplift on the frozen query sets.

---

The meta-lesson we took from making this list: "no data" is a
legitimate terminal state for a decision, as long as it is written down
together with the trigger that would reopen it. A paragraph in a
journal is cheaper than a premature feature, and much cheaper than
rediscovering a refuted idea every six months.
