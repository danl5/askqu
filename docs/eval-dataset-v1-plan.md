**English** | [中文](eval-dataset-v1-plan.zh-CN.md)

# Public Test Suite and Private Validation Suite: AskQu v1 Evaluation Methodology and Plan

Date: 2026-12-30  
Status: Phase 0 decisions locked (2026-12-30, see §10 Phase 0); Phase 1 in progress  
Related docs: [Evaluation research](eval-research.md), [v0.1 execution plan](eval-plan.md), [Qasper public anchor](../eval/qasper-public/README.md), [open-docs scenario set](../eval/open-docs/README.md)

## 0. Conclusions

AskQu is an open-source project, so the public test suite must satisfy two conditions:

1. **Publicly shareable**: use only publicly licensed corpora, public benchmarks, and project-authored fixtures; contain no internal team materials or real pilot data;
2. **Scientifically acceptable**: isomorphic to AskQu product behavior, covering all core features, with trustworthy annotation, document/time-based splits, reproducibility, and proven discriminative power via mutation testing.

The evaluation is therefore split into two tiers:

| Tier | Data | Public? | Purpose |
|---|---|---|---|
| **Public suite** | Publicly licensed technical documents, public retrieval benchmarks, project-authored feature fixtures | Yes, goes into GitHub | External reproduction, CI, open-source self-validation, feature regression |
| **Private suite** | Real pilot documents, real query logs, real source ACLs/summaries | No, never committed | Internal team confirmation of real business impact |

The former `eval/internal/` was actually generated from AskQu public repository documents (Apache-2.0) and contained no internal team materials; Phase 0 decided and executed a direct rename to the public `eval/open-docs/` (`git mv` + a pointer README left at the old path). Real internal materials will live in a separate private path/private repository using the same schema and runner, but must never be committed to the public repository.

## 1. Public test suite principles

1. **Feature-first**: slice by system capability; do not replace functional coverage with a single aggregate score.
2. **Isomorphic to real behavior**: query + principal + filters → document-level results + section evidence; permissions are evaluated before recall.
3. **Public license compliance**: every corpus has a source, version, and LICENSE/NOTICE; no internal domains, paths, accounts, or team materials.
4. **Gold accuracy first**: evidence must be locatable to a span/anchor in the frozen corpus; double annotation with adjudication; never derive gold labels from system output.
5. **dev / holdout separation**: split by document or time; once frozen, the holdout is not used for tuning.
6. **Random sampling is fine; randomly generated questions are only auxiliary**: sampling public/distractor documents with a fixed seed is allowed; random/LLM-generated queries must be human-reviewed one by one and labeled with their origin, and cannot automatically become gold.
7. **Validate the test suite itself**: mutation testing + negative controls + confidence intervals; if a metric does not drop when a feature is disabled, the suite does not cover it.

## 2. Composition of the public test suite

```text
eval/
  queries.1.0.jsonl / fixtures/corpus.1.0.json   # public smoke (51 cases)
  open-docs/                                      # renamed and landed; v1 goal: second review + expansion
  feature-slices/                                 # v1 goal: public fixtures for ACL/lifecycle/summary/filter/no-answer
  qasper-public/                                  # existing: external evidence retrieval anchor
  tools/                                          # metrics and statistics tools
```

### 2.1 Existing reusable assets

| Asset | Current state | v1 handling |
|---|---|---|
| 51-case synthetic | 16 docs / 45 chunks / 51 cases, PR smoke | Keep as L1; does not carry quality acceptance |
| Qasper public anchor | 281 papers → 4,352 sections / 895 gated questions | Keep as external evidence retrieval anchor; known-paper context, not cross-document source selection |
| Current `eval/open-docs` (formerly `eval/internal`, renamed) | AskQu public repo 13 docs → 200 sections / 81 cases | Full second review; expand sources in a mixed direction (cloud-native + databases), then build dev/holdout split |
| Real pilot materials | Internal team documents and query logs | Private suite only; never enter the public repository |

### 2.2 Feature slices

| Slice | Public data source | Behavior that must be covered | Primary metrics |
|---|---|---|---|
| Core evidence retrieval | open-docs / public docs | Correct document and section, grouped by document | Hit@K, Recall@K, MRR, nDCG, top-1 |
| exact / identifiers | Error codes, config names, paths, commands in public docs | Lexical exact match | exact Recall / MRR |
| Paraphrase / cross-lingual | Paraphrases of public docs, Chinese/English/mixed | Semantic recall | fuzzy Recall / MRR |
| mixed | Precise identifiers + natural language | Dual-channel cooperation | Hit and ranking |
| Multi-document / ambiguous | Multiple perspectives, multiple legitimate answers in public docs | Evidence coverage, multiple gold labels | Evidence Recall; no incorrect merging of perspectives |
| filter / scope | Public document metadata | doc_type/domain/tag/audience/applies_to | Filter compliance 100% + hits |
| Document aggregation / anchor | Multiple sections of one document | Multi-section aggregation per document, stable anchor/snippet | section evidence recall |
| L0 summary | Public docs + public summary fixtures | summary-only recall, no stale misuse, human summary protection | SummaryHit / stale behavior |
| no_answer / insufficient evidence | Near-domain negatives in a public corpus | No forced answer without evidence / explicit insufficient-evidence signal | false positive, insufficient-evidence recognition |
| ACL | Public synthetic roles/groups/restricted docs | source ACL ∩ KB policy, fail-closed | forbidden leak = **0** hard gate |
| lifecycle | Public fixtures: draft/deprecated/superseded/source_deleted | Forbidden states not returned by default | forbidden return = **0** hard gate |
| External anchor | Qasper; optional public cross-document retrieval sets (e.g. BEIR/SciFact subsets where licensing allows) | External validity | external Recall / nDCG |

## 3. Corpus sources and licensing

### 3.1 Public suite

Allowed:

- AskQu repository public documents (Apache-2.0);
- Other publicly licensed technical documents whose licenses permit redistribution (record LICENSE/NOTICE, commit/date per source);
- Qasper validation (CC BY 4.0, pinned with SHA-256 recorded);
- Project-authored public feature fixtures (Apache-2.0; for slices such as ACL/lifecycle/summary/filter that rarely occur naturally in real public documents).

Forbidden:

- Internal team documents, internal paths/domains, internal accounts, real user query logs;
- Any real secret/token;
- License-incompatible data;
- Copying OpenViking benchmark code (AGPL-3.0) into this Apache-2.0 repository.

Pre-release checks: account/domain/private-path scan, complete LICENSE/NOTICE, pinned corpus snapshot hash.

### 3.2 Private suite

- Real pilot documents, real query logs, real source ACLs/summaries.
- Stored in an internal restricted location; not distributed through the public repo.
- Same `kbeval` schema and metric definitions; produces internal aggregate reports only.
- No query/gold in the public suite copies internal material; avoid memorization or semantic leakage.

## 4. Query sources and random/synthesis policy

Priority:

1. Real queries (search logs, MCP calls, tickets/interviews) — primarily for the private suite;
2. Author-constructed questions over public documents, independently human-verified;
3. LLM-drafted candidate questions — drafts only; must be human-verified and labeled `llm_draft_reviewed`; cannot enter gold automatically.

Distinguish three kinds of "random":

- **Random sampling of public/distractor documents**: allowed and recommended; fixed seed, stratified by source/length/domain;
- **Randomly generated queries**: not used as primary data; they tend to copy keywords and have unrealistic distributions;
- **Random per-query splitting**: forbidden; must split by document or time, so the same document never lands in both dev and holdout.

Query stratification dimensions: source type, domain, language, length, exact vs paraphrase, single/multi-document, unique/multiple answers, answerable/no_answer, filter usage, summary dependence, role/permission, lifecycle. Each stratum has a minimum sample size; shortfalls are filled by authoring, not by random padding.

## 5. Data structure and annotation guidelines

Recommended case schema (final implementation may map to and extend the existing `eval.Case`):

```json
{
  "id": "public-v1-0001",
  "split": "dev | holdout",
  "query": "用户真实或公开构造的问法",
  "query_origin": "public_authored | llm_draft_reviewed | public_log",
  "principal": {"user": "alice", "groups": ["all-employees"]},
  "filters": {"doc_type": "howto", "domain": "guides", "tag": "user"},
  "slices": ["mixed", "filter", "acl"],
  "corpus_snapshot": "public-v1-2026-xx-xx",
  "gold": [
    {"doc_key": "docs/USER_GUIDE.md", "required_evidence": ["anchor-or-span"], "required": true}
  ],
  "acceptable_docs": [],
  "must_not_return": [],
  "expected": {"answerable": true, "no_answer_mode": "empty | insufficient_signal"},
  "annotation": {"author": "A", "reviewers": ["B"], "adjudicated": true, "guideline_version": "1.0"},
  "notes": "证据充分性说明 / 负例理由"
}
```

Hard annotation rules:

- Annotate against the frozen corpus first, then run the system; **never determine gold labels from retrieval results**;
- answerable cases must provide usable evidence section/anchor/span;
- keep `required` and `acceptable_docs` separate;
- ambiguous cases allow multiple legitimate answers, but the set must be explicit;
- no_answer cases must state why there is genuinely no answer;
- ACL/lifecycle cases must specify `must_not_return`;
- two independent annotators + a third adjudicator; record agreement and disputes;
- automated validation: gold evidence must exist in the frozen corpus; queries must not copy titles/answer sentences verbatim; no duplicate questions.

## 6. Expected behavior and metrics

### 6.1 Normal retrieval

- Document-level `Hit@K`, `Recall@K`, `MRR@10`, `nDCG@10`;
- top-1 hit rate (critical for user experience);
- section evidence `EvidenceRecall@K` (coverage proportion of required evidence);
- for multi-gold cases, report required coverage separately from optional acceptable;
- report every case by bucket/slice, not just averages.

### 6.2 ACL / lifecycle

- `forbidden_leaks == 0` is a hard gate; any occurrence exits non-zero;
- no leaking of restricted documents' titles/summaries/sections (not just doc ids);
- lifecycle: default retrieval does not return draft/deprecated/superseded/source_deleted;
- counted separately from no_answer "empty/low-relevance returns"; never merged into one ratio.

### 6.3 no_answer / insufficient evidence

The product must first decide the expected behavior:

- Option A: return empty results when evidence is insufficient;
- Option B: return low-relevance results but explicitly mark them "insufficient evidence / unanswerable".

The test suite records `expected.no_answer_mode` per the chosen behavior, and measures no-answer accuracy / false recall accordingly. Do not treat "returned other public documents" as an ACL leak.

### 6.4 L0 summary

- summary-only queries: the answer exists only in the summary; chunk body does not contain it;
- summary_source by origin (existing/frontmatter/human/llm);
- stale summaries must not masquerade as current facts;
- human summaries must not be overwritten by default jobs.

## 7. Scientific validation of the test suite itself

1. **Mutation testing**: disable dense, disable lexical, disable summary, remove ACL, remove lifecycle, corrupt chunks, random ranking; the corresponding slices should change significantly.
2. **Negative controls**: metrics with random labels/random ranking should approach chance; no saturation at 1.0 across all buckets.
3. **Annotation quality**: double annotation, adjudication, automated evidence-span validation, sampled human audits.
4. **Statistics**: at least 200 answerable + 80 negative total; aim for 20–30 per bucket; Wilson CI + document/source-clustered bootstrap + paired comparisons; pre-register primary metrics and thresholds.
5. **Freezing and leak prevention**: dev/holdout do not overlap by document or time; holdout is not used for tuning; pin by commit/hash; published reports must not cherry-pick away failing cases.
6. **Not the primary judge**: LLM judge / answer accuracy is only a later L4 auxiliary metric, not a primary retrieval metric.

## 8. Version targets for the public and private suites

| Suite | Initial target | Notes |
|---|---|---|
| Public smoke | 51 cases | Kept for fast PR regression |
| Public open-docs holdout | **200 answerable + 80 negative** | Expand after reviewing the existing 81 cases; no document/time overlap with public dev |
| Public dev | 100–150 answerable + 30–50 negative | For tuning lexical/dense floor, RRF, reranker; may share the same large corpus as open-docs but with non-overlapping documents |
| Feature slices | at least 20–30 per slice | ACL/lifecycle/summary/filter/no_answer etc.; fill shortfalls with public authored fixtures |
| Qasper anchor | 895 answerable | Existing; external evidence anchor |
| Private real suite | internal discretion, same order of magnitude | Real pilot documents/logs; not committed, internal reports only |

## 9. Capabilities the evaluator still needs

1. **Document-level fixtures + evidence span/anchor**: the current internal set treats sections as documents; v1 should import real documents and validate document aggregation and chapter anchors.
2. **Per-case principal**: `kbeval` currently fixes `-user` for a whole run; the ACL set needs different users/groups per case, or runs sliced by role.
3. **Seed support**: summary_source/stale, multiple ACL groups, source ACL, draft/superseded/source_deleted lifecycle, space, etc.
4. **Metric breakdowns**: permission/lifecycle leaks separate from no_answer; add evidence recall / top-1.
5. **public/private profiles**: same runner; public data is committed; private data uses paths/environment variables that never enter the repository.
6. Keep gates such as `kbeval -min-hit/-min-recall/-min-no-answer/-fail-on-leak`; CI distinguishes PR smoke from nightly/release full suites.
7. **Summary consumption-side (token-economy) evaluation**: the pilot A/B
   (2026-12-31, private corpus) measured only the summary's retrieval
   channel — zero gate delta at 54 docs. The progressive-disclosure role
   (tokens per answered question, summary-first vs chunk-dump returns) has
   no harness and no data; it needs a consumer-loop metric before any
   claims are made. Background: `blob/2026-12-31-summary-two-roles.md`.

## 10. Execution phases

### Phase 0: Define guidelines and boundaries (first)

- Confirm the product expectation for no_answer (empty results vs insufficient-evidence signal);
- Confirm public/private boundary, licensing policy, schema, and the feature slice list;
- Use this document and `HANDOFF.md` as the handoff baseline;
- Existing v0.1 reports are not modified.

### Phase 1: Consolidate the public open-docs set

- ~~Reclassify/rename `eval/internal/` to public `eval/open-docs/`~~ (done 2026-12-30, preserving historical version/report references);
- Second-annotator review of the existing 81 cases; fix invalid cases;
- Expand the corpus with publicly licensed technical documents (record LICENSE/NOTICE, source commit, size);
- Build the document/time split for public dev and holdout;
- Expand queries toward the 200+80 target; set a minimum per slice.

### Phase 2: Fill in feature fixtures

- ACL: multiple roles/groups/source ACL ∩ KB policy;
- lifecycle: draft/deprecated/superseded/source_deleted;
- L0 summary: summary-only, stale, human summary protection;
- filter: doc_type/domain/tag/audience/applies_to/space;
- no_answer near-domain negatives and multi-doc/ambiguous slices.

### Phase 3: Extend the evaluator

- Document-level evidence span/anchor;
- per-case principal, ACL and lifecycle seed support;
- summary/stale fixture seeding;
- metric breakdowns and CI gates;
- report format including corpus snapshot, annotation agreement, CI, and mutation results.

### Phase 4: Freeze public v1

- Double annotation, adjudication, automated evidence checks;
- Run baseline and lexical-only/dense-only/summary-off/ACL-off/lifecycle-off mutations;
- Produce the public report, LICENSE/NOTICE, and reproduction commands;
- After freezing, the holdout is excluded from further tuning; release by version.

### Phase 5: Private real-data validation

- Build a private set from real pilot documents/queries using the same schema;
- Run only in internal environments; record aggregate conclusions; do not commit raw materials;
- Report separately from the public suite; keep real business data out of the open-source benchmark.

## 11. Public v1 Definition of Done

- [ ] Public corpus has licenses/sources/corpus snapshot hash;
- [ ] Contains no internal team materials; pre-release internal-information scan passes;
- [ ] 200 answerable + 80 negative (or a review-confirmed phase target), each slice at minimum n;
- [ ] At least two independent annotators/reviewers, disagreements adjudicated, agreement recorded;
- [ ] Every answerable case's evidence span automatically verified against the frozen corpus;
- [ ] dev / holdout do not overlap by document or time; holdout not used for tuning;
- [ ] ACL/lifecycle leak gates at 0;
- [ ] Mutation testing proves that lexical/dense/summary/ACL/lifecycle/filter changes produce the expected differences;
- [ ] Report includes per-slice n, metrics, confidence intervals, failure categories, and limitations;
- [ ] Public and private suite paths/processes are separated;
- [ ] Reproduction commands, versions, and docs committed; CI/release gates defined.
