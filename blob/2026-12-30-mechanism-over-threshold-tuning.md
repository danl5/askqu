**English** | [中文](2026-12-30-mechanism-over-threshold-tuning.zh-CN.md)

# Mechanism over threshold tuning

<p class="essay-meta">2026-12-30 · decided — no-answer handling</p>

*When the no-answer score on the real corpus stuck at 0.40, the
instinct was obvious and universal: tune the score floors until the
near-domain negatives fall below them. We felt it too. Instead of
acting on it, we ran the experiment that would either justify the
tuning or kill it.*

It killed it, cleanly enough that nobody has to feel the urge again.

## Zero-casualty tuning

The setup: grid-search the floor values, dev split only, under one
hard rule — no answerable query may lose its correct result.
Zero-casualty tuning, because a floor that rejects one more negative
by sacrificing one real answer is not an improvement; it is a trade we
refused to make in the dark.

<div class="scoreline">
  <div class="score"><span class="num">4/10</span><span class="label">best achievable no-answer rejection</span></div>
</div>

The best achievable configuration under that constraint is exactly
what the default floors already deliver: 4 of 10 no-answer cases
correctly rejected. Every additional correct rejection costs at least
one answerable casualty. The ceiling is not a matter of searching
harder; it is a property of the score space.

## Why the ceiling is real

The distributions explain why. Near-domain negatives — a renamed-away
ticket prefix, a cluster that never existed — reach dense top scores
of 0.55 to 0.70, fully overlapping the low zone of answerable queries.
Where bands overlap, no threshold separates them.

And the information that *would* separate them — "this prefix was
renamed away last month", "this cluster ID is not in the inventory" —
is simply not present in any score. It lives in world knowledge and in
the corpus's change history. You cannot threshold your way to
information that is not in the number.

## Two disciplines

The search ran on dev only; the holdout stayed frozen, because a
threshold tuned on the holdout produces a prettier number and a
worthless conclusion. And the negative result was shipped in the
report as-is, because a proven ceiling is a gift: it closes a whole
branch of the search tree and redirects effort to where the missing
information actually lives — which is how the relevance hint was born
(see [relevance hint](2026-12-30-relevance-hint-consumer-side-abstention.md)).

## The caveat

This proof is about *this* score distribution. If the scoring model
changes — a reranker, a new embedder, a new channel — the overlap has
to be re-measured from scratch. The ceiling is durable; its proof is
not.
