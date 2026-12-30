**English** | [中文](mvp-acceptance.zh-CN.md)

# AskQu MVP Acceptance Report

Date: 2026-12-30 (v0.6 update)

Basis: `docs/askqu-design.md` v0.6

Conclusion: **The functional loop is closed and usable as an internal pilot; 4 external-material/configuration items and 1 capacity gap remain, so it does not yet meet unconditional sign-off.**

## Verified capabilities

| Capability | Status | Evidence |
|---|---|---|
| GitHub read-only import | Implemented; verified with mock GitHub + the real `danl5/askqu` repo | 2026-12-29: commit 83366ba, include README.md + docs/ imported 5 active docs (files=9), 0 errors; default domain=askqu, tags=askqu/docs; hybrid query top-1 hit the admin guide. Mock integration tests also cover same-commit skip, update reindexing, deletion tombstones, and source ACL |
| KB native documents | Implemented | API create/edit/PATCH optimistic locking/publish; UI create, edit, publish; PostgreSQL integration tests |
| Exact + fuzzy hybrid retrieval | Implemented and verified on real pgvector | lexical + dense + RRF; with real BGE-M3: a query with no lexical overlap scored lexical-only hit=0, hybrid hit=1 top-1 (1024 dims, HNSW) |
| Document-level ACL | Implemented | source ACL ∩ KB policy; restricted overrides defaults; fail-closed; admin superuser; direct read, list, search, and outline all use the same authorization logic |
| Owner governance | Implemented | default owner = creator's team; owner transfer; deprecated/reactivate/superseded lifecycle; auditing |
| User-level authentication | Implemented (pilot) | username/password login: default `admin/admin`, bcrypt hashing, forced password change on first login (weak-password/old-password validation + 403 gate); per-user opaque tokens (hash storage, expiry, revocation); REST/MCP Bearer; 401 verified |
| MCP integration | Implemented | official Go SDK: Streamable HTTP `/mcp`, `kb_search / kb_outline / kb_read / kb_list`; both dev identity and Bearer verified |
| Web UI | Implemented | dual themes, login page, forced password-change page, search, document list/detail, create/edit, publish, visibility, owner/lifecycle; four clickable admin console tabs; Vite build passes, embedded in the Go service |
| Evaluation harness | Implemented, with a pinned baseline | 51-case fixture (16 docs/45 chunks, stable doc UUIDs); after adding the summary channel: hybrid Hit@10=1.0, Recall=1.0, MRR=.984, nDCG=.982, section hit=41/41, leak=0, expected-empty=10/10; lexical-only ablation=Hit .927; see `eval/BASELINE.md` |
| Glean basic fallback | Implemented (mock-verified) | triggered on 0 local results; user email via `X-Glean-ActAs`; results not written to the local index; Glean failure does not affect local search |
| Local embedding | Implemented | `tools/embed_server.py` BAAI/bge-m3; `HTTPEmbedder`; pgvector HNSW read/write verified |
| Switchable embedding provider | Implemented | local BGE-M3 / OpenAI-compatible external API; `cmd/kbreindex` full or single-document rebuild; model-switch procedure verified |
| Summaries and L0 index | Implemented | admin console "Summaries" manual job (PostgreSQL lease/retry/cancel); Qwen3.5-4B Q4_K_M local llama.cpp non-thinking; fills only empty summaries, source/hash recorded, human-edit protection; `document_summary_index` vectors + FTS wired into the RRF `summary` channel |
| Admin loop / lifecycle | Implemented | `/admin` overview/users/groups/sources/summary tabs, `/account`; users/groups/tokens; last-admin 409 protection; native document deletion (imported documents governed by their source); source status/sync-now/rebuild-index |
| Tags and search filters | Implemented | tags from frontmatter → `default_tags`/`path_tag_rules` → built-in path directories + title keywords; editable via UI/API; search narrowing by doc_type/domain/audience/applies_to/tag |

## Verification commands

```bash
go test ./...
go vet ./...
cd web && npm run build
KB_TEST_DATABASE_URL=... KB_TEST_RESET_SCHEMA=1 go test -p 1 ./...
go run ./cmd/kbeval -queries eval/queries.jsonl -user <pilot-user> -k 10
go run ./cmd/kbload -base http://127.0.0.1:8080 -dev-user alice -qps 100 -concurrency 20 -duration 15s
docker compose build && docker compose up -d
```

Most recent run: unit/integration tests, vet, and npm build all pass. Full migrations
(0001/0002/0003) completed on a temporary PostgreSQL 14 + pgvector 0.8.6 instance.

## Capacity conclusions

See `loadtest/README.md` for details. Test corpus: 201 docs / 802 chunks, 20 concurrency, target 100 QPS:

- lexical-only: reached about **98.7 QPS**, p95 35 ms;
- full hybrid: ~12 QPS with CPU serial; ~34 QPS with MPS; MPS + dynamic batching about **53 QPS**, p95 843 ms;
- after adding a bounded query-vector cache, repeated-query combinations on a warm cache reached about **98.0 QPS**, p95 47 ms; cold start / arbitrary new queries remain ~53 QPS (p95 843 ms).
- **Single-machine BGE-M3 currently cannot achieve acceptable latency at 100 QPS for arbitrary new queries.** This needs GPU inference, horizontal scaling of embedding workers, or product acceptance of a lower target for cold queries.

## Not closed / not verified

1. **Real pilot repo**: one live sync against `danl5/askqu` was done (5 docs); acceptance still needed on the plan's compute/storage pilot repo. GitHub App installation auth is not implemented; a direct token is used for now.
2. **Real Glean API**: no instance/token; only a mock contract test was done. Real permission and quota behavior needs administrator cooperation to verify.
3. **Okta OIDC / standard MCP OAuth**: currently dev identity headers + personal access tokens (real user-level). Browser SSO and the OAuth dynamic-client flow are not implemented.
4. **Real user evaluation set / holdout**: we have the synthetic fixture baseline (51 cases), the Qasper public anchor (895 questions), and the AskQu document internal holdout v0.1 (81 questions); a new holdout set (target 200+80) still needs to be annotated from actual pilot documents and real query logs with double review, to verify the existing baseline is not overfitting to fixtures/repository docs. See [eval-plan.md](eval-plan.md).
5. **Capacity**: hybrid 100 QPS for arbitrary queries is not achieved; the warm-query cache can approach 100 QPS (see above).
6. **UI automation**: Vite build and HTTP smoke tests pass; there are no browser-automation scripts for click/visual regression.
7. **Phase 2+ features** are out of scope for this MVP: LLM tag suggestion queue, conflict/misplacement detection (§11.6), review reminders/workbench, etc. remain future work.
8. **Containers**: Docker Compose was actually built/started and verified (postgres+pgvector, embedding, summary-model, and KB API all healthy; host access on 8080; create→publish→hybrid search→summary job passed). The K8s manifests passed strict schema validation but have not been applied to a Kubernetes cluster.

## MVP sign-off conditions

- Provide read-only tokens for 2 pilot GitHub repos and run one real sync + manual spot check;
- beyond the pinned fixture baseline, the Qasper public anchor, and the internal v0.1, add a real pilot-document/user-query holdout with double review;
- clarify the hybrid capacity target: if 100 QPS is a hard requirement, prepare a GPU embedding service or approve multi-replica scaling and retest;
- confirm Okta integration priority (existing personal tokens can support pilot API/MCP calls first).
