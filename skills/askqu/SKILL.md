---
name: askqu
description: >-
  Query the AskQu team knowledge base (kb_search / kb_outline / kb_read /
  kb_list MCP tools) and interpret results correctly. Use for questions about
  internal docs, runbooks, design decisions, internal tooling/APIs/config/
  error codes, or when the user mentions "知识库 / 内部文档 / kb / AskQu";
  read this before calling any kb_* tool.
---

**English** | [中文](SKILL.zh-CN.md)

# AskQu knowledge base usage procedure

## When to use / not use

- **Use**: internal knowledge questions — team docs, runbooks, design
  decisions, internal tooling usage, incident retrospectives, internal
  APIs/config/error codes.
- **Don't**: general programming/common-knowledge questions (answer
  directly); the user already pasted the document content in the
  conversation (no need to retrieve).

## Standard flow

1. `kb_search(query)` — keep the user's exact identifiers (error codes,
   config names, paths) verbatim in the query; the natural-language part
   may be rephrased.
2. Check each result's `relevance` and `match_reason` (table below).
3. Hit a document but unsure which section → `kb_outline(doc_id)`.
4. **Verify with `kb_read(doc_id, anchor)` before citing** — a snippet is
   a locator, not evidence.
5. Cite the source (document title + anchor) in your answer.

## Interpreting relevance

| Value | Meaning | Behavior |
|---|---|---|
| `high` | Strong topical match | Still verify with `kb_read`. High scores also occur for near-domain hard negatives (wrong version, nonexistent parameter, cross-doc misattribution) — verify "does it answer THIS exact question", not "does it discuss the topic" |
| `medium` | Possibly relevant | Verify via `kb_outline` / `kb_read` before deciding to cite |
| `low` | Weak match | Do not cite by default; use only as a lead when nothing better exists |
| (absent) | Dense channel has no opinion (service degraded or lexical-only hit) | Judge by `match_reason`: `exact` may be cited after verification, `semantic` with caution |

## The no-answer contract (the most important rule)

- When no hit answers **this exact question**, say "the knowledge base has
  no answer" — do **not** cite loosely-related documents to fill the gap;
  that is hallucination fuel.
- Offer self-serve directions: retry with different keywords or exact
  identifiers; browse by domain/doc_type via `kb_list`; (if the deployment
  configured it) suggest checking external sources.
- "Not found" can also mean insufficient permission — you may note "the
  document may exist but you don't have access".

## Anti-patterns

- ❌ Answering from the `kb_search` snippet without reading the body
- ❌ Using `relevance` as a gate ("cite if high, refuse if low") — it is a
  hint; the verdict comes only from `kb_read` verification
- ❌ Citing the "most relevant" doc when nothing actually answers
- ❌ Bulk-reading many full documents into context — locate with
  `kb_outline` first, then read precisely
- ❌ Hiding a `degraded` response — tell the user "semantic channel
  degraded, results may be incomplete"

## Notes

- All tools authorize per call as the calling user; results vary by
  identity. Do not cache or relay retrieval results across users.
