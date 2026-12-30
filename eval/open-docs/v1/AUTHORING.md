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
  "split": "holdout | dev",
  "query": "natural user question",
  "query_origin": "public_authored | llm_draft | llm_draft_reviewed",
  "bucket": "exact | fuzzy | mixed | multi | ambiguous | filter | no_answer | permission | lifecycle",
  "slices": ["kubernetes", "cross-file"],
  "gold": [{"doc_key": "sources/kubernetes/pods.md#Overview", "evidence": "smallest deployable units"}],
  "must_not_return_keys": ["docs/eval-research.md#0. 结论"],
  "doc_type": "howto", "domain": "kubernetes", "tags": ["probes"],
  "expected": {"answerable": true, "no_answer_mode": "empty"},
  "failure_mode": "near_wrong_entity",
  "notes": "why this case exists; negative rationale"
}
```

- `gold[].evidence`: required for `exact`/`mixed` on new (`od-*`) cases;
  optional elsewhere. Migrated `int-*` cases are grandfathered (F1 noted).
- `doc_type`/`domain`/`tags`: required and only for `filter` bucket.
- `must_not_return_keys`: required for `permission`/`lifecycle`.
- `expected.answerable`: false for `no_answer`/`permission`/`lifecycle`.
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
  docs; expansion is Phase 2 feature-fixture work (needs new seeded metadata).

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
