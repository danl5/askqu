**English** | [中文](README.zh-CN.md)

# The AskQu decision journal

*Measured decisions from the team building AskQu — a self-hosted
knowledge base that answers with citations, permissions, and honest
abstention.*

Every essay here starts from a question we actually had to answer —
is dense retrieval enough? why not just grep the repo? is this index
worth its servers? — and ends with evidence: query sets, gates, and
numbers, including the ones that hurt.

<p class="index-date">2026-12-31</p>

- [Two corpora, two answers](2026-12-31-two-corpus-evaluation.md)
  <span class="teaser">Our public benchmark said dense-only retrieval was fine. A real team's knowledge repo said otherwise. Both were right.</span>
- [What round 2 actually settled](2026-12-31-evidence-grades-for-technical-decisions.md)
  <span class="teaser">One decision proven, one refuted, one unproven, one not even wrong — and why "no data" is a legitimate answer.</span>
- [The summary's two jobs, and a zero that needs careful reading](2026-12-31-summary-two-roles.md)
  <span class="teaser">We measured one of the summary index's two jobs. The number was zero — and both tempting readings of it are wrong.</span>
- [Direct-read agent vs a retrieval service](2026-12-31-direct-read-vs-retrieval-service.md)
  <span class="teaser">Why not just let the agent read the repo? We ran the bakeoff. The score was 29/31 vs 31/31, and the two misses are the whole story.</span>

<p class="index-date">2026-12-30</p>

- [Code defaults are not deployment recommendations](2026-12-30-defaults-are-not-recommendations.md)
  <span class="teaser">The pilot said hybrid was necessary. We still didn't flip the code default — a bet, with a tripwire.</span>
- [Two channels, RRF, and the router we refused to build](2026-12-30-two-channels-rrf-no-llm-router.md)
  <span class="teaser">Letting an LLM route queries to a retrieval channel was the fashionable design. We run both channels every time instead.</span>
- [No-answer means an empty result](2026-12-30-no-answer-means-empty.md)
  <span class="teaser">The strictest possible abstention definition, chosen on purpose — and the 0.40 score it produced is a pointer, not a shame.</span>
- [Mechanism over threshold tuning](2026-12-30-mechanism-over-threshold-tuning.md)
  <span class="teaser">A grid search with one hard rule killed the tuning idea so cleanly that nobody has to feel the urge again.</span>
- [Relevance hint: abstention is the consumer's job](2026-12-30-relevance-hint-consumer-side-abstention.md)
  <span class="teaser">The service can't tell "weak but real" from "plausible but wrong". So it ships signal, not verdicts.</span>
