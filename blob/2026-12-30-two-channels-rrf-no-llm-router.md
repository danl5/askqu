**English** | [中文](2026-12-30-two-channels-rrf-no-llm-router.zh-CN.md)

# Two channels, RRF, and the router we refused to build

<p class="essay-meta">2026-12-30 · decided — retrieval architecture</p>

*AskQu needs two kinds of matching that pull in opposite directions:
exact (identifiers, error codes, paths) and semantic (paraphrase,
translation, vague remembering). The fashionable architecture at
design time was an LLM that looks at the query and routes it to the
right channel. We run both channels on every query instead. This is
why.*

## Complementary failures

The two channels fail in complementary ways. Lexical search cannot
paraphrase; dense embedding cannot represent tokens it has never seen.
The pilot later made this painfully concrete — dense-only returned
literally zero candidates on out-of-vocabulary identifier queries, and
the lexical channel caught every one of them.

A router has to predict, before seeing any results, which failure mode
the query is about to hit. That is a bet placed before evidence is
gathered. Fusion is a bet placed after.

## Why RRF, not score fusion

RRF asks for nothing we cannot provide. Lexical and dense scores live
on incommensurable scales, and their relationship shifts with the
corpus and even with the embedder backend — we watched CPU and MPS
embedders assign different numbers to identical text. RRF consumes
ranks rather than scores, so none of that calibration debt exists.

The price is that it ignores magnitudes — a runaway top score gets no
extra credit — which we cover with per-channel floors, the same floors
that feed the relevance hint.

## The router's imported failure mode

An LLM router would import the exact failure mode documented in
[direct-read vs retrieval service](2026-12-31-direct-read-vs-retrieval-service.md):
a confident narrator making an irreversible early decision with no
scores attached. If the router is wrong, the right channel never runs,
and nothing downstream can see what was missed. Fusion is dumber and
strictly safer: the worst case is a wasted millisecond-scale second
search.

## The rule

When failure modes are complementary and the marginal cost is small,
deterministic redundancy beats learned routing. Route with models when
the channels themselves are expensive. Ours are not. If indexes grow
to the point where two retrievals per query actually hurt, or a third
channel exposes fusion pathologies the floors cannot fix, this entry
gets a sequel.
