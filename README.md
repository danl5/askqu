**English** | [中文](README.zh-CN.md)

![AskQu](docs/images/askqu-logo.svg)

# AskQu

> How does the canal stay so clear? For fresh water flows in from the source.

**AskQu is a self-hosted shared knowledge base for teams and AI agents: trustworthy permissions, traceable sources, exact and semantic retrieval side by side, and a separate document-level summary index.**

It brings GitHub documents and KB-native documents together in one place, with a search UI, an admin console, and MCP tools (`kb_search` / `kb_outline` / `kb_read` / `kb_list`); it is governed by owners, and all access is evaluated server-side against the caller's current identity.

**Why it's built this way: the [AskQu decision journal](https://danl5.github.io/askqu/) — measured essays on the retrieval, evaluation, and abstention decisions behind the design.**

## Highlights

- **Authorization before recall**: `source ACL ∩ KB policy`; `restricted` overrides the default visible groups; every request gets a final authorization check, fail-closed.
- **Hybrid retrieval, two chunk channels + one summary channel**: full-text preserves error codes/paths/symbols, BGE-M3 vectors handle paraphrases and cross-language, RRF fusion, results grouped by document with sections and evidence.
- **Two-layer index, summaries never pollute chunks**: L0 is the document-level summary index (separate vectors + FTS), L2 is the existing chunk index with the original text. Summaries recall candidate documents; section evidence still comes from chunks.
- **Async admin summary jobs**: PostgreSQL queue (`SKIP LOCKED` + leases + retries); by default only fills in empty summaries, never overwrites existing/human/stale ones; records source, model, and input hash.
- **Dual local/external model paths**: by default hosts BGE-M3 (1024-dim) + Qwen3.5-4B Q4_K_M (GGUF, llama.cpp, CPU, non-thinking) locally as two independent services; embedding or summary can each be pointed at an external OpenAI-compatible API instead.
- **Agent-native access**: MCP Streamable HTTP, per-user access tokens, per-call ACL evaluation; search/read return traceable results with anchors and `source`/version.

## Architecture

```text
Browser / Agent ── REST / MCP ──▶ kb (Go API + summary worker)
                                  ├─▶ PostgreSQL + pgvector
                                  │     docs / ACL / chunks / summary index / jobs
                                  ├─▶ embedding:8090  BGE-M3 (1024d)
                                  └─▶ summary-model:8080  Qwen3.5-4B Q4_K_M (llama.cpp /v1)
```

Summary index layering: **L0 document-level summary** (vectors + FTS) → candidate documents → **L2 chunk evidence** (lexical + vector). Full design in [docs/askqu-design.md](docs/askqu-design.md); summary decisions and measured calibration in [docs/summary-design.md](docs/summary-design.md).

## Model choices: local hosting or external API

Both embedding and summary support two providers, chosen independently; local models are the default. Both share a stable provider interface, so business logic is not tied to any model name. The choice is deployment-level configuration, not a per-query, per-user switch.

| Capability | Local hosting (default) | External API |
|---|---|---|
| Embedding | `KB_EMBEDDING_MODE=http`; BGE-M3 (1024-dim) | `KB_EMBEDDING_MODE=openai` + `KB_EMBEDDING_URL` / `MODEL` / `API_KEY`, e.g. `text-embedding-3-small`; must return 1024 dimensions (`KB_EMBEDDING_DIM=1024`; set `KB_EMBEDDING_SEND_DIMENSIONS=0` when the dimensions field is not needed) |
| Summary | Compose default `http://summary-model:8080/v1`, Qwen3.5-4B Q4_K_M + llama.cpp, non-thinking | `KB_SUMMARY_LLM_BASE_URL` / `MODEL` / `API_KEY` pointing at any OpenAI-compatible `/chat/completions`; for generic external services that reject Qwen's `chat_template_kwargs`, set `KB_SUMMARY_THINKING_OFF=0` |

Switching the embedding model or vendor requires a full reindex and threshold recalibration; the summary model is recorded in `summary_model`, and default jobs do not rewrite existing summaries when the model changes. An external API sends document excerpts to the chosen service — it needs admin approval and must comply with data-egress requirements; there is no automatic fallback to external models. Full contract in [design doc §12.3](docs/askqu-design.md) and the [admin guide](docs/ADMIN_GUIDE.md).

## Quick start

Requires Docker Engine + Compose v2. Both models are hosted by default; a Docker VM with at least 10 vCPU / 8GB is recommended (on a stronger machine, raise the parameters per `.env.example`).

```bash
cp .env.example .env          # 本地默认配置；.env 已被 gitignore
docker compose up -d --build
docker compose ps
curl http://127.0.0.1:8080/healthz
bash tools/smoke_models.sh    # 验证 BGE-M3 /embed 与 Qwen /v1/chat/completions
```

Open <http://127.0.0.1:8080> in a browser; the default admin is **`admin` / `admin`**, and the first login forces a password change.

- First start downloads BGE-M3 (~2.3GB) and the Qwen3.5-4B Q4_K_M GGUF (~2.74GB, sha256-verified) into named volumes; `kb` starts only after postgres, embedding, and summary-model are all healthy, which can take several minutes.
- Compose local defaults are tuned for a 10 vCPU / 8GB Docker VM: summary ctx 8192, 1 slot, 6 threads, worker concurrency 1; embedding 4 CPU/4 threads, max batch 32. For production, start at 16 vCPU / 32GiB RAM — **do not take the local 8GB parameters as a capacity commitment**.
- Logs: `docker compose logs -f api`; stop: `docker compose down` (keeps data volumes); wipe data and model caches: `docker compose down -v`.
- Rebuild the API after code changes: `docker compose up -d --build api`; after frontend changes run `cd web && npm run build` first — `web/dist` is embedded into the Go binary.

## Key entry points

| Capability | Entry / notes |
|---|---|
| Search / docs / editing | Home and document pages; `POST /api/search`; filters support `doc_type`, `domain`, `audience`, `applies_to`, `tag` |
| Admin console | `/admin`: users & groups, GitHub sources, batch summary jobs |
| Summaries | `/admin?tab=summaries`: pick a source/domain → start; watch progress, cancel, retry failures; only fills documents where `coalesce(btrim(summary),'')=''` |
| MCP | `http://<kb-host>:8080/mcp`; use `X-KB-Dev-User` in dev mode, a personal access token (Bearer) in production; endpoints: `kb_search`, `kb_outline`, `kb_read`, `kb_list`; the agent usage-policy skill lives at [skills/askqu](skills/askqu/SKILL.md) |
| GitHub import | Configure repos, owner/reader groups, include/exclude, tags at `/admin?tab=sources`; `KB_GITHUB_TOKEN` lives only in server-side env/Secret |
| External fallback | Set `KB_GLEAN_*`: uses the Glean Client API on 0 local results or `glean=1`; results are labeled external and never written to the local index |

## Configuration quick reference

Full variable list and defaults in [.env.example](.env.example); operational procedures in [docs/ADMIN_GUIDE.md](docs/ADMIN_GUIDE.md).

| Variable | Default / meaning |
|---|---|
| `KB_EMBEDDING_MODE` | Compose default `http`; `BAAI/bge-m3`, `KB_EMBEDDING_URL=http://embedding:8090/embed`, 1024-dim |
| `KB_SUMMARY_LLM_BASE_URL` / `KB_SUMMARY_LLM_MODEL` | Compose default `http://summary-model:8080/v1` / `Qwen3.5-4B-Q4_K_M`; a pure-backend deployment leaves them unset, which disables the worker |
| `KB_SUMMARY_CONCURRENCY` / `KB_SUMMARY_TIMEOUT` | Local `1` / `300s`; summary and embedding are resource-limited separately |
| `KB_SUMMARY_CTX_SIZE` / `KB_SUMMARY_THREADS` | Defaults `8192` / `6`; other `SUMMARY_*` parameters in `.env.example` and `compose.yaml` |
| `KB_DENSE_MIN_SCORE` / `KB_LEXICAL_MIN_SCORE` | dense default `0.50`; hybrid is the default (lexical always on, unfloored) — identifier-dense corpora need it; set `KB_LEXICAL_MIN_SCORE>0` to filter lexical by score, `=999999` for dense-only |
| `KB_GITHUB_TOKEN` / `KB_GLEAN_*` | Optional; credentials live only in env/Secret — never in the database or a ConfigMap |
| `KB_SECRET_KEY` | Optional; base64 of 32 bytes (`openssl rand -base64 32`) encrypting per-source credentials (`source_secrets`) for user-managed sources at `/sources`; unset disables the secret API and every source falls back to `KB_GITHUB_TOKEN` |
| `KB_CONFLUENCE_EMAIL` / `KB_CONFLUENCE_API_TOKEN` | Optional global fallback credential for Confluence sources (per-source email + API token is set from `/sources` and stored encrypted) |

- Changing the embedding model/dimension requires a full rebuild: `go run ./cmd/kbreindex` (or `docker compose exec api /kbreindex`), then rerun the baseline and recalibrate thresholds.
- Existing summaries are marked `existing` on migration; human edits are marked `human`; LLM-generated ones are marked `llm` with model / generated_at / input_hash / prompt_version recorded. **stale is not missing — default jobs do not automatically update stale summaries**.

## Deployment

- **Docker Compose**: one-command local startup of PostgreSQL, embedding, summary-model, and the KB API; see above.
- **Kubernetes (standard)**: [deploy/k8s/README.md](deploy/k8s/README.md). Default images are all on Docker Hub:
  `docker.io/askqu/askqu:0.1.0`, `docker.io/askqu/askqu-embed:0.1.0`, `docker.io/askqu/askqu-summary:0.1.0`.
- **Baked weights / air-gapped runtime**: [deploy/k8s/baked/README.md](deploy/k8s/baked/README.md). TEI BGE-M3 and Qwen3.5-4B weights are baked into the images; no HuggingFace or model volumes needed at runtime.

## Documentation map

| Topic | Document |
|---|---|
| Overall design, data model, indexing & retrieval, summary pipeline | [docs/askqu-design.md](docs/askqu-design.md) (see §5.8, §7.9, §8) |
| Summary model, two-layer index, Compose/parameter calibration log | [docs/summary-design.md](docs/summary-design.md) |
| Usage and UI | [docs/USER_GUIDE.md](docs/USER_GUIDE.md) |
| Admin / operations / model configuration | [docs/ADMIN_GUIDE.md](docs/ADMIN_GUIDE.md) |
| Acceptance results and known limits | [docs/mvp-acceptance.md](docs/mvp-acceptance.md) |
| Quality baseline | [eval/BASELINE.md](eval/BASELINE.md) (also `eval/BASELINE.pilot.md`) |
| Retrieval evaluation research and custom test-set plan | [docs/eval-research.md](docs/eval-research.md) |
| Retrieval test-set construction and execution plan | [docs/eval-plan.md](docs/eval-plan.md) |
| Public test set / private validation set methodology and v1 plan | [docs/eval-dataset-v1-plan.md](docs/eval-dataset-v1-plan.md) |
| Qasper public evidence-retrieval anchor | [eval/qasper-public/REPORT.md](eval/qasper-public/REPORT.md) |
| Public-documents holdout v0.1 | [eval/open-docs/REPORT.md](eval/open-docs/REPORT.md) |
| Agent handoff context | [HANDOFF.md](HANDOFF.md) (entry point: [AGENTS.md](AGENTS.md)) |
| Load testing | [loadtest/README.md](loadtest/README.md) |

## Development and verification

```bash
# Go 单元测试
GOCACHE=$PWD/.cache/go-build go test ./...

# PostgreSQL 集成测试（会重置测试库 schema，只能用一次性库）
KB_TEST_DATABASE_URL="postgres://postgres@localhost:5432/kb_test?sslmode=disable" \
KB_TEST_RESET_SCHEMA=1 go test ./...

# 前端
cd web && npm install && npm run build
```

Frozen synthetic baseline (16 docs, 45 chunks, 51 queries): Hit@10=1.0, Recall=1.0, MRR=0.984, nDCG=0.982, section 41/41, leak=0, expected-empty 10/10. `kbevalseed` generates stable UUIDs, so repeated runs produce byte-identical reports. `cmd/kbscore` and `tools/tune_thresholds.py` are used for threshold calibration.

Current limits: Okta OIDC / standard MCP OAuth are not implemented yet (dev identities + per-user tokens are available); 100 QPS on arbitrary new queries needs a GPU or scaled-out embedding workers (the hot path is ~98 QPS with the existing query-vector cache); automatic tagging/conflict detection and automatic updates of stale summaries are out of scope for v1.
