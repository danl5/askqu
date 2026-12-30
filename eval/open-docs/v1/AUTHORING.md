**English** | [中文](AUTHORING.zh-CN.md)

# v1 query authoring contract

Methodology rules for the v1 open-docs dataset. These lock the REVIEW-v0.1
adjudications (F1–F3) and the plan's annotation hard rules
(docs/eval-dataset-v1-plan.md §5). `validate.py` enforces what is mechanical;
the rest is on the author and the human reviewer.

## First principles

1. **Gold comes from reading the corpus, never from retrieval output.**
2. **One case tests one failure mode**; slices isolate, mutation tests trigger.
3. **Negatives test discrimination**, not recall: every no_answer case states
   *why* the corpus cannot answer it (and where the nearest neighbor is, for
   near-domain cases).
4. **Evidence is mechanically verifiable**: exact/mixed gold carries an
   `evidence` string that appears verbatim in the section (F1).
5. **No split self-leak (directional)**: a **dev** case may never reference a
   holdout doc (gold or `must_not_return_keys`) — tuning on dev would then
   optimize for holdout content. A holdout case referencing a dev doc is
   harmless: dev never sees holdout cases, and the retriever searches the
   whole corpus at eval time.
6. **Honest provenance**: agent-drafted cases are `llm_draft` until a human
   reviews them (`llm_draft_reviewed`); only then are they acceptance evidence.

## Schema (per JSONL line)

```json
{
  "id": "od-h-exact-001",
  "split": "holdout | dev | feature",
  "query": "natural user question",
  "query_origin": "public_authored | llm_draft | llm_draft_reviewed",
  "bucket": "exact | fuzzy | mixed | multi | ambiguous | filter | no_answer | permission | lifecycle | summary | stale | filter_exclude",
  "slices": ["kubernetes", "cross-file"],
  "gold": [{"doc_key": "sources/kubernetes/pods.md#Overview", "evidence": "smallest deployable units"}],
  "must_not_return_keys": ["docs/eval-research.md#0. 结论"],
  "doc_type": "howto", "domain": "kubernetes", "tag": "probes",
  "audience": "operators", "applies_to": "v2",
  "principal": {"user": "eng-eval"},
  "expect_channels": ["summary"],
  "expected": {"answerable": true, "no_answer_mode": "empty"},
  "failure_mode": "near_wrong_entity",
  "notes": "why this case exists; negative rationale"
}
```

- `gold[].evidence`: required for `exact`/`mixed` on new (`od-*`) cases;
  optional elsewhere. Migrated `int-*` cases are grandfathered (F1 noted).
- `doc_type`/`domain`/`tag`/`audience`/`applies_to`: filter fields, required
  for `filter`/`filter_exclude` buckets (at least one).
- `principal`: per-case user (feature split); absent → runner default `-user`.
- `expect_channels`: retrieval channels that must fire (e.g. `summary`).
- `must_not_return_keys`: required for deny-shaped negative buckets.
- `expected.answerable`: false for negative buckets; `permission`/`lifecycle`/
  `stale` mix controls (true) and deny cases (false) and must declare it.
- `failure_mode`: required for `no_answer`; one of
  `near_wrong_entity` (similar name, different thing),
  `wrong_version` (feature exists but not the asked version),
  `removed_or_nonexistent_feature`,
  `cross_doc_misattribution` (A's feature asked about B),
  `out_of_scope` (topic absent; still needs the nearest-neighbor note).

## Bucket semantics (locked)

- **exact**: answer is a literal identifier/value present in the section.
- **fuzzy**: paraphrased; low keyword overlap with title *and* body.
- **mixed**: part literal identifier, part conceptual.
- **multi** (F2): requires evidence from **≥2 sections** (same or different
  files). Cross-file cases add the `cross-file` slice.
- **ambiguous**: several legitimate answers; gold set is explicit and complete.
- **filter** (F3): tests metadata filtering; the query must **not** contain
  the gold section's heading text.
- **no_answer**: unanswerable from the whole corpus; `notes` states why and
  names the nearest neighbor content when one exists.
- **permission** / **lifecycle**: answer exists only in restricted / deprecated
  docs. The v0.1 holdout has 3+2 such cases; the full matrix lives in the
  feature split below.
- **summary**: L0 summary slice (answerable). `expect_channels: ["summary"]`
  is required — a hit through the wrong channel proves nothing.
- **stale**: stale-summary behavior. Deny case (`answerable: false` + MNR):
  the stale summary must not retrieve. Control case (`answerable: true` +
  gold): the document itself stays retrievable via its body.
- **filter_exclude**: filter compliance, exclude-direction. Include-direction
  (`filter`) cases cannot catch a silently ignored filter — the gold doc
  matches the query anyway — so every metadata field also gets an
  exclude-direction case (filter removes the matching doc → empty + MNR).

## Feature split (Phase 2, `split: "feature"`)

Behavior fixtures for the hard gates: ACL matrix, lifecycle states, L0
summary, filter compliance. They do not participate in threshold tuning
(their outcomes are decided by authorization/lifecycle code, not score
floors), so they form a third split beside dev/holdout.

- Docs: `v1/feature-docs.json` (hand-authored, project Apache-2.0), merged
  into `fixture.json`/`sections.jsonl` by `prepare_v1.py`. Each doc carries a
  unique invented token so the "would retrieve with the gate disabled"
  mutation property holds by construction.
- Principals: `v1/principals.json` (seeded via `kbevalseed -principals`).
  `alice` is the plain all-employees user; `eng-eval`/`sec-eval`/
  `engsec-eval` map the group matrix; `admin-eval` pins the documented admin
  bypass (everything except source_deleted); `outsider-eval` has no groups.
- Every gate doc pairs **deny cases** (unauthorized principal → empty +
  `must_not_return_keys`) with **positive controls** (authorized principal →
  gold hit). A deny case without a control is vacuous: the doc might simply
  be unretrievable.
- `permission`/`lifecycle`/`stale` buckets mix controls and deny cases;
  `expected.answerable` declares which. Feature gold must reference feature
  docs; feature MNR may name any corpus doc (confusables). dev/holdout cases
  must never reference feature docs (validator enforces).
- Case IDs: `od-f-<bucket>-NNN` (`filter_exclude` → `od-f-filterexclude-NNN`).

## IDs and files

- Migrated v0.1 cases keep `int-*` IDs (report comparability).
- New cases: `od-h-<bucket>-NNN` (holdout), `od-d-<bucket>-NNN` (dev),
  numbered per bucket per split. `<bucket>` is the bucket name with
  underscores stripped (`no_answer` → `od-h-noanswer-NNN`).
- Authoring files live in `v1/queries.d/*.jsonl`; `validate.py` merges them
  into `v1/queries.jsonl` and runs all checks. Never edit `v1/queries.jsonl`
  by hand.

## Targets (plan §8)

| split | answerable | negative |
|---|---|---|
| holdout | 200 (66 migrated + ~134 new) | 80 (15 migrated + 65 new; permission/lifecycle expansion in Phase 2) |
| dev | 100–150 | 30–50 |

Slice minimums: each bucket ≥20 in holdout where the corpus supports it;
domain spread proportional to source files. Validator reports shortfalls.
