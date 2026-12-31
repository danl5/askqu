**English** | [中文](2026-12-30-defaults-are-not-recommendations.zh-CN.md)

# Code defaults are not deployment recommendations

<p class="essay-meta">2026-12-30 · decided — defaults stay dense-only, hybrid is one env var away</p>

*Right after the pilot proved hybrid retrieval necessary on a real
corpus, the obvious next step was to flip the code default. We almost
did it on the spot. We didn't — and the reasoning is worth recording
because it will look tempting again.*

## A default is a statement about the median

A default describes the median deployment, not the best one. Our
median *reproducible* evidence is the public suite — prose-heavy,
frozen at dense-only, passing its gates at 0.924. The pilot that
proved hybrid necessary is one private corpus: 54 documents, one
team's domain, unpublishable.

Changing a code default is also a one-way door: every existing
deployment silently changes behavior on the next upgrade. Adding an
environment flag is a two-way door — the deployer walks through it
deliberately, after looking at their own corpus.

## The deeper reason

Enabling the lexical channel changes score distributions and threshold
semantics in corpus-dependent ways. Floors, relevance hints, and
no-answer behavior all sit on top of those distributions. Deciding to
shift them is a calibration act, and calibration belongs to the
deployment, not the codebase.

## The honest risk

We are not hiding from what this bet costs. A user who deploys
defaults onto an identifier-dense corpus will get empty results on
exact-identifier queries, and might reasonably conclude the product is
broken. Our mitigations: the failure is loud (empty, not wrong), the
fix is one env var (`KB_LEXICAL_MIN_SCORE=0`), and the failure mode is
documented. But honesty requires spelling out what this is: a bet that
the median deployment looks more like the public suite than like our
pilot.

## The tripwire

A bet like this needs a tripwire. Ours: if two more real-corpus pilots
reproduce the dense-only structural failure, the default flips to
hybrid and the flag becomes an opt-out. Until then, the code says
dense-only and the docs say why.
