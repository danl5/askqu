**English** | [中文](2026-12-31-two-corpus-evaluation.zh-CN.md)

# Two corpora, two answers

<p class="essay-meta">2026-12-31 · methodology</p>

*Our public benchmark said dense-only retrieval was fine. A real team's
knowledge repo said it falls over. Both were telling the truth — and
the disagreement turned out to be the most useful finding of the whole
exercise.*

We went into the second pilot round believing dense-only retrieval was
basically fine, and the belief had receipts: the public suite
(`eval/open-docs`, ~870 documents from Kubernetes, Prometheus, Helm and
PostgreSQL documentation, 420 queries) had frozen a dense-only operating
point with holdout Hit@10 of 0.924.

Then we pointed the same system at a real team's knowledge repo — 54 ops
notes, 70 queries — and dense-only fell over: 0.879 on dev, with
failures that were not near-misses but empty result sets.

<div class="scoreline">
  <div class="score"><span class="num">0.924</span><span class="label">dense-only · public suite</span></div>
  <div class="score"><span class="num">0.879</span><span class="label">dense-only · real repo</span></div>
  <div class="score"><span class="num win">1.000</span><span class="label">hybrid · real repo</span></div>
</div>

## How zero candidates happen

Every failed query was the same kind: an identifier query — a cluster
ID, a machine name, a ticket number, an alert name. BGE-M3 has never
seen these tokens, so it can only assign them low-confidence embeddings
that land below the dense floor. The floor filters them out, and with
the lexical channel disabled, nothing fires at all. The system was not
ranking its candidates badly; it had no candidates to rank.

The public corpus never showed us this, because prose contains almost
no out-of-vocabulary identifiers. Both suites were telling the truth —
about different corpora.

## Naming the property

So we stopped asking which number was right and asked which corpus
property drove the difference. Once the property has a name —
identifier density — the disagreement turns into a testable prediction:
identifier-dense corpora will break dense-only, prose corpora will not.
That prediction is the most useful thing the whole exercise produced.

The two suites now divide the work. The public suite stays the
reproducible regression gate and the source of publishable numbers;
real-corpus pilots carry more weight in deployment decisions, because
deployment is where real corpora live. The pilot evidence is thin —
54 documents, 70 queries, one team's domain — so we keep the claims
scoped to match. "Identifier-dense corpora need hybrid" is proven;
"every corpus needs hybrid" is not.

The thinness of the evidence initially kept the code default at
dense-only: a default serves the median deployment, our median
reproducible evidence was the prose-heavy public suite, and silently
changing every existing deployment's behavior on upgrade did not look
like something a 54-document decision should do. The decision did not
survive the day it was written down. With this analysis on the table,
the call was that the real-repo optimum should be the product default
— making every deployer hit empty results once before finding the env
var is worse than shipping hybrid out of the box. The default flipped
to hybrid (`KB_LEXICAL_MIN_SCORE=999999` restores dense-only), and
the original tripwire — two more pilots reproducing the failure — was
fired early by a judgment call instead.

If the documents we deploy against ever tilt back toward prose, or the
public suite grows an identifier-dense section, this entry deserves a
rewrite.
