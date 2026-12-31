**English** | [中文](AGENTS.zh-CN.md)

# AGENTS.md — AskQu project guide

Read this file before changing AskQu. Then read:

1. [HANDOFF.md](HANDOFF.md) — current session state, latest decisions, next steps
2. [docs/askqu-design.md](docs/askqu-design.md) — overall design
3. [docs/eval-dataset-v1-plan.md](docs/eval-dataset-v1-plan.md) — public/private evaluation methodology

## Hard constraints

- Documentation is bilingual (user decision 2026-12-30): static docs have an
  English canonical `X.md` and a Chinese `X.zh-CN.md`, mutually linked at the
  top. When you create or edit a static doc, update **both** versions in the
  same commit. Exempt: living docs (`HANDOFF.md`, `PROGRESS.md`) and the
  third-party corpus under `eval/open-docs/sources/` (licensed fixtures).
- Public repository: do **not** commit internal team documents, internal
  domains/URLs, real user query logs, secrets, tokens, or private pilot data.
- Do not reintroduce previously removed internal branding/names or internal
  addresses anywhere in code, docs, or commits.
- Public tests may use only publicly licensed corpora, public benchmarks, and
  project-authored Apache-2.0 fixtures.
- Do not copy OpenViking benchmark code into this Apache-2.0 repository
  (OpenViking is AGPL-3.0). Reuse its public datasets under their own licenses
  only.
- Never tune thresholds/weights on a frozen holdout. Keep dev and holdout
  document/time-disjoint. Do not use retrieval output to define gold labels.
- Do not print or commit the GitHub token. Ask the user if credentials are
  unavailable. Do not force-push.

## Project map

- Go API/MCP: `cmd/`, `internal/`
- Web UI: `web/`
- Evaluation harness and public datasets: `eval/`
- Decision journal (blog-style, one file per decision): `blob/`;
  writing conventions (audience, style, sanitization) live in
  `blob/CONTRIBUTING.md` — read it before adding or editing entries
- Current evaluation method/plan: `docs/eval-dataset-v1-plan.md`
- Background/status: `PROGRESS.md`, `docs/mvp-acceptance.md`
- Deployment: `compose.yaml`, `deploy/`
- Admin guide: `docs/ADMIN_GUIDE.md`; user guide: `docs/USER_GUIDE.md`

## Common checks

```bash
export GOCACHE=$PWD/.cache/go-build GOMODCACHE=$PWD/.cache/go-mod \
  GOPATH=$PWD/.cache/gopath GOSUMDB=off GOTOOLCHAIN=local
go test ./...
```

Evaluation commands and local disposable DB/embedding setup are in
[`eval/README.md`](eval/README.md) and [HANDOFF.md](HANDOFF.md).

When taking over work: check `git status`, read `HANDOFF.md`, keep commits
scoped, run relevant checks, and update `HANDOFF.md` before handoff.

## Handoff protocol (mandatory)

This repository is worked on by different agents in different environments.
The repository (especially `HANDOFF.md`) is the source of truth; do not rely
on chat memory, local caches, or another agent's context.

At the **start** of every task:

1. Run `git status` and `git log -5 --oneline`; note the current branch, latest
   commit, and any uncommitted changes. Never overwrite unrelated changes.
2. Read `AGENTS.md`, `HANDOFF.md`, and the design/plan docs relevant to the task.

At the **end of every work item** — including docs-only work, investigations,
and blocked attempts, not just code changes:

1. Update `HANDOFF.md` before finishing. It must reflect the current reality:
   - Last updated date, latest commit, and worktree state
   - Current task/objective and status (`done` / `in progress` / `blocked`)
   - What was completed, key results, and decisions made
   - Verification actually run (tests/commands and outcome)
   - Exact next steps, open questions, and concrete blockers
   - Environment or credential caveats (never secret values)
2. Keep the handoff concise and current: replace stale items instead of
   endlessly appending. Include file paths/commands a fresh agent needs.
3. Commit the `HANDOFF.md` update together with the work it describes. Do not
   leave uncommitted changes unless the user explicitly requested WIP; if WIP
   is unavoidable, record the uncommitted paths and why in `HANDOFF.md`.
4. If blocked, still record the blocking condition, what was tried, and the
   exact next command/file to inspect.
5. If no code changed, still refresh the handoff status (a stale handoff is a
   bug).
