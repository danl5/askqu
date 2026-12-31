**English** | [中文](2026-12-31-direct-read-vs-retrieval-service.zh-CN.md)

# Direct-read agent vs a retrieval service: testing the null hypothesis

<p class="essay-meta">2026-12-31 · decided — product positioning</p>

*Every knowledge-base product lives under one uncomfortable question:
why not just let the coding agent read the repo? If that is enough,
AskQu solves a problem nobody has. So we ran the comparison for real.*

The agent already has `ls`, `grep`, and file reads; on a small, tidy
repo that looks like enough. Rather than argue, we drew a 31-case
sample from the pilot query set (8 exact, 8 fuzzy, 8 mixed, 7
ambiguous) and had four sub-agents play the direct-read agent —
navigation, grep, and file reads only, at most 8 hops per question,
required to name one answer document. Same questions against AskQu's
hybrid retrieval.

## The bakeoff

<div class="scoreline">
  <div class="score"><span class="num win">31/31</span><span class="label">AskQu hybrid</span></div>
  <div class="score"><span class="num">29/31</span><span class="label">direct-read · avg 2.9 hops</span></div>
</div>

| bucket | direct-read | AskQu |
|---|---|---|
| exact | 6/8 | **8/8** |
| fuzzy | 8/8 | 8/8 |
| mixed | 8/8 | 8/8 |
| ambiguous | 7/7 | 7/7 |

## Anatomy of the two misses

The interesting part is not the score but what failed. Both misses
were out-of-vocabulary identifier queries — the same class that
defeats dense-only retrieval. In each, grep did its job and returned
the identifier in several documents; what failed was the judgment
after. One agent picked a runbook whose framing says "read this before
you operate" over the incident's actual home document, because the
runbook *sounded* more authoritative.

And note: the agents answered 8 out of 8 questions with zero
abstentions — including the two they got wrong. Confidently wrong is
the failure mode we keep meeting in every system that has no scores
attached.

## The structural list

The rest of the weakness list is structural rather than statistical.
Direct-read has no abstention signal of any kind. Its 2.9 hops per
question were only possible because this particular repo maintains a
hand-curated navigation index that names candidate docs per topic —
unindexed repos cost far more, and the index itself rots. Each
question costs about three LLM round-trips instead of one
millisecond-scale API call, and at thousands of documents
grep-everything stops fitting in a context window. There is no ACL at
all: repo access means seeing everything, which across team boundaries
is not a shortcoming but a disqualifier. And there is no telemetry —
nothing to audit, measure, or improve against.

## Where direct-read wins

To be fair: zero infrastructure, always reads the latest (no sync
lag), and it's free when the agent is already working in the repo. For
one person, one repo, no permission boundaries, it is a perfectly
reasonable default.

## The moat

Our takeaway: the competitor is not grep — it is grep plus a confident
narrator. Retrieval's moat was never "finding" (everyone finds); it is
ranking under ambiguity, saying "nothing here" when there is nothing,
and enforcing who may see what. The exact bucket is where both naive
baselines fail together and hybrid wins alone — the hardest-earned
evidence of this pilot. If agent navigation tooling materially
improves — repos shipping maintained semantic indexes, agents ranking
their own grep hits — we will rerun this bakeoff on a fresh sample.
