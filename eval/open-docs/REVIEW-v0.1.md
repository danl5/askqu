**English** | [中文](REVIEW-v0.1.zh-CN.md)

# Second-annotator review — open-docs v0.1 (81 cases)

Date: 2026-12-30
Reviewer: agent (second-annotator role; first annotator is the v0.1 author)
Scope: all 81 cases in `queries.jsonl`, against the frozen `fixture.json` (200 sections / 13 docs)
Method: deterministic checks (`review.py`, 10 rules) + per-case judgment (query naturalness, whether gold evidence answers the question, negative-case rationale, MNR set correctness)
Principle: zero changes to the frozen v0.1 files; findings are recorded in this report and go to the first annotator/user for adjudication.

## Verdict

**All 81 cases valid**: no dead gold, no duplicate cases, no cases unanswerable due to missing evidence.
75 cases pass directly; 6 cases flagged for adjudication (1 evidence anchor, 3 bucket assignments, 2 weak query quality).
Plus 4 systemic recommendations for v1 (no change to v0.1).

## Deterministic check results (review.py, 10 findings → review rulings)

| finding | ruling |
|---|---|
| int-exact-009 `exact-evidence` | **Upheld**, see F1 |
| int-multi-006/008/009 `multi-shape` | **Upheld (definitional issue)**, see F2 |
| int-filter-003 / int-filter-006 `query-not-title` | Partially upheld (weak but not invalid), see F3 |
| int-exact-002 `query-not-title` | Not upheld: the query references a documented feature name — a natural question |
| int-fuzzy-002 / 004, int-multi-005 `query-not-title` | Not upheld: `GitHub`/`Confluence`/`运行` are common-word false positives |

## Adjudication queue

### F1. int-exact-009 — evidence anchor does not contain the identifier (recommendation: add gold)

- Q: `` `document_summary_index` 在两层索引中代表哪一层？ ``
- Current gold: `docs/summary-design.md#5. 索引：v1 定为两层` — answers the question (L0), but **the literal `document_summary_index` never appears in that section**; an exact-bucket evidence anchor should contain the identifier.
- The identifier actually appears in `docs/askqu-design.md#7.6 Embedding 与索引` (DDL form), `docs/askqu-design.md#写回、来源与手动保护`, and in the same file's `docs/summary-design.md#7. 实现顺序` (verified section by section).
- Recommendation (handle in v1): add `#7.6` (or the same file's `#7. 实现顺序`) as a second gold, or move this case to the mixed bucket. v0.1 is frozen, no change; note that the current gold does not affect retrieval scoring correctness (the answer is indeed in that section) — what it affects is the exact bucket's "lexically locatable evidence" strictness.

### F2. int-multi-006 / 008 / 009 — multi bucket definition (recommendation: pin the semantics in the v1 schema)

- These three cases have gold in **two sections of the same file** (e.g. askqu-design #6.1 + #6.5); the other 7 multi cases have gold across two files.
- If multi = multi-document (file), these 3 cases should change buckets (closer to mixed); if multi = multi-passage evidence, the status quo is correct.
- Recommendation: the v1 schema should hard-pin the slice semantics (recommend multi = multi-section evidence, aligned with the "document aggregation/anchor" slicing); v0.1 stays as-is and the interpretation is noted in the v1 report.

### F3. int-filter-003 / int-filter-006 — query overlaps the section title (recommendation: keep, avoid in v1)

- `int-filter-006` "AskQu 的核心亮点有哪些？" ≈ the section title "核心亮点" turned directly into a question — the weakest case in the whole set; acceptable for the filter bucket (which tests metadata filtering, not lexical challenge).
- `int-filter-003` "Dense-score floor 不设时会有什么问题？" shares its name with the section title, but it is a concept name introduced by the document — a borderline natural question.
- Recommendation: keep both (not invalid); v1 authoring should avoid "title-as-query", and the filter bucket should keep the gold section's heading out of the query.

## Systemic recommendations (for v1, not touching v0.1)

1. **no_answer rationales need to be case-specific**: all 10 cases share one template sentence ("out-of-scope / unsupported feature"), which does not satisfy §5 "state why there is truly no answer". And among them, 003 (Helm), 004 (Elasticsearch), 010 (Snowflake) are actually **near-domain negatives** (the corpus has K8s/OpenSearch/connector near-neighbor content) — exactly the hard negatives the plan calls for — the notes should state where the nearest neighbor is and why it does not constitute an answer. noanswer-002 (Okta SAML): the corpus explicitly says "Okta OIDC 未实现", which holds under the empty-result criterion (口径) chosen in Phase 0, but it is a typical case where option B (方案 B) would return "not implemented" evidence; recommend keeping it in v1 with this distinction marked.
2. **Single negative failure mode**: 10/10 are "feature does not exist". v1 should add: near-wrong entities (similarly named configs), wrong version numbers, removed features, cross-document misattribution.
3. **multi bucket semantics**: see F2.
4. **ID prefixes**: all 81 case IDs are `int-*` (legacy from the internal era). v0.1 frozen keeps the original IDs to preserve report comparability; new v1 cases should switch to `od-`/`pub-` prefixes.

## Per-bucket review results

| bucket | n | result |
|---|---:|---|
| exact | 15 | 14 pass; F1 (009 anchor) |
| fuzzy | 16 | all pass (natural paraphrases, evidence on point) |
| mixed | 10 | all pass |
| multi | 10 | 7 pass; F2 ×3 (bucket definition) |
| ambiguous | 5 | all pass (multi-gold sets explicit, e.g. 004 spanning 3 files 4 sections) |
| filter | 10 | 8 pass; F3 ×2 (weak queries); metadata and gold all consistent |
| no_answer | 10 | all hold; rationales templated, see recommendation 1 |
| permission | 3 | all pass: the answer exists only in the restricted eval-research.md (verified 281/1005, T2Retrieval, RAGBench do not appear in the other 12 docs), MNR = all 20 sections of that doc correct |
| lifecycle | 2 | all pass: the answer content exists only in the deprecated loadtest/README.md (the word `kbload` itself also appears in the active mvp-acceptance.md but without the answer, so returning it is not a leak), MNR = its 2 sections correct |

## Reviewer statement

- Read every query and all gold/MNR section content in full (not sampled).
- Deterministic check script: `eval/open-docs/review.py` (repeatable, read-only).
- Agreement: disagreements with the first annotator are exactly the 6 cases + 4 recommendations above; the other 75 cases are agreed by both sides.
