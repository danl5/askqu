# HANDOFF — AskQu current state

Last updated: 2026-12-30  
Branch: `main`  
Remote: `https://github.com/danl5/askqu.git`  
Latest pushed eval baseline commit: `44adcf8`
Latest pushed docs commit: `f722770`
Worktree: clean after the handoff-protocol commit on top of `f722770`; always run `git log -5 --oneline` and `git status`.

> **Mandatory handoff rule:** every agent must refresh this file at the end of
> every work item (including docs-only work and blocked attempts), then commit
> it with the work. See the Handoff protocol in [AGENTS.md](AGENTS.md).
> The repository is the source of truth; do not rely on chat memory or local
> caches. Replace stale text instead of only appending.

## Current handoff snapshot

- **Status:** handoff protocol documented in `AGENTS.md` and this file; no
  implementation work on public evaluation v1 has started yet.
- **Current objective:** continue the public test-suite v1 plan in
  [docs/eval-dataset-v1-plan.md](docs/eval-dataset-v1-plan.md), beginning with
  Phase 0 decisions and reclassifying/renaming the public-doc scenario set.
- **Verification for this handoff change:** Markdown link/fence check and
  `git diff --check` only (docs-only change).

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

### Important classification correction

`eval/internal/` is currently named "internal", but its corpus is derived from
AskQu’s own **public** repository Markdown docs (Apache-2.0) and contains no
internal team material. In the v1 plan it should be reclassified as the public
open-docs scenario set and renamed (likely `eval/open-docs/`). Keep existing
reports/links working during the transition; do not silently delete them.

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

### 3. Public-doc scenario set (currently `eval/internal/`)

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
- Results: [`eval/internal/REPORT.md`](eval/internal/REPORT.md).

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

1. **no_answer product behavior**: should the system return empty results, or
   could it return low-relevance results with an explicit "evidence
   insufficient" signal? The v1 plan makes this an explicit `expected.no_answer_mode`.
2. **Public corpus expansion**: choose permissively licensed public technical
   docs beyond AskQu’s own docs; record LICENSE/NOTICE and pinned source version.
3. **Rename strategy**: rename `eval/internal` → `eval/open-docs` directly vs
   retain compatibility links/reports for a transition.
4. **Private suite location**: outside repo (internal storage/internal repo);
   never commit raw internal documents/query logs.

## Next steps (recommended order)

1. Read `docs/eval-dataset-v1-plan.md`; lock Phase 0 decisions (schema, feature
   slices, no_answer semantics, public/private boundary).
2. Reclassify/rename the current public-doc set; run a second annotator review
   of the 81 v0.1 queries; do not silently edit frozen v0.1 reports.
3. Create `public-dev` and document/time-disjoint `public-holdout` splits; target
   public holdout 200 answerable + 80 negative, with slice minimums.
4. Build public feature fixtures: ACL matrix, lifecycle (draft/deprecated/
   superseded/source_deleted), L0 summary/stale, filters, no_answer, multi-doc.
5. Extend eval runner/seeder: doc-level evidence anchors, per-case principal,
   summary_source/stale, multi-group source ACL; separate leak vs no_answer metrics.
6. Re-run baseline + lexical/dense/summary/ACL/lifecycle mutation; update public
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
