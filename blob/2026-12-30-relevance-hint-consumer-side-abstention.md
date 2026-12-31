**English** | [中文](2026-12-30-relevance-hint-consumer-side-abstention.zh-CN.md)

# Relevance hint: abstention is the consumer's job

<p class="essay-meta">2026-12-30 · decided — API design</p>

*[The threshold-tuning proof](2026-12-30-mechanism-over-threshold-tuning.md)
left us with an uncomfortable shape: the service cannot, by any score
threshold, tell "weak but real" from "plausible but wrong". If the
service cannot decide to abstain, where does abstention live?*

Our answer: with the consumer. The service's job is to ship honest
signal.

## The mechanism

The mechanism is small. Every search result carries a relevance hint —
high, medium, low, or none — derived from where its score sits against
the per-channel floors. The API returns it alongside the results, and
the consumer — an MCP client, the UI, a future generator — decides
whether to answer, hedge, or refuse. Signal, not verdicts.

## Under attack

What makes this more than a shrug is how it held up under attack. On
the real corpus we collected 12 confusable returns: results that
looked plausible but were not the gold answer — exactly the cases that
defeat thresholds.

<div class="scoreline">
  <div class="score"><span class="num win">0/12</span><span class="label">traps labeled high</span></div>
  <div class="score"><span class="num">42%</span><span class="label">true hits covered by high</span></div>
</div>

Zero of the twelve were labeled high. Meanwhile high covers 42% of
true hits, so a consumer with the simple policy "refuse anything below
high" would have rejected every trap and kept a large share of real
answers. Zero false confidence is the property no threshold could ever
buy, because the hint is not trying to separate the unseparable — it
is just reporting, honestly, where each result sits.

## The accepted trade-offs

The trade-offs are real and we accepted them with eyes open. A lazy
consumer can ignore the hint and get the old behavior — plausible
wrong answers — and there is nothing the service can do about that,
because the service does not know each consumer's risk tolerance. And
the hint bands are calibrated per embedder backend: CPU and MPS
embedders assign slightly different numbers to identical text, so a
deployment that switches backends must recalibrate. Thresholds follow
the embedder, not the repository.

## The principle

Separation of concerns. Retrieval knows scores; products know risk. A
service that abstains *for* you also answers *for* you — and a wrong
abstention at the service layer is unrecoverable for every consumer,
while a wrong consumer policy is one consumer's problem. If mainstream
consumers turn out to ignore the hint in practice, we will consider an
opt-in server-side abstain mode — opt-in, never default. And if score
calibration ever stabilizes across backends, the bands can get
simpler. Until then: signal, not verdicts.
