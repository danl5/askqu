**English** | [中文](2026-12-31-direct-read-vs-retrieval-service.zh-CN.md)

# Direct-read agent vs a retrieval service: testing the null hypothesis

Date: 2026-12-31 · Status: decided (product positioning)

## Context

The null hypothesis for the whole product: *why not just let the coding
agent read the repo?* Modern agents have `ls`, `grep`, and file reads;
on a small, well-organized repo that looks sufficient. If true, AskQu
solves a non-problem. We ran a paired bakeoff to find out.

## Decision

Position AskQu's value, in order: **exact-query ranking > saved reading
hops > ACL / scale / measurability (structural)**. Do not claim
"agents can't find things" — they usually can. Claim what the data
shows: they find *and misjudge*, at higher cost, with no guardrails.

## Evidence

31-case paired sample from the private pilot query set (exact 8, fuzzy 8,
mixed 8, ambiguous 7). Four sub-agents simulated a direct-read agent
(navigation + grep + file reads only, ≤8 hops per question) against AskQu
hybrid retrieval on identical cases:

| bucket | direct-read | AskQu |
|---|---|---|
| exact | 6/8 | **8/8** |
| fuzzy | 8/8 | 8/8 |
| mixed | 8/8 | 8/8 |
| ambiguous | 7/7 | 7/7 |
| **total** | **29/31 (93.5%)**, avg 2.9 hops | **31/31** |

Both direct-read misses were out-of-vocabulary identifier queries — the
same class that defeats dense-only retrieval. Grep returns a *candidate
set*, not a judgment: the identifier appeared in several docs, and the
agent picked the one with the authoritative-sounding framing (a "read
this before operating" runbook) over the incident's home doc. It answered
8/8 with no nulls — including the 2 it got wrong. Confidently wrong is
the failure mode; we have seen it in every system without scores.

### Structural weaknesses (beyond this sample)

- **No abstention**: no scores, no relevance signal, no "I don't know".
- **Depends on a curated index**: 2.9 hops/query was only possible
  because the repo maintains a hand-curated navigation file that names
  candidate docs per topic. Unindexed repos cost far more, and the index
  itself rots. Results do not generalize.
- **Cost and scale**: ~2.9 LLM round-trips per question vs one
  millisecond-level API call; at thousands of docs, grep-everything +
  read-headers overflows the context window.
- **No ACL**: repo access means seeing everything — a disqualifier
  across team boundaries, not a shortcoming.
- **No telemetry**: nothing to audit, measure, or hillclimb.
- **Single source**: one repo at a time; no federation, no unified
  ranking.

### Where direct-read honestly wins

Zero infrastructure; always reads the latest (no sync lag); free when
the agent is already working in the repo. For a solo user, one repo, no
permission boundaries, it is a reasonable default.

## Philosophy

The competitor is not grep — it is *grep plus a confident narrator*.
Retrieval's moat is not finding (everyone finds); it is ranking under
ambiguity, saying "nothing here" when there is nothing, and enforcing
who may see what. The exact bucket is where both naive baselines
(dense-only and direct-read) fail together and hybrid wins — the
hardest-earned evidence of this pilot.

## Revisit when

Agent navigation tooling materially improves (e.g., repos ship
maintained semantic indexes, or agents gain native ranking over grep
hits) — then rerun the bakeoff on a fresh sample.
