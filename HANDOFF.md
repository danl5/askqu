# HANDOFF — AskQu current state

Last updated: 2026-12-30 (v1 query authoring complete: 381 cases, validator green)  
Branch: `main`  
Remote: `https://github.com/danl5/askqu.git`  
Worktree: clean; always run `git log -5 --oneline` and `git status`.

> **Mandatory handoff rule:** every agent must refresh this file at the end of
> every work item (including docs-only work and blocked attempts), then commit
> it with the work. See the Handoff protocol in [AGENTS.md](AGENTS.md).
> The repository is the source of truth; do not rely on chat memory or local
> caches. Replace stale text instead of only appending.

## Current handoff snapshot

- **Status:** Phase 0 decisions locked (in `docs/eval-dataset-v1-plan.md` §10);
  `eval/internal/` → `eval/open-docs/` rename done; second-annotator review of
  the 81 v0.1 queries done; Phase 1 corpus expansion + v1 dev/holdout
  document-disjoint split done. Next: v1 query authoring to 200 answerable +
  80 negative.
- **Phase 0 decisions (2026-12-30, by user):**
  1. no_answer 口径 = 方案 A 空结果（`expected.no_answer_mode: "empty"`）；
  2. 改名 = 直接 `git mv`，旧路径留指向 README，v0.1 报告/fixture 内容不改；
  3. 公开语料扩源 = 混合方向（K8s CC BY 4.0 + Prometheus/Helm Apache-2.0 + PostgreSQL docs），按领域分层，逐个记录 LICENSE/NOTICE + 固定 commit；
  4. 私有套件位置 = 暂缓，Phase 5 前再定。
- **Done this session:** (a) Phase 0 recorded + rename executed with reference
  sweep; (b) second-annotator review of all 81 v0.1 queries (full pass, not
  sampled): deterministic checks (`eval/open-docs/review.py`) + per-case
  judgment against the frozen fixture. Result: 81/81 valid, 75 pass, 6 flagged
  for adjudication (F1 exact-009 anchor, F2 multi-bucket semantics ×3, F3 weak
  filter queries ×2) + 4 systemic v1 recommendations. Report:
  [`eval/open-docs/REVIEW-v0.1.md`](eval/open-docs/REVIEW-v0.1.md).
  Frozen v0.1 files untouched.
- **Done this session (Phase 1 corpus):** (a) split design locked by user —
  **Design A**: holdout = 13 repo docs (incl. the 81 v0.1 cases) + 20 source
  docs, dev = 19 source docs; v0.1 was peeked at aggregate once, never tuned
  on; v1 freezes the holdout from here. (b) `eval/open-docs/sources/`: 39
  pinned public docs — kubernetes/website @1269222d (15, CC BY 4.0),
  prometheus/docs @2397028e + prometheus/prometheus @6aea7b8f (10, Apache-2.0),
  helm/helm-www @25911ba8 (6, Apache-2.0), postgresql.org/docs/18 HTML→GFM via
  pandoc (8, PostgreSQL License). Provenance: `sources/SOURCES.md` +
  `sources/SHA256SUMS` (regenerate with `sources/sources_manifest.py`);
  reproduce with `sources/fetch.sh`. (c) `eval/open-docs/prepare_v1.py` builds
  `v1/`: **856 section docs / 52 files** (holdout 519 sections/33 files, dev
  337/19); repo docs copied **verbatim from the frozen v0.1 fixture** (live
  repo files drifted since the freeze — 3 sections — so v0.1 identity is by
  construction, not re-parse); split per source = alternating sorted filenames
  (deterministic); Hugo frontmatter/shortcode cleaning (glossary tooltips keep
  their `text=` word).
- **Done this session (v1 holdout authoring):** `v1/AUTHORING.md` (authoring
  contract locking REVIEW-v0.1 F1–F3), `v1/migrate_v01.py` (81 v0.1 cases →
  `queries.d/v01-migrated.jsonl`, holdout, `public_authored`), `v1/validate.py`
  (merge `queries.d/*.jsonl` → `queries.jsonl` + hard checks + soft target
  report). New holdout cases authored per source file: kubernetes 56 (all 8
  files), prometheus 32 (all 5 files), helm 16 (all 3 files), postgresql 15
  (all 4 files), no_answer 50 (10 per failure mode, each with nearest-neighbor
  rationale + `must_not_return_keys` where a confusable doc exists).
  **Holdout now: 185 answerable (66 migrated + 119 new) + 65 negative (15
  migrated + 50 new) = 250 cases, validator 0 errors.**
- **Validator semantics fixed this session (documented in AUTHORING.md):**
  (a) split self-leak is **directional** — only dev→holdout references error
  (tuning on dev must not optimize for holdout content); holdout→dev is
  harmless since the retriever searches the whole corpus at eval time;
  (b) ID slug for `no_answer` is `noanswer` (`od-h-noanswer-NNN`).
- **Authoring gotchas (learned the hard way):** evidence strings must be
  single-line verbatim substrings of the **fixture** content (line-wrap breaks
  fail validation); PG section keys contain NBSP — always resolve keys from
  `v1/sections.jsonl` programmatically; never author evidence from memory of
  the upstream docs, read the pinned source file first.
- **Done this session, part 2 (v1 dev authoring):** dev split complete —
  kubernetes 52 (7 files), prometheus 19 (5 files), helm 11 (3 files),
  postgresql 14 (4 files), no_answer 30 (6 per failure mode, MNR keys restricted
  to dev docs per the directional leak rule). **v1 dataset final: 381 cases =
  holdout 250 (185 answerable + 65 negative) + dev 131 (101 answerable + 30
  negative); `validate.py` 0 errors; dev soft targets OK, holdout at 185/200
  and 65/80 (soft targets from plan §8 — deliberate stop, all 20 holdout source
  files covered; top up later only if slice review demands it).**
- **Known corpus quirk (defer fix):** `prepare_v1.py` parses `#` comments
  inside fenced code blocks as headings in `kubectl-quick-reference.md`, so
  that file's section keys are comment-derived (e.g. `#List pods Sorted by
  Restart Count`) and its real `##` sections are absent as keys. Deterministic
  and identical across splits, so the eval still functions; fixing the parser
  changes section keys corpus-wide and would require re-freezing all gold keys
  — only do it in a v2 dataset build.
- **Current objective:** Phase 1 query authoring **done**. Next: Phase 2
  feature fixtures (ACL matrix, lifecycle draft/deprecated/superseded, L0
  summary/stale, filters) per plan §5; then eval runner extension (doc-level
  evidence anchors, per-case principal, leak vs no_answer metrics) and the v1
  baseline run.
- **Verification this session:** v1 build checks — repo-doc keys/fields
  byte-identical to frozen v0.1 (200/200, zero diffs); all 55 v0.1 gold keys
  resolve in v1; no duplicate section keys (deterministic ` (n)` suffix for
  repeated headings); no residual `{{<` shortcodes; per-source split counts
  printed. Query authoring: `cd eval/open-docs/v1 && python3 validate.py` →
  0 errors after every batch (soft target WARNs expected until dev authored).
  Docs/data-only changes; no code touched, no tests run.

## What AskQu is

AskQu（问渠）is a self-hosted team knowledge base with:

- Go REST API + MCP server (`kb_search` / `kb_outline` / `kb_read` / `kb_list`)
- PostgreSQL + pgvector; lexical exact matching + BGE-M3 local/external embedding
- independent document-level L0 summary index (Qwen3.5-4B local or OpenAI-compatible external API)
- source ACL ∩ KB policy authorization before retrieval; lifecycle/status filters
- GitHub/Confluence connectors + KB-native docs; React/Vite web UI
- Docker Compose and Kubernetes manifests

Read first:

1. [AGENTS.md](AGENTS.md)
2. [docs/askqu-design.md](docs/askqu-design.md)
3. [docs/mvp-acceptance.md](docs/mvp-acceptance.md)
4. [docs/eval-dataset-v1-plan.md](docs/eval-dataset-v1-plan.md)

## Current priority: public evaluation suite v1

The user clarified the project is open-source and the **public test set cannot
use internal team/pilot materials** (for example internal compute/storage docs).
Real internal data may be run privately, but must never be committed/shared.

Therefore there are now two layers:

- **Public suite** (in this repo): public-licensed docs/benchmarks + project-authored fixtures.
- **Private suite** (not in this repo): real pilot docs/query logs/ACLs/summaries; internal results only.

The revised methodology and staged plan are in
[**docs/eval-dataset-v1-plan.md**](docs/eval-dataset-v1-plan.md). The older
[`docs/eval-plan.md`](docs/eval-plan.md) records the already-executed v0.1 work;
do not confuse it with the new public/private v1 plan.

### Classification correction — done

`eval/internal/` was renamed to `eval/open-docs/` on 2026-12-30 (direct
`git mv`, redirect README at the old path). Its corpus is derived from AskQu’s
own **public** repository Markdown docs (Apache-2.0) and contains no internal
team material. Historical reports/fixtures moved with it; their contents are
unchanged and remain valid via git history.

## Evaluation assets currently in the repo

### 1. L1 synthetic smoke — `eval/queries.1.0.jsonl`

- 16 docs / 45 chunks / 51 queries (41 answerable + 10 expected-empty).
- Committed baseline: `eval/baseline-report.json`, `eval/BASELINE.md`.
- Purpose: PR-level deterministic regression smoke; not proof of real quality.
- Baseline saturation: Hit@10=1.0 / Recall=1.0.

### 2. Qasper public anchor — `eval/qasper-public/`

- Source: QASPER v0.3 validation, 281 papers / 1,005 questions, **CC BY 4.0**.
- Pinned `validation.parquet` (SHA-256 checked in `prepare.py`), 4,352 section docs.
- 895 answerable gate questions; 32 multi-gold excluded; 60 all-unanswerable kept outside the retrieval gate.
- Query includes paper title: measures **evidence retrieval with known paper context**, not cross-paper document selection or ACL.
- `fixture.json` is generated deterministically into `.cache/`, not committed.
- Commands and results: [`eval/qasper-public/README.md`](eval/qasper-public/README.md) / [`REPORT.md`](eval/qasper-public/REPORT.md).
- Hybrid baseline: Hit@10 0.809, Recall@10 0.742, MRR 0.363, nDCG@10 0.438; lexical-only Recall 0.472; dense-only Recall 0.851.

### 3. Public-doc scenario set — `eval/open-docs/` (renamed from `eval/internal/`)

- 13 AskQu public docs → 200 section docs, 81 queries:
  - answerable 66: exact 15, fuzzy 16, mixed 10, multi 10, ambiguous 5, filter 10
  - negative 15: no_answer 10, permission 3, lifecycle 2
- Frozen snapshot: `fixture.json`, `sections.jsonl`, `queries.jsonl`, `manifest.json`.
- `docs/eval-research.md` sections are `restricted` (synthetic ACL test);
  `loadtest/README.md` sections are `deprecated`.
- Current baseline: Hit@10 0.955, Recall@10 0.903, MRR 0.699, nDCG@10 0.728, leak 0.
- Main quality gap: **negative/no-answer behavior** — no_answer 0/10 empty; overall negative empty only 1/15, because common lexical tokens (e.g. `AskQu`) keep returning related public docs. Do not tune thresholds on this frozen set; build a separate dev split.
- ACL mutation (alice joined `security-secret`) produced 3 leaks and gate exit 1; lifecycle mutation (deprecated activated) produced 2 leaks and gate exit 1.
- v0.1 is single-annotator and was reviewed during construction; treat as frozen regression, not an untouched final acceptance set.
- **Snapshot freshness**: the committed fixture is a frozen snapshot based on the 13 source docs as of commit `44adcf8`. Later doc edits (including this handoff/methodology update) may make `prepare.py` output differ; that does not make the committed v0.1 fixture invalid. Only regenerate in a new dataset version, then re-seed and re-run reports.
- Results: [`eval/open-docs/REPORT.md`](eval/open-docs/REPORT.md).
- **v1 corpus built 2026-12-30**: `eval/open-docs/v1/` (856 section docs / 52
  files; holdout 33 files = 13 repo + 20 source, dev 19 source files) from
  `prepare_v1.py` over `sources/` (39 pinned public docs; see `sources/SOURCES.md`).

## Eval tooling available

- `cmd/kbevalseed`: deterministic doc UUIDs; supports `-workers N` (default 1) for parallel indexing; disposable DB name must contain `eval`.
- `cmd/kbeval`: per-GET/Load eval; flags include `-k`, `-manifest`, `-min-hit`, `-min-recall`, `-min-no-answer`, `-fail-on-leak`, `-rerank-url`.
- `eval/tools/report_stats.py`: Wilson CI, cluster bootstrap by Qasper paper / source file / first gold doc, paired cluster bootstrap comparison.
- Python evals need `pyarrow` (added to `tools/requirements.txt`; local packages under `.cache/py`).
- Qasper generator: `PYTHONPATH=$PWD/.cache/py python3 eval/qasper-public/prepare.py`.

### Local eval environment used

- Host Postgres data dir: `.tmp/pg`, port `55432`; disposable DBs `kb_qasper_eval`, `kb_internal_eval` were used.
- Host embedding server (typically stopped after runs):

```bash
HF_HOME=$PWD/.cache/hf HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1 \
PYTHONPATH=$PWD/.cache/py \
python3 tools/embed_server.py --port 18095 --device mps --max-batch 64
```

- Compose postgres is separate (5432/55432 difference); see `eval/README.md`.
- Do not depend on these ephemeral caches being present in another environment;
  use repo docs/commands to recreate.

## Open questions / decisions needed before implementation

Phase 0 items 1–4 are **decided** (see snapshot above). Remaining open:

1. **Private suite location**: deferred to before Phase 5 (candidate: separate
   private repo, same schema/runner); never commit raw internal documents/query logs.
2. **Second annotator**: who reviews the 81 v0.1 queries (human vs agent pass +
   human adjudication of flagged cases).

## Next steps (recommended order)

1. ~~Lock Phase 0 decisions~~ / ~~rename `eval/internal` → `eval/open-docs`~~ (done 2026-12-30).
2. ~~Run a second annotator review of the 81 v0.1 queries~~ (done 2026-12-30,
   `eval/open-docs/REVIEW-v0.1.md`; F1–F3 adjudication pending with user).
3. ~~Expand public corpus per the mixed direction~~ (done 2026-12-30,
   `eval/open-docs/sources/` + `SOURCES.md`/`SHA256SUMS`).
4. ~~Create document-disjoint dev/holdout split~~ (done 2026-12-30,
   `eval/open-docs/v1/`); ~~author v1 queries~~ (done 2026-12-30: 381 cases —
   holdout 250 + dev 131, `validate.py` 0 errors); **next: Phase 2 feature
   fixtures** (ACL/lifecycle/L0-summary/filter fixtures), then eval runner
   extension and v1 baseline run.
5. Build public feature fixtures: ACL matrix, lifecycle (draft/deprecated/
   superseded/source_deleted), L0 summary/stale, filters, no_answer, multi-doc.
6. Extend eval runner/seeder: doc-level evidence anchors, per-case principal,
   summary_source/stale, multi-group source ACL; separate leak vs no_answer metrics.
7. Re-run baseline + lexical/dense/summary/ACL/lifecycle mutation; update public
   reports; freeze v1. Keep real pilot validation in a private suite.

## Working conventions for the next agent

- Preserve public/private boundary; scan for internal names/domains/paths before commit.
- Check `git status`; do not overwrite unrelated user/agent changes.
- Run `go test ./...` (and e.g. `go vet ./...`) after code changes.
- Commit/push in small scoped changes; git push requires credentials in
  `.local/github_token` (present locally, not committed). Never print token; never force-push.
- When handing off again, update this `HANDOFF.md` with: latest commit, current
  status, decisions made, open questions, exact next step, and any env caveats.

## Handoff update checklist (fill in every time)

- [ ] Last updated date; latest commit; branch/worktree state
- [ ] Current objective and status: `done` / `in progress` / `blocked`
- [ ] Work completed and key results/decisions
- [ ] Verification actually run (tests/commands + result)
- [ ] Exact next steps / open questions / blockers
- [ ] Environment or credential caveats (no secret values)
