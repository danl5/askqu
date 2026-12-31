**English** | [中文](ADMIN_GUIDE.zh-CN.md)

# AskQu Administrator Guide

This guide is for people who deploy, configure, import into, and maintain AskQu. For everyday usage, see the [user guide](USER_GUIDE.md).

## 1. Quick start (Docker Compose)

```bash
cp .env.example .env       # .env 已被 git 忽略
docker compose up -d --build
docker compose ps           # postgres / embedding healthy，api running
curl http://127.0.0.1:8080/healthz
```

Connections inside Compose:

- KB → `postgres:5432`
- KB → `http://embedding:8090/embed`
- Host machine: `127.0.0.1:8080` (controlled by `KB_HTTP_BIND` / `KB_PORT`)

On first start, the embedding container downloads BGE-M3 (~2.3GB) into the `hf_cache` volume; wait time depends on the network.

![Admin console: opened from the left navigation, with four clickable tabs across the top — Overview / Users / Groups & members / GitHub sources](images/admin-console.png)

## 2. The first administrator and users

On the first start with a fresh database, a default administrator `admin` is created automatically with initial password `admin` and `must_change_password=true`. After signing in with "username and password" on the login page, you must first set a new password of at least 8 characters; until you do, every API except `GET /api/me` and the change-password endpoint returns 403 `password_change_required`. The old password stops working immediately after the change. `Bootstrap` does not reset a password that has already been set.

![Forced password change on first login](images/admin-first-login.png)

In local dev mode (`KB_DEV_AUTH=1`) you can still log in directly with any dev identity, but do not expose it to shared/public networks. If you need an additional administrator or a recovery token, you can still use `/kbadmin` inside the image:

```bash
docker compose exec api /kbadmin \
  -user admin -email admin@example.com -admin -groups compute,storage \
  -token-name bootstrap -token-days 30
```

The raw token appears in the output only once; the database stores only its SHA-256. You can then use the admin Bearer token:

```bash
curl -X POST http://127.0.0.1:8080/api/admin/users \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"id":"alice","email":"alice@example.com","groups":["compute"]}'
curl -X POST http://127.0.0.1:8080/api/admin/users/alice/tokens \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"name":"laptop","expires_in_days":30}'
```

First password login / password change (the browser performs the same flow automatically):

```bash
curl -X POST http://127.0.0.1:8080/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin"}'
curl -X POST http://127.0.0.1:8080/api/auth/change-password \
  -H 'Authorization: Bearer kb_…' -H 'Content-Type: application/json' \
  -d '{"current_password":"admin","new_password":"at-least-eight-chars"}'
```

After an administrator logs into the web UI, "Admin console" (`/admin`) appears in the left navigation. Four clickable tabs sit at the top of the console; `/admin?tab=...` links work directly too:

- "Overview": counts of users, groups, sources, and documents; click a stat card or shortcut to jump to the corresponding tab.
- "Users": list users, create users and set KBGroup / admin flags; issue 30-day tokens for users, shown once.
- "Groups & members": create KBGroups, add/remove members; the last `kb-admins` member cannot be removed via UI/API (409).
- "GitHub sources": view source status/last sync/document counts, edit source configuration, trigger "Sync now" and "Rebuild all indexes".

Any user can open "Account" (`/account`) from the left navigation: list their own tokens, create new ones (valid 30 days), and revoke them. `POST /api/tokens`, `GET /api/tokens`, `DELETE /api/tokens/{id}` remain directly callable. KBGroup membership changes affect authorization on the next request. Creating users, issuing tokens, and reading the admin list remain available via the CLI / admin API.

## 3. GitHub import

### Configure sources in the console (recommended)

Admin console → "GitHub sources" → "Add / edit GitHub source":

- Repository URL or `owner/repo`
- branch (blank = default branch)
- space_name, domain
- owner_group, default_group
- reader_group (source ACL; blank = `allow_all`)
- include / exclude path prefixes
- default_tags, path_tag_rules (JSON)

After saving, these non-secret settings are kept in the database `source_connections.config`; clicking "Save and sync" reads the configuration from the DB and syncs immediately. Equivalent API:

```bash
curl -X POST http://127.0.0.1:8080/api/admin/sources/github \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"repo_url":"https://github.com/acme/compute","owner_group":"compute","default_group":"all-employees","include":["docs/","README.md"]}'
```

Credentials for repository access come only from the server-side environment variable `KB_GITHUB_TOKEN` (a read-only token; never stored in the database or shown in the form). Without it, only public repositories are accessible; the admin console's "GitHub sources" tab shows whether the token is configured. Source configuration takes effect without a restart; besides manual "Sync now", the service re-reads the latest source configuration from the database every 30 minutes.

`KB_GITHUB_REPOS_JSON` is only a first-boot bootstrap: it inserts only repos that do not exist yet; later console configuration takes precedence and is not overwritten by the env var.

Set the bootstrap in `.env` (optional):

```dotenv
KB_GITHUB_TOKEN=<只读 Token>
KB_GITHUB_REPOS_JSON='[{"owner":"acme","repo":"compute","owner_group":"compute","space_name":"compute","domain":"compute"}]'
KB_GITHUB_SYNC_INTERVAL=30m
```

Missing KBGroups such as `owner_group` and `default_group` are created automatically on save/sync. When `reader_group` is blank, the repo is treated as readable with `allow_all`; once set, the source ACL is restricted to that group.

A sync reads the default branch's tarball, parses `.md`/`.mdx`, and idempotently upserts by content hash; deleted files become `source_deleted`, and on error the cursor does not advance for that round. Sync runs at startup and on the periodic poll; administrators can view `source_connections.last_synced_at` / latest error status / cursor commit in the "GitHub sources" tab and click "Sync now". For push-triggered sync, set `KB_GITHUB_WEBHOOK_SECRET` and add a GitHub webhook (repo or org) pointing at `POST /api/webhooks/github` with that secret, content type `application/json`, just the push event — matching sources then sync immediately on push (paused sources and untracked branches are skipped).

### Metadata defaults (current implementation)

- `doc_type`: frontmatter `type` if it is a supported type → matching `path_tag_rules.doc_type` → path hints (`adr`/`runbooks`/`faq`/`how-to`/`postmortem`/`reference`/`decisions`) → `note`.
- `domain`: frontmatter `domain` wins; otherwise the repo configuration's `domain`; when the repo configuration leaves it blank, `Normalize` uses the repo name.
- `audience`, `applies_to`: the corresponding frontmatter fields, empty by default.
- `tags`: the frontmatter `tags` array → (the union of repo `default_tags` and matching `path_tag_rules[].tags`) → built-in defaults (meaningful directory segments + title keywords). Empty when no source provides any. Manual edits or `PATCH` set `source=human`; import seeds set `source=import`.
- `title`: frontmatter `title` → body H1 → file name; `summary`: frontmatter `summary`, empty when absent.
- Frontmatter acts as a seed only on **first import**. Later syncs update only title/body/version/source ACL etc.; control-plane-edited metadata, owner, and visibility are not overwritten (title still follows the source).

### Tags

- Tags today are a single flat vocabulary (`namespace=generic`) and do not participate in ACL. `domain`, `audience`, and `applies_to` remain separate metadata and are not tags.
- Defaults come from: frontmatter `tags` → repo-configured `default_tags` + matching `path_tag_rules` → built-in path-directory/title keywords (deterministic). No LLM is called.
- Built-in rule examples: `docs/runbooks/payment-retry.md` gets `doc_type=runbook` and tags including `runbook`, `payment`, `retry`; `docs/adr/0007-storage.md` gets `doc_type=adr` with tags starting with `adr`. Generic directories like `docs/`, `documentation/` produce no tags; generic names like `readme`/`index` are skipped.
- At most 4 title keywords, filtering common English stop words and management-type words (runbook/guide/faq etc.); Chinese titles currently rely mainly on paths and manual editing. `path_tag_rules` is the most deterministic way to adapt: `{"prefix":"docs/adr/","tags":["architecture"],"doc_type":"adr"}`.
- Tags are not concatenated into chunks' retrieval text (measurements show it hurts section hits); they are for display, filtering, and human discovery, and do not replace semantic retrieval.
- Manually editing `tags` still replaces the document's entire existing tag list; by default tags are seeded only on first import, and later syncs do not overwrite manual values.
- Users can enter comma-separated tags on the create/edit page, or pass a `tags` array via `PATCH /api/docs/{id}`; on save they are trimmed, lowercased, deduplicated, and replace the document's existing tags. `lock_version` must still be correct.
- The search page can filter by type, `domain`, `tag`; HTTP search supports `doc_type`, `domain`, `audience`, `applies_to`, `tag`. Filters can only narrow the already-authorized candidate set; they do not change ACLs.
- The frontmatter/tags seed is written only on first import; later syncs do not overwrite manual tags. Modified tags show as `#tag` on the document detail page.
- There is currently no tag management page, synonym/merge support, suggestion queue, or namespace management; these are outside the 1.0 trial scope.

Retrieval similarity threshold: `KB_DENSE_MIN_SCORE` defaults to 0.50 (the BGE-M3 calibration value); dense candidates below the threshold are dropped, so no-answer questions do not return arbitrary neighbors. Set it to 0 to disable the threshold for comparison; after changing the embedding model, recalibrate with `eval/BASELINE.md`.

## 4. Embedding: local or external API

### Local BGE-M3 (Compose default)

The `embedding` service uses `BAAI/bge-m3` (1024-dim, normalized). `tools/embed_server.py` can also run standalone:

```bash
python3 tools/embed_server.py --port 8090 --device mps --max-batch 64
```

Compose limits embedding to 4 CPU / 4 threads and `--max-batch 32` by default, leaving CPU for the co-located summary model; running `embed_server.py` directly, as in the example, is not subject to this limit.

### External OpenAI-compatible API

Set `KB_EMBEDDING_MODE=openai`, `KB_EMBEDDING_URL` (base URL or full endpoint), `KB_EMBEDDING_MODEL`, `KB_EMBEDDING_API_KEY`, `KB_EMBEDDING_DIM=1024`. Requests look like the standard `/embeddings` `model/input/dimensions`; set `KB_EMBEDDING_SEND_DIMENSIONS=0` to omit dimensions. The `vector` column is currently fixed at 1024 dimensions, and model output must match.

To switch to an external API under Compose: `docker compose stop embedding`, make sure `.env` is updated, then `docker compose up -d postgres && docker compose up -d --no-deps --build api`. Do not run the full `docker compose up -d`, which would start the local embedding service again.

### Rebuild the index after switching models

Different embedding models cannot share a vector space. After switching provider/model, stop writes and run:

```bash
docker compose exec api /kbreindex
# 或单篇
docker compose exec api /kbreindex -doc <uuid>
```

The command re-chunks and replaces chunks/embeddings (preserving document versions and ACLs). During the switchover, old vectors may temporarily fail to match the new model — run this in a maintenance window and verify retrieval.

## 5. Batch summary generation

A local Docker Compose environment hosts both models by default: `embedding` uses BGE-M3, and `summary-model` uses llama.cpp + Qwen3.5-4B Q4_K_M. The one-shot container `summary-model-download` downloads the Qwen3.5-4B Q4_K_M GGUF (~2.74GB) from Hugging Face into the `summary_models` volume and verifies its sha256; `summary-model` starts only after that succeeds. `kb`'s `KB_SUMMARY_LLM_BASE_URL` defaults to `http://summary-model:8080/v1`. Pure-backend/external deployments that leave `KB_SUMMARY_LLM_BASE_URL` / `KB_SUMMARY_LLM_MODEL` unset keep the worker disabled by default.

For local acceptance of the full dual-model setup, run `bash tools/smoke_models.sh` directly (wait for downloads to finish; it verifies BGE-M3 `/embed` returns 1024 dimensions and that Qwen `/v1/chat/completions` returns a non-empty summary without `reasoning_content`). On first start, inspect:

```bash
docker compose ps              # 等 summary-model healthy；summary-model-download 应 exited 0
docker compose logs -f summary-model
```

Current Compose defaults are tuned for a 10 vCPU / 8GB Docker VM, so the two models do not saturate memory/CPU at the same time:

```text
KB_SUMMARY_CTX_SIZE=8192          KB_SUMMARY_PARALLEL=1
KB_SUMMARY_THREADS=6              KB_SUMMARY_THREADS_BATCH=6
KB_SUMMARY_BATCH_SIZE=1024        KB_SUMMARY_UBATCH_SIZE=256
KB_SUMMARY_CACHE_RAM=256          KB_SUMMARY_CTX_CHECKPOINTS=0
KB_SUMMARY_CPUS=6                 KB_SUMMARY_CONCURRENCY=1
KB_EMBEDDING_THREADS=4            KB_EMBEDDING_CPUS=4
KB_EMBEDDING_MAX_BATCH=32
```

On a larger machine, raise `KB_SUMMARY_CPUS` together with `KB_SUMMARY_THREADS`, and leave 4–6 cores for online embedding/API. Consider `KB_SUMMARY_PARALLEL` and `KB_SUMMARY_CONCURRENCY` together; keep both at 1 locally, so splitting the 8192 ctx across KV slots does not leave a single document's prompt unable to fit. `summary-model` also has webui and thinking disabled, and `--cache-ram 256` caps prompt-cache memory.

Measured on a 16GB M4 machine with a Docker VM of 10 CPU / 7.65GiB available memory: with both models healthy and resident, `docker stats` shows roughly embedding 1.5GiB + summary 3.1GiB (embedding request peak ~2.7GiB; the total stays under 7.65GiB); Qwen cold-loads in ~30s the first time and reloads in ~6s. A real job on a 9.5k-character document like `docs/summary-design.md`: publish indexing ~17s, prefill of a 1746-token prompt 21.98s (79.45 tok/s), generation of 75 tokens 4.07s (17.95 tok/s), total model time 26.04s and job 28.2s, producing a 117-character summary written into the L0 index, with `summary` appearing in search `channels`.

### External OpenAI-compatible summary API

Summaries are not tied to the local Qwen: point the following env group at an admin-approved OpenAI-compatible `/chat/completions` (a cloud model or a company gateway) and restart kb; the summary prompt, queue, and provenance/hash auditing are identical to local mode. `KB_SUMMARY_LLM_BASE_URL` can be a `/v1` base or a full endpoint.

```bash
KB_SUMMARY_LLM_BASE_URL=https://api.example.com/v1
KB_SUMMARY_LLM_MODEL=external-chat-model
KB_SUMMARY_LLM_API_KEY=...
KB_SUMMARY_THINKING_OFF=0   # 外部泛用 API 不接受 Qwen 专有 chat_template_kwargs 时设为 0
```

- Local Qwen mode must keep `KB_SUMMARY_THINKING_OFF=1`; set it to `0` for external models that do not accept Qwen's thinking parameter, otherwise they may return 400 for the unknown field.
- Other general options: `KB_SUMMARY_LLM_API_KEY`, `KB_SUMMARY_CONCURRENCY=1`, `KB_SUMMARY_TIMEOUT`, `KB_SUMMARY_MAX_INPUT_TOKENS`, `KB_SUMMARY_MAX_OUTPUT_TOKENS`. Without a URL/model configured, the worker is disabled — no automatic fallback to external.
- An external API receives document titles and excerpts — that is a data-egress decision; use only admin-approved services. Keys live only in env/Secret; never write them into ConfigMaps, logs, or the database.
- For local serving, start at 16 vCPU / 32GB RAM with embedding and summary isolated and worker concurrency 1–2; for external API models, set `KB_SUMMARY_TIMEOUT` and output caps according to the vendor's context/speed. Admin console → **Summaries** shows the current model name; if it shows "not configured", check whether the env vars are injected into the kb container and restart.
- Embedding and summary can each independently be local or external (for embedding see §4: `KB_EMBEDDING_MODE=openai` + `KB_EMBEDDING_URL/MODEL/API_KEY`; use `http` for local). Within one index, chunks and summaries must use the same embedding model and 1024 dimensions; which model serves summaries does not affect the embedding index.

Admin console → **Summaries** → choose a source scope (optional) / domain (optional) → **Start batch summary generation**. Jobs run asynchronously with auto-refreshing progress; they can be canceled, and failed items retried. By default only documents with `coalesce(btrim(summary),'')=''` and not `source_deleted` are selected. Existing summaries, frontmatter summaries, and stale summaries with `summary_source='llm'` are outside the default scope; the same document cannot be in two queued/running job items at once.

Provenance tracking: LLM results write `summary_source='llm'`, `summary_model`, `summary_generated_at`, `summary_input_hash`, `summary_prompt_version`. After a human edits the summary on the edit page it becomes `human`, and the next default job will not overwrite it. `summary_source='llm'` whose hash no longer matches the current title+content is stale (not missing).

Equivalent API:

```text
GET  /api/admin/summaries
POST /api/admin/summaries/jobs        {"source_id": "<uuid, 可空>", "domain": "可空"}
GET  /api/admin/summaries/jobs/{id}
POST /api/admin/summaries/jobs/{id}/cancel
POST /api/admin/summaries/jobs/{id}/retry-failed
```

`POST /jobs` returns `503 summary_disabled` when no model is configured. The worker uses PostgreSQL `FOR UPDATE SKIP LOCKED`, 5-minute leases, at most 3 attempts with backoff; expired leases are reclaimed on process restart. Summaries get their own document-level `document_summary_index` (BGE-M3 1024-dim vectors + FTS); `summary` appearing in the retrieval response's `channels` means it participated in RRF. See [summary-design.md](summary-design.md) for the design rationale.

## 6. Operations and maintenance

- Logs: `docker compose logs -f api`; health check: `GET /healthz`.
- `docker compose down` keeps `pgdata` / `hf_cache` / `summary_models`; `down -v` wipes the database and both model caches (re-downloading Qwen is ~2.74GB).
- Backup: `docker compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB"' > api-backup.sql` (stop api before restoring; import with `psql`).
- After changing Go code: `docker compose up -d --build api`; after changing the frontend, run `cd web && npm run build` first.
- Document deletion: the owner / owner group / admin of a **KB-native document** can click "Delete" on the body page, permanently deleting the document, versions, chunks, and embeddings; there is no recycle bin. GitHub-imported documents cannot be hard-deleted from KB (a source sync would re-import them) — mark them `deprecated`/`superseded` or delete them in the source repository. The admin page has "Rebuild all indexes"; for a single document use the CLI `/kbreindex -doc <id>`; `POST /api/admin/reindex` and "Sync now" under `/admin` are both available.
- The Chinese lexical channel uses PostgreSQL's `simple` configuration, so tokenization is basic; Chinese query quality currently relies mainly on the dense channel.
- **Search quality**: every search is written to `query_logs` (principal, query text, result ids, latency). The admin console's "质量" tab (`/admin?tab=quality`, backed by `GET /api/admin/quality`) shows the no-result rate over 7/30 days, the top queries of the last 30 days, and recent no-result samples — the primary signal for knowledge-coverage gaps. **Privacy**: query logs contain user ids and raw query text; only admins can read them, and you should define a retention/redaction policy (the design doc suggests 30–90 days) before a broad rollout.
- **Audit export**: `GET /api/admin/audit?format=csv&since=YYYY-MM-DD` (admin-only; JSON without `format=csv`, default window 30 days, capped at 10k rows) exports the audit trail — ownership transfers, lifecycle changes, review scheduling, access grants, feedback resolution. The "质量" tab has an "导出审计 CSV" button.
- Okta OIDC, 100 QPS on arbitrary queries, and HA/K8s cluster acceptance are currently unsupported; they are outside the personal-project trial scope of the first 1.0 release.
