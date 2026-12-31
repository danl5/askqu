**English** | [中文](2026-12-31-two-corpus-evaluation.zh-CN.md)

# Two corpora, two answers

Date: 2026-12-31 · Status: decided (methodology)

## Context

AskQu evaluates itself on two worlds:

- a **public suite** (`eval/open-docs`, 420 cases over ~870 docs built from
  Kubernetes / Prometheus / Helm / PostgreSQL documentation) — reproducible,
  CI-able, licensable, and the basis of the frozen v1 operating point;
- a **private pilot corpus** — 54 real ops-notes documents from one team's
  knowledge repo, with a 70-case query set (dev/holdout 3:2), run twice so
  far. Realistic, but small, single-domain, and unpublishable.

After pilot round 2 the two corpora had given opposite answers to the same
question — *is dense-only retrieval enough?* — and we had to decide which
one to believe.

## Decision

Treat the two suites as measuring different risks, not as competing
oracles. Weight real-corpus evidence higher for deployment decisions about
real corpora; keep the public suite as the reproducible regression gate
and the basis for frozen, publishable numbers.

## Evidence

| | public suite | private pilot corpus |
|---|---|---|
| dense-only Hit@10 | 0.924 (holdout; frozen operating point) | 0.879 (dev) — **structural failure** |
| hybrid Hit@10 | not needed to pass gates | 1.000 (dev) / 1.000 (holdout), leaks 0 |

The dense-only failures on the real corpus were not borderline: out-of-vocabulary
identifiers (cluster IDs, machine names, ticket numbers, alert names) scored
below the dense floor, so *zero* channels fired and the system returned
empty result sets. BGE-M3 simply cannot represent tokens it has never seen;
no amount of tuning fixes a missing representation. The public corpus is
prose — it contains almost no such identifiers — so the failure mode is
invisible there.

## Trade-offs

- The public suite is what we can show, reproduce, and run in CI. The
  private corpus is what we actually deploy against. Optimizing only for
  the former would have shipped a known failure mode.
- The private evidence is thin: 54 docs, 70 queries, holdout n=24, one
  team domain. We must not over-extrapolate ("every corpus needs hybrid"
  is not proven; "identifier-dense corpora need it" is).

## Outcome

The hybrid operating point (`KB_LEXICAL_MIN_SCORE=0`) was selected on
private-corpus evidence, while the code default stayed dense-only (see
[defaults are not recommendations](2026-12-30-defaults-are-not-recommendations.md)).
Without the pilot, the public suite alone would have left the failure
undiscovered.

## Philosophy

An evaluation suite is a *hypothesis about the deployment corpus*, not an
oracle. When two suites disagree, the productive question is not "which
number is right" but "which corpus property drives the delta" — here,
OOV identifier density. Once the property is named, the disagreement
becomes a prediction: any identifier-dense corpus will break dense-only,
any prose corpus will tolerate it.

## Revisit when

- The deployment corpus mix changes materially (e.g., prose-heavy sources
  dominate), or
- the public suite grows an identifier-dense section — then re-check
  whether its frozen operating point still matches real-corpus behavior.
