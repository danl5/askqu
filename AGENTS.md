# AGENTS.md — AskQu project guide

Read this file before changing AskQu. Then read:

1. [HANDOFF.md](HANDOFF.md) — current session state, latest decisions, next steps
2. [docs/askqu-design.md](docs/askqu-design.md) — overall design
3. [docs/eval-dataset-v1-plan.md](docs/eval-dataset-v1-plan.md) — public/private evaluation methodology

## Hard constraints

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
