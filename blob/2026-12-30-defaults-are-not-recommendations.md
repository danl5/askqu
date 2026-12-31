**English** | [中文](2026-12-30-defaults-are-not-recommendations.zh-CN.md)

# Code defaults are not deployment recommendations

Date: 2026-12-30 (backfilled 2026-12-31) · Status: decided

## Context

Pilot round 2 proved hybrid retrieval (`KB_LEXICAL_MIN_SCORE=0`)
necessary on a real, identifier-dense corpus, while the frozen public-suite
baseline runs dense-only. Obvious follow-up: should the code default
flip to hybrid?

## Decision

No. The code default stays dense-only; hybrid is a deployment-level
environment flag. The default encodes the safest reproducible baseline —
the one the public suite freezes and CI regresses against. Enabling the
lexical channel changes score distributions and threshold semantics in
corpus-dependent ways; that is a deployment calibration act, not a code
act.

## Evidence

- Public suite (prose): dense-only passes frozen gates (holdout Hit@10
  0.924); hybrid adds nothing required.
- Private pilot corpus (identifier-dense): dense-only structurally fails
  OOV queries; hybrid is mandatory (see
  [two corpora, two answers](2026-12-31-two-corpus-evaluation.md)).
- Both are true simultaneously — which is exactly why the choice belongs
  to the deployer.

## Trade-offs

- Risk: a user deploys defaults on an identifier-dense corpus and hits
  empty results on exact-identifier queries. Mitigations: the failure
  mode is loud (empty, not wrong), and the flag is one env var.
- This is a bet about the *median* deployment. If most real corpora turn
  out identifier-dense, the default is wrong for most users and should
  flip — the revisit trigger below operationalizes that.

## Philosophy

A default is a statement about the median deployment, not the best one.
Changing a default is a one-way door (every existing deployment silently
changes behavior on upgrade); adding an env flag is a two-way door. When
evidence supports different settings for different corpora, keep the
knob obvious and the failure mode visible — and write down what would
change your mind.

## Revisit when

Two or more additional real-corpus pilots reproduce the dense-only
structural failure → flip the code default to hybrid and keep the flag
for opting out.
