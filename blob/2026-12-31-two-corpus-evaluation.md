**English** | [中文](2026-12-31-two-corpus-evaluation.zh-CN.md)

# Two corpora, two answers

<p class="essay-meta">2026-12-31 · methodology</p>

*Our public benchmark said dense-only retrieval was fine. A real team's
knowledge repo said it falls over. Both were telling the truth — and
the disagreement turned out to be the most useful finding of the whole
exercise.*

We went into the second pilot round believing dense-only retrieval was
basically fine. The belief had receipts: the public suite
(`eval/open-docs`, ~870 documents from Kubernetes, Prometheus, Helm and
PostgreSQL documentation, 420 queries) had frozen a dense-only operating
point with holdout Hit@10 of 0.924.

Then we pointed the same system at a real team's knowledge repo — 54 ops
notes, 70 queries — and dense-only fell over: 0.879 on dev, and the
failures were not near-misses but empty result sets.

<div class="scoreline">
  <div class="score"><span class="num">0.924</span><span class="label">dense-only · public suite</span></div>
  <div class="score"><span class="num">0.879</span><span class="label">dense-only · real repo</span></div>
  <div class="score"><span class="num win">1.000</span><span class="label">hybrid · real repo</span></div>
</div>

## Zero candidates, not wrong candidates

Every failed query was the same kind: identifiers. Cluster IDs, machine
names, ticket numbers, alert names. BGE-M3 has never seen these tokens;
it embeds them into the low-confidence fog below the dense floor, the
floor filters them out, and with no lexical channel enabled nothing
fires at all. Zero candidates, not wrong candidates.

The public corpus never showed us this because prose has no
out-of-vocabulary identifiers. Both suites were telling the truth —
about different corpora.

## Naming the property

So we stopped asking which number was right and asked which corpus
property drove the difference. Once the property has a name —
identifier density — the disagreement turns into a prediction: any
identifier-dense corpus will break dense-only, any prose corpus will
tolerate it. That prediction is the most useful thing the whole
exercise produced.

How the two suites divide the work now: the public suite stays the
reproducible regression gate and the source of publishable numbers;
real-corpus pilots carry more weight in deployment decisions, because
deployment is where real corpora live. The pilot evidence is thin —
54 documents, 70 queries, one team's domain — and we try not to pretend
otherwise. "Identifier-dense corpora need hybrid" is proven; "every
corpus needs hybrid" is not.

If the documents we deploy against ever tilt back toward prose, or the
public suite grows an identifier-dense section, this entry deserves a
rewrite.
