# HANDOFF — AskQu current state

Last updated: 2026-12-31 (**治理三件套完成**: 待办剩余子队列（读者反馈/重复检测/无主文档）+ 源访问申请流 + 检索质量看板与审计导出；migration 0008，全部测试绿。用户明确跳过 Google Docs OAuth)  
Branch: `main`  
Remote: `https://github.com/danl5/askqu.git`  
Worktree: clean; always run `git log -5 --oneline` and `git status`.

> **Mandatory handoff rule:** every agent must refresh this file at the end of
> every work item (including docs-only work and blocked attempts), then commit
> it with the work. See the Handoff protocol in [AGENTS.md](AGENTS.md).
> The repository is the source of truth; do not rely on chat memory or local
> caches. Replace stale text instead of only appending.

## Current handoff snapshot

- **Done this session (2026-12-31, 治理三件套：反馈/重复/无主 + 访问申请 + 质量看板):**
  user directive "继续，完成123，4暂时不做" (1=待办剩余子队列, 2=访问申请流,
  3=质量看板+审计导出; 4=Google Docs OAuth skipped). Migration
  `migrations/0008_feedback_access.sql`: `doc_feedback` (kind CHECK
  wrong/outdated/wrong_perspective/duplicate, status open/resolved) +
  `source_access_requests` (unique partial index = one pending per
  (source, requester)). **Query logging needed NO new table** — `query_logs`
  has existed since 0001 (like the review columns), just unwired; now
  `store.LogQuery` called from handleSearch (best-effort, warn on error,
  never fails the request).
  **Item 1** `internal/store/feedback.go`: `AddDocFeedback`,
  `ResolveDocFeedback` (audited), `DocFeedbackDocID` (for manage-gating),
  `ListOpenFeedback`, `ListDuplicateClusters` (exact content_hash match
  across active docs — cheap v1; near-dup/LLM conflicts annotated out of
  scope), `ListOwnerlessDocs` (user owner inactive/missing OR group owner
  zero members; group owner_id matched as UUID or name). API:
  `POST /api/docs/{id}/feedback` (any reader, read-gated via AuthorizeGet),
  `POST /api/feedback/{id}/resolve` (manage-gated, 409 on re-resolve);
  `GET /api/workspace` extended with `feedback` (CanManage-filtered),
  `duplicates` (cluster kept only when caller manages ≥2 docs), `ownerless`
  (admin-only key). Web: /workspace three new sections (读者反馈 with
  resolve, 疑似重复 clusters, 无主文档 admin), doc detail FeedbackCard for
  all readers (kind select + comment).
  **Item 2** `internal/store/access.go` + `internal/httpapi/access.go`:
  `POST /api/sources/{id}/access-requests` (400 already_has_access for
  owner/manager/readable, 409 dup pending), `POST
  /api/access-requests/{id}/approve|deny` (manage-gated via
  loadManageableRequest, 404 for non-managers, 409 already_decided),
  `DELETE /api/access-requests/{id}` (requester cancels own pending).
  **Key correctness call:** `ApproveAccessRequest` is ONE tx — request →
  approved + source config update + **backfill all existing
  source_acl_snapshots** (otherwise the grant only applies to future
  syncs). Config manipulation is kind-agnostic via map keys
  `reader_group`/`allowed_users` (`sourceSharing`/`appendAllowedUser`);
  `sourceReadable` refactored to the shared `sourceConfigReadable`
  (per-kind switch deleted). `GET /api/sources` folds in
  `access_requests` (pending, filtered to sources caller manages) +
  `my_requests`. Web /sources: discover table 申请访问 button /
  待审批+撤回 state; 访问申请 approval panel (批准/拒绝).
  **Item 3** `internal/store/querylog.go` + `internal/httpapi/quality.go`:
  `QualityStats` (7/30d windows with no-result rates via
  `make_interval(days => $1)` — pgx type-inference gotcha with `||`;
  top-10 queries 30d with all-empty flag; 20 recent no-result samples),
  `ListAuditEvents` (since + 10k cap, ponytail-noted). Routes: `GET
  /api/admin/quality` + `GET /api/admin/audit?format=csv&since=YYYY-MM-DD`
  (both requireAdmin; JSON default, CSV via encoding/csv with
  Content-Disposition). Web: admin「质量」tab (QualityPanel — windows
  table, top queries, no-result samples, 导出审计 CSV via
  fetch→blob→objectURL because the SPA uses bearer headers, not cookies).
  Test-env migration pin bumped to 0008 (`newSourceAPITestEnv`).
  Tests (all in httpapi): feedback flow (bad kind 400, unreadable 404,
  submit→owner queue, bob resolve 404, resolve→409 re-resolve), duplicates
  (same-bytes cluster, distinct excluded, bob isolation), ownerless
  (user_inactive via SQL deactivate + group_empty via empty-group
  transfer; admin sees both, regular user gets no key), access request
  flow (full lifecycle incl. **bob reads doc immediately after approve**
  = snapshot backfill verified, discover→shared transition), quality
  (windows/top/no-result; degraded-mode retrieval caveat — test env has
  no embedder so even matching queries return empty, the "hit" case is
  logged directly via store.LogQuery), audit export (403 non-admin, 400
  bad since, JSON + CSV content). Verified: build/vet clean, `go test
  ./... -p 1 -count=1` all green (15 pkgs), `npm run build` green. Docs
  bilingual: USER_GUIDE §5 (feedback/duplicates/ownerless) + §6 (access
  requests), ADMIN_GUIDE §6 (quality dashboard + audit export + query-log
  privacy note; stale "Confluence/webhooks unsupported" line fixed),
  source-management §1 access-request annotation + phasing.
- **Done this session (2026-12-31, 「待办」工作台 / owner review 流):**
  askqu-design Phase 2 "my workspace" first slice (user picked it over
  access-request/quality-dashboard/audit-export; Google Docs deferred by
  user). Schema columns `reviewed_at`/`review_due_at`/`freshness_policy`
  and `document_tags.source/state` existed since 0001 but were completely
  unwired — now connected. New `internal/store/review.go`:
  `SetDocumentReview` (policy validated, dueAt nullable, audited),
  `CompleteDocumentReview` (stamps reviewed_at, clears due; rescheduling
  is a separate explicit act), `ConfirmDocumentTags` (accepted
  machine-sourced tags → human), `ListReviewQueue` (active docs with due
  date, soonest first, Overdue computed), `ListTagConfirmQueue` (accepted
  tags but zero human-sourced; SQL cap 200 with ponytail note),
  `DocumentReviewState` (kept OFF DocumentRecord so its many scan sites
  stay untouched). API `internal/httpapi/workspace.go`: `GET
  /api/workspace` (both queues filtered by CanManage per doc, same
  pattern as list docs), `POST /api/docs/{id}/review` (action
  schedule|complete; date YYYY-MM-DD or RFC3339), `POST
  /api/docs/{id}/tags/confirm`; all manage-gated (404 for non-managers,
  mirroring lifecycle). `documentDetail` gains reviewed_at/review_due_at.
  Web: `/workspace` page (待复核 table with 逾期 badge + 标记已复核;
  待确认标签 table + 确认按钮), nav 待办 (new NavIcon 'todo'), doc detail
  治理 panel review block (policy select + date input + 保存/标记已复核).
  Route `/workspace` matches the design IA (design.zh-CN §UI 信息架构
  already planned it). Key design call: import tags stay `accepted`
  (changing them to `suggested` would hide all existing import tags from
  retrieval until confirmed — rejected); the queue is "no human-sourced
  tag on the doc" instead. Tests `workspace_test.go`: review flow
  (400/404/schedule→overdue→reschedule→complete, bob isolation), tag
  confirmation (push ingest import tags queued, human-tagged native doc
  not queued, confirm empties). Verified: build/vet clean, `go test
  ./... -p 1 -count=1` all green (15 pkgs), `npm run build` green. Docs
  bilingual (USER_GUIDE §5 review paragraph, askqu-design Phase 2 bullet
  annotated). Remaining workspace sub-queues (design): error feedback,
  duplicates/conflicts, ownerless.
- **Done this session (2026-12-31, GitHub webhook 同步 P2):** design §5.4.
  `POST /api/webhooks/github` (no withAuth — the HMAC is the credential):
  verifies `X-Hub-Signature-256` against `Server.GitHubWebhookSecret`
  (env `KB_GITHUB_WEBHOOK_SECRET`; unset → 503 webhook_disabled), 401 on
  mismatch, non-push events 200 ignored. Push payload →
  `store.GitHubSourcesByRepo` (live github sources, case-insensitive
  display_name match) → skip paused → branch match (cfg.Branch else
  payload default_branch vs ref refs/heads/<branch>) → async
  `go s.GitHubSyncOne(context.Background(), id)` per match (GitHub retries
  slow answers; runs recorded in source_sync_runs), 202
  `{"syncing":[ids]}` (unknown repo → empty, no retry). Tests
  `internal/httpapi/webhook_test.go`: disabled-503, bad-sig-401,
  ping-ignored, matching push syncs (channel-observed async), wrong
  branch/paused/unknown all no-sync. Docs bilingual (source-management
  §5.4 + phasing, ADMIN_GUIDE webhook setup paragraph replacing the
  stale "no webhook today"), .env.example. Verified: build/vet clean,
  `go test ./... -p 1 -count=1` all green (15 pkgs ok).
- **Done this session (2026-12-31, 源治理：配额 + 暂停/恢复):** design
  `docs/source-management.md` §5.2–5.3, unphased decided items now
  implemented. Quotas: `Server.MaxSourcesPerUser`/`MaxDocsPerSource` (env
  `KB_MAX_SOURCES_PER_USER`=20, `KB_MAX_DOCUMENTS_PER_SOURCE`=5000, 0 =
  unlimited, `envInt` helper in main.go). Source quota enforced by
  `checkSourceQuota` in all three create handlers (admins exempt, 429
  `quota_exceeded`); doc quota enforced in push ingest
  (`errDocQuotaExceeded` → 429; updates of existing docs stay allowed) and
  in both syncers (`MaxDocsPerSource` field; one
  `store.CountDocumentsBySource` per run seeds a shared `*int` countdown
  passed to upsertFile/upsertPage — creations over cap become per-file
  errors, cursor stays put for retry). Pause/resume:
  `store.SetSourceStatus` + `POST /api/sources/{id}/status`
  (`{"status":"paused"|"active"}`, manage-gated); paused sources get 409
  `source_paused` from manual sync AND push ingest (periodic loaders
  already filtered `status <> 'paused'`); /sources managed table has
  暂停/恢复 button (sync button hidden while paused). Store additions:
  `SetSourceStatus`, `CountSourcesByOwner`, `CountDocumentsBySource`.
  Tests `internal/httpapi/source_governance_test.go` (source quota
  incl. admin exemption + delete frees slot — careful: dev `!admin`
  membership persists, use a separate admin user; doc quota; pause
  lifecycle 403/400/409/resume) + confluence `TestSyncSpaceDocQuota`
  (create blocked, update allowed). Verified: build/vet clean, `go test
  ./... -p 1 -count=1` all green (14 pkgs), `npm run build` green. Docs
  bilingual (source-management §5 + phasing, USER_GUIDE §6), env vars in
  .env.example.
- **Done this session (2026-12-31, P1 Confluence 连接器):** new package
  `internal/confluencesource` completes P1. `config.go`: `SpaceConfig`
  (base_url/space_key + sharing fields), dedupe identity `host/SPACEKEY`
  (`DisplayName`), store loader skipping deleted/paused. `client.go`:
  basic-auth REST client — `ListPageIDs` (`/rest/api/content`, deletion
  sweep) + `ChangedPages` (CQL `type=page and space=X [and lastmodified >
  ...] order by lastmodified asc`, expand body.storage+labels, paginated).
  `convert.go`: `StorageToMarkdown` — storage-format XHTML → markdown via
  `golang.org/x/net/html` (new dep; go.mod upgraded x/sync, x/sys, x/text
  along). Two regex preprocesses with ponytail notes: CDATA unwrap
  (x/net/html only honors CDATA in SVG/MathML foreign content) and
  self-closing ac:/ri: tag expansion (HTML parser ignores `/` on non-void
  tags → sibling swallowing). Handles headings/lists/tables/links/images +
  code/info/note/warning/tip/status macros; unknown elements transparent.
  `syncer.go`: mirrors the GitHub lifecycle (hash skip, draft→publish,
  source_deleted revive, labels+default_tags merge, per-user ACL via
  `store.SetSourceACL`), cursor in `source_cursors` (scope
  `confluence:<key>`, lastmodified RFC3339), deletion sweep only when the
  ID listing succeeded and no page errored, every run in
  `source_sync_runs`. API: `POST /api/sources/confluence` (+PATCH
  dispatch, sync dispatch via `Server.ConfluenceSyncOne`, sourceReadable
  case); credential email+API token validated as a pair (400) and stored
  as `confluence_basic` "email:token". main.go: `confClientForSource`
  (secret decrypt, fallback `KB_CONFLUENCE_EMAIL`/`KB_CONFLUENCE_API_TOKEN`,
  BaseURL always per-source), `runConfluenceSync` loop
  (`KB_CONFLUENCE_SYNC_INTERVAL`, else the github interval, else 30m).
  Web `/sources`: third kind toggle Confluence (base_url/space_key/
  email/api_token fields, rotate via edit form), kind badges, sync button
  for github+confluence. Tests: converter unit (9 cases incl. CDATA code
  with angle brackets, nested lists, ac:link/image/status/toc), syncer
  integration with a fake Confluence server (full→incremental-noop→
  update+delete sweep, tags merge, ACL alice-only, 3 sync runs), API
  (create/secret roundtrip decrypt/dedupe 409/pair-400/identity-400/
  share/sync dispatch). Verified: build/vet clean, `go test ./... -p 1
  -count=1` all green, `npm run build` green. Docs bilingual; env vars in
  .env.example/compose/README. P1 done; P2 = Google Docs OAuth + webhook.
- **Done this session (2026-12-31, P1 推送 ingestion API):** source kind
  `push` (migration `0007_push_source.sql` widens the kind CHECK) covers
  the Obsidian/Notion/CI long tail without N connectors. `POST
  /api/sources/push` creates a named push source (same sharing defaults as
  GitHub: `owner_group=user:<id>`, owner-only reading, non-admin
  reader_group must be own group; dedupe → 409); `POST
  /api/sources/{id}/ingest` upserts one document by `external_id`
  (markdown + title/doc_type/tags/summary/source_url, `"deleted":true`
  retires it) with content-hash skip, draft→publish on first index,
  revive from `source_deleted`, control-plane tag edits preserved after
  draft. Client-supplied summaries reuse `summary_source='frontmatter'`
  (ponytail note in `internal/httpapi/push.go`). Manage tier (owner+admin)
  ingests; shared readers only read. `store.SetSourceACL` extracted from
  the GitHub syncer and shared with the ingest path; `store.EnsureSpace`
  added. `sourceReadable`/`handleUpdateSource` now dispatch per kind.
  Web `/sources`: create form gets a GitHub/推送 API toggle (push: name +
  sharing fields, response note shows the ingest URL), managed table has
  kind badges and hides 同步/凭证 for push sources. Tests
  `internal/httpapi/push_test.go`: lifecycle (create/dedupe/validation/
  ingest create-update-unchanged-delete-revive, tags merge, version
  count, summary_source), ACL searchable-by-owner-only, manage-vs-read
  enforcement, admin ingest, list partitions. Verified: build/vet clean,
  `go test ./... -p 1 -count=1` all green, `npm run build` green. Docs
  bilingual (design status + roadmap row, USER_GUIDE §6 push bullet).
  P1 remaining: Confluence connector (REST v2 + CQL lastmodified
  incremental, basic-auth credential in `source_secrets`, storage-format
  → markdown — no HTML dep in go.mod yet, pick the smallest converter).
- **Done this session (2026-12-31, P0 源管理实施):** implemented the
  source-management P0 per `docs/source-management.md` (status flipped to
  "P0 implemented" in both languages). Migration
  `migrations/0006_source_ownership.sql`: `owner_user_id`/`created_by`/
  `description`/`deleted_at` on `source_connections` + `source_secrets`
  (AES-256-GCM, key from `KB_SECRET_KEY`, `internal/secrets`) +
  `source_sync_runs`. Store `internal/store/sources.go`: create with
  (kind, display_name) dedupe → ErrSourceExists + existing id, soft-delete
  revive under the new owner, secret roundtrip, sync-run recording,
  stats aggregation (`ListSourcesWithStats`). API: 8 routes under
  `/api/sources*` (`internal/httpapi/sources.go`) — list partitioned
  managed/shared/discover (discover = name/description/owner only),
  manage = owner+admin, user-created sources default to owner-only reading
  (`allowed_users=[creator]`, `owner_group=user:<id>` auto-created +
  membership), non-admin reader_group must be a group the caller belongs
  to, update inherits owner_group and freezes repo identity, per-source
  PAT write-only (`PUT/DELETE /secret`), manual sync via
  `Server.GitHubSyncOne` with `context.WithoutCancel` (pilot P1 lesson).
  Syncer: `SyncAllWith`/`SyncRepoWith` resolve a per-source client
  (decrypt `source_secrets`, fall back to the shared token), every
  execution recorded in `source_sync_runs`; `setSourceACL` now persists
  `allowed_users` (allow_all only when neither reader group nor users).
  Web: `/sources` page (我的源 with stats/actions, 共享给我, 发现全部,
  create/edit form, runs panel, secret buttons) + nav entry 知识源.
  Tests: secrets unit (roundtrip/wrong-key/env validation), store
  integration (CRUD/dedupe/revive/secret/runs/stats), httpapi permission
  matrix (owner/stranger/admin × patch/delete/secret/sync, discover
  minimal fields, 409 dedupe, delete→revive), syncer allowed_users→ACL
  snapshot + run recording; all 0005-pinned integration tests bumped to
  `0006_source_ownership.sql` (syncer/admin queries now reference 0006
  columns). Verified: `go build`/`go vet` clean,
  `go test ./... -p 1 -count=1` all green (KB_TEST_DATABASE_URL on
  127.0.0.1:55432), `cd web && npm run build` green. Docs:
  README(+zh-CN) env-table row, `.env.example` + `compose.yaml`
  `KB_SECRET_KEY` passthrough, USER_GUIDE(+zh-CN) new §6 连接 GitHub
  知识源 (MCP/FAQ renumbered §7/§8). P1 (not started): Confluence
  connector + push ingestion API `POST /api/sources/{id}/ingest`.
- **Done this session (2026-12-31):** created `blob/` decision journal
  (user decision: blog-style loose records, one file per decision,
  bilingual, sanitized; Glean comparison deliberately excluded as
  internal adaptation). 20 files: README index + 4 entries from pilot
  round 2 follow-ups (two-corpus evaluation, evidence grading,
  summary's two roles, direct-read bakeoff) + 5 backfilled entries
  (defaults philosophy, RRF/no-router, no_answer=empty, mechanism over
  tuning, relevance hint). Each entry carries a "revisit when" trigger.
  AGENTS.md project map updated (both languages). Conventions in
  `blob/CONTRIBUTING.md` (moved out of README in the redesign below) —
  follow them for future entries.
  Convention refinements (user, 2026-12-31): (1) blob records CONCLUDED
  things only (findings/insights/decisions); open questions and untested
  experiments belong to plan/roadmap docs — summary entry's open
  token-economy experiment moved to `docs/eval-dataset-v1-plan.md` §9
  item 7. (2) blob essays, not forms: NO fixed section template — each
  entry picks its own shape from the actual verification story; start
  from the question/surprise, keep the data, weave the revisit trigger
  into the text; "去 AI 感". All 9 entries + README rewritten in essay
  form (bilingual, 20 files).
  GitHub Pages for blob/ (2026-12-31, LIVE): https://danl5.github.io/askqu/
  — Jekyll via `blob/_config.yml` (whitelisted plugins, essays stay
  front-matter-free) + `.github/workflows/pages.yml` (source=blob,
  triggers on blob/** changes). User flipped Pages source to "GitHub
  Actions" in repo settings (PAT never got pages=write; keep that in
  mind for future Pages API calls). Verified: index=README, 9 essays
  render, .md→.html links + zh/EN cross-links work, theme chrome OK.
  **Site redesign (2026-12-31, user feedback: 样式太丑 / 内部原则不该公开 /
  散文无排版):** (1) dropped the minima theme — custom
  `blob/_layouts/default.html` + `blob/assets/css/style.css`: serif
  long-form (Iowan/Palatino + Songti SC/Noto Serif CJK, 17px/1.85,
  max-width 44rem), canal-teal accent #0F766E (问渠=canal), booktabs
  tables, `.scoreline` component (big tabular nums + tiny uppercase
  labels) as the single loud element, `.essay-meta` dateline, italic
  lede, `.index-date` eyebrows + `.teaser` on the index; `_config.yml`
  uses core `defaults:` scope for the layout (no extra plugin).
  (2) Audience split: writing conventions moved OUT of the public
  README into `blob/CONTRIBUTING.md` + `.zh-CN.md` (writer/agent-facing,
  incl. new "audience first" + "typography is part of the job" rules),
  both added to `_config.yml` `exclude:` so they stay in the repo but
  off the site; README rewritten reader-facing (what the journal is,
  per-entry teasers). (3) All 9 essays × 2 languages restructured:
  essay-meta line, italic lede, organic ## subheads, `.scoreline` where
  data is the hero (31/31 vs 29/31; 0.40 vs 1.000; 4/10; 0/12 + 42%);
  scrubbed "the user picked" → "we chose" in no-answer entries for the
  public audience. AGENTS.md + .zh-CN.md project map now points at
  `blob/CONTRIBUTING.md` for writing conventions. Post-deploy fix
  (commit 0a475ed): jekyll-titles-from-headings leaves page.title empty
  on the front-matter-free essays (lang-links line precedes the h1), so
  the layout derives <title> from the first rendered h1 via Liquid.
  Verified live 2026-12-31: CSS 200, scoreline/essay-meta markup
  served, CONTRIBUTING(.zh-CN).html both 404 (excluded), <title>
  correct on EN+ZH essays, index teasers render. Redesign commits:
  4faa810 (redesign) + 0a475ed (title fix), both pushed.
  **Prose de-mechanicalization (2026-12-31, user feedback: 表述机械、
  不像给人读的):** rewrote all 9 essays ×2 languages into connected
  prose — killed the tics from the previous pass: mirrored negation
  ("不是X，是Y" / "not X but Y", now ≤1 per essay), fragment stacking,
  an aphorism closing every paragraph, repeated slogans ("信号，不是
  判决" appeared twice in one essay), strained coinages ("低置信雾",
  "都能忍"). Structure (essay-meta/lede/subheads/scoreline), facts and
  numbers unchanged.   New house rule added to `blob/CONTRIBUTING.md`
  (+zh): "Prose for humans, not slogans" naming these tics so future
  entries avoid them.   Root README (+zh) now links
  https://danl5.github.io/askqu/ right after the intro paragraph
  (commit 03bb4c9). **Essay curation (2026-12-31, user judgment:
  defaults essay has low discussion value — agreed):** deleted
  `2026-12-30-defaults-are-not-recommendations` (both languages) —
  it had no evidence of its own, only generic engineering wisdom, and
  overlapped two-corpus. Its durable core (default stays dense-only +
  `KB_LEXICAL_MIN_SCORE=0` + two-more-pilots tripwire) merged into the
  two-corpus essay ending as a consequence paragraph; removed from
  both README indexes. Journal now 8 essays ×2. No other essay
  referenced it.
  Push credentials (2026-12-31): danl5 fine-grained PAT stored at
  `~/.config/askqu/git-credentials` (mode 600) + osxkeychain; remote URL
  carries `x-access-token@` so identity resolution is repo-scoped (the
  machine's default github.com git identity is a different account
  without write access — do not "fix" that global entry). If pushes
  401/403 again, ask the user for a fresh danl5 PAT.
- **Status:** Phases 0–4 done (2026-12-30); **v1 dataset + operating point
  FROZEN**; **v1.1 summary-rich variant done (2026-12-30)** — operating point
  re-validated at full summary coverage. Dataset: 420 cases (holdout 250 +
  dev 131 + feature 39), `validate.py` 0 errors. Frozen operating point:
  **dense-only, `KB_LEXICAL_MIN_SCORE≥999999`, `KB_DENSE_MIN_SCORE=0.50`** —
  v1 holdout Hit@10 0.924 / Recall 0.895 / MRR 0.707 / nDCG 0.739;
  v1.1 (856/874 docs summarized) Hit 0.930 / Recall 0.908 / MRR 0.710,
  gate leaks 0 both. Reports:
  [`eval/open-docs/v1/REPORT.md`](eval/open-docs/v1/REPORT.md),
  [`eval/open-docs/v1.1/REPORT.md`](eval/open-docs/v1.1/REPORT.md).
  Frozen eval reports are unaffected by the code-default flip (they pin
  `KB_LEXICAL_MIN_SCORE` explicitly). Product retrieval default DECIDED
  2026-12-31: **hybrid in code** (see the pilot-缺陷修复 entry above).
  Next: CI tiers (PR smoke = feature gates; nightly = full 420 × v1/v1.1).
- **Done this session (真实私有 pilot 第二轮, 2026-12-30):** same private
  notes repo as the 12-29 round (post-split state: dir renames, env/ticket
  prefix renames; 54 knowledge docs after excluding a committed
  `node_modules/` with 334 junk READMEs — real-repo data-quality find).
  All artifacts LOCAL ONLY in `.tmp/pilot/` (TEST-PLAN, gen_queries.py with
  self-checks, queries.v2 70 cases dev/holdout 3:2, run JSONs, REPORT.md) —
  private pilot data, never commit. Key results (sanitized methodology
  findings, fine to cite publicly):
  (a) compose 全栈拉起成功（postgres+embedding CPU+summary-model+kb）；
  (b) **dense-only 代码默认在标识符密集真实语料复现失败**（dev Hit 0.879：
  OOV 集群/机器 id 全低于 dense floor 零通道返回空）；**hybrid
  （`KB_LEXICAL_MIN_SCORE=0`）dev Hit 1.000 / MRR 0.853，holdout Hit 1.000 /
  MRR 0.931，硬门禁 leaks=0** → 选定操作点 = 部署级 env 开 hybrid，代码默认不变；
  (c) **no_answer 阈值天花板真实语料复证**：dev 零误伤硬约束下网格搜索最优
  = 默认 floor 已达的 4/10，每多杀 1 例近域难负例至少误伤 1 例 answerable
  （dense top 分 0.55–0.70 与 answerable 低分区完全重叠）→ 机制问题非阈值问题，
  调参 OP3 拒绝；
  (d) **relevance hint 消费层有效**：12 例 confusable returns 无一标 high
  （high 对真实命中精度极高，low/none 覆盖 9/12 可供调用方拒答）；
  (e) 产品改进输入（详见 `.tmp/pilot/REPORT.md` §6，脱敏后可提 issue）：
  admin sync 绑定请求生命周期（客户端断开=同步中断，P1）、真实仓库
  node_modules 默认排除建议、批量 embedding 饿死交互查询（31s/query）、
  bad_json 错误不指名字段、CPU/MPS embedder 数值差异→阈值跟随 embedder 后端；
  (f) Glean 三方对比（3 条定性）：Jira/Slack/Confluence 覆盖优秀，但团队
  repo 笔记缺失时会自信错答 —— 互补分工成立，与 Glean fallback 设计一致;
  (g) **L0 摘要通道配对对照（70 例，同库先后跑）**：summary-rich vs
  summary-free 各门禁指标无可见差异（Hit 1.000=1.000，MRR +0.004，
  no_answer 0.40=0.40，leaks 0=0；仅 3/70 例排位变化）——chunk 级 hybrid
  饱和的小语料上摘要索引无增益，其价值场景（大语料/跨文档主题）本轮未证；
  (h) **direct-read agent 对照（31 例配对抽样）**：模拟仅 ls/Read/Grep 的
  编程 agent（≤8 跳），29/31 (93.5%) vs AskQu OP2 31/31；平均 2.9 跳/查询，
  repo 策展的 INDEX.md 是决定性加速器（结论不可外推到无索引仓库）；
  **AskQu 净胜 2 例全在 exact 桶且均为 OOV 标识符查询**——标识符被多篇
  文档提及时 grep 只给候选集，判断仍会错；exact 桶是 dense-only 与
  direct-read 两种朴素方案共同失分、hybrid 净胜的位置；
  (i) 产品缺陷新增（`.tmp/pilot/REPORT.md` §10）：取消的 summary job 遗留
  queued/running 条目使对应文档永不能再入队（CreateSummaryJob 去重不查
  父 job 状态，P3）；summary 客户端并发与 llama.cpp --parallel 不匹配致
  prompt cache 抖动 ~2.5x 劣化（部署配置项）。
  Eval 侧环境：一次性 PG 55432 `kb_pilot_eval`（54/865/865 导入 0 errors，
  摘要 54/54）、本地 MPS embed server 18095；compose 侧 CPU 全量同步
  ~45min（见 (e) P1）。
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
- **Done this session (Phase 2, commits 428fec9 / 65aeb03 / 24e0e4f + seeder
  fix):**
  (a) **Product fix** — `IndexSummary` never compared `summary_input_hash`
  with current title/content, so stale LLM summaries kept serving as L0
  retrieval evidence (violates plan §6.4). Now a stale generated summary is
  dropped from `document_summary_index` (text stays on the document);
  human/frontmatter summaries (null input hash) always treated fresh.
  Covered by `internal/indexing/indexer_integration_test.go`.
  (b) **Runner/seeder extension** — `eval.Case` gains `principal` (per-case
  user) and `expect_channels` (e.g. `["summary"]` for L0-only recall);
  `kbeval -user` default principal; channel misses counted separately and fail
  the run when declared. `kbevalseed` gains fixture fields `lifecycle`
  (draft/deprecated/superseded/source_deleted), `source_acl`
  (allow_all/allowed_users/allowed_groups/valid/missing), `summary_source`
  override, `stale_summary` (exercises the real stale-drop path), and
  `-principals` JSON for extra groups/users. v0.1 fixtures stay compatible.
  (c) **Feature split** — `v1/feature-docs.json`: 18 hand-authored docs, each
  with a unique invented token verified absent from the corpus (quorvex,
  zelphium, …); ACL matrix 6, lifecycle 5, summary 5, filter 2.
  `v1/principals.json`: eng/sec/engsec/admin/outsider eval users. 39 cases in
  `queries.d/feature-{acl,lifecycle,summary,filter}.jsonl`; design rule: every
  deny case pairs with a positive control (deny without control is vacuous),
  and a `filter_exclude` bucket catches silently ignored include-filters.
  Contract documented in `v1/AUTHORING.md`.
  (d) **Seeder bug fix (this commit)** — `applySourceACL` wrote group NAMES
  into `allowed_groups`, but `SearchableDocIDs` intersects with principal
  group UUIDs, so group-ACL sources denied everyone but admin (2 positive
  controls missed). Fixed by resolving names via `GroupIDByName`/`EnsureGroup`.
- **Phase 2 verification (all green):** full `go test ./...` with
  `KB_TEST_DATABASE_URL` (run with `-p 1` — parallel packages share one
  integration DSN and interfere, pre-existing); seed 874 docs (856 + 18
  feature) in ~44s; feature run 39 cases: **hit=1.000 (16/16 positive
  controls), leaks=0 (23/23 deny), channel_misses=0, filter_exclude
  no_answer=1.000, exit 0**. Three mutations all prove fixture sensitivity:
  stale-drop disabled → stale-001 leaks; alice added to eng group →
  permission-003 leaks; audience filter stripped → filterexclude-001 returns.
- **Done this session (Phase 3, commits b12b1c2 + report commit):**
  (a) **Runner metric split** — plan §6.2/§9.4: `must_not_return` hits in
  `no_answer` cases are now *confusable returns* (soft, `confusable_count`),
  not gate leaks; `leak_count`/`-fail-on-leak` is gate-only
  (permission/lifecycle/stale/filter_exclude). Without this the first
  baseline showed 32 false "leaks" (nearest-neighbor MNR is aggressive by
  design). Also added `degraded_count` to the headline and per-split
  aggregates (`Report.Splits`, `Case.Split`).
  (b) **v1 baseline (hybrid, 420 cases, 874-doc corpus): hit=0.851,
  recall=0.835, mrr=0.539, ndcg=0.604, gate leaks=0, channel_misses=0,
  degraded=0.** Splits: holdout 0.838, dev 0.851, feature 1.000 (all 34
  positive controls). CIs in `v1/stats-analysis.json`.
  (c) **Mutations (all case-precise):** lexical-only hit 0.556 (paired
  −0.295 [−0.360,−0.228]); dense-only hit 0.924/mrr 0.741 (outranks
  hybrid — dev-split question, NOT tuned on holdout); summary-off →
  exactly 4 channel misses, exit 1; alice+security-secret → exactly 4
  gate leaks (3 v0.1 + 1 feature), exit 1; 2 deprecated docs reactivated
  → exactly 2 gate leaks, exit 1. All reverts verified.
  (d) **Report:** `eval/open-docs/v1/REPORT.md` + 6 raw JSON reports +
  stats. Full findings there.
- **Operator lessons (this session):** `KB_EMBEDDING_URL` needs the
  `/embed` suffix — without it every query silently degrades to
  lexical-only (caught via the new `degraded` count; results otherwise
  look like a legit run). `document_summary_index.tsv` is a GENERATED
  column — table copies/restores need an explicit column list
  (`is_generated='NEVER'`). zsh does not word-split unquoted vars
  (`$RUN`/`$PSQL` idiom needs bash). `kb_group_members.source` CHECK
  allows only 'manual'/'okta_import'. `psql -c "a; b"` prints only the
  last statement's result. `nohup … &` inside a shell-tool command gets
  reaped — and even a proper background shell call's spawned processes get
  reaped when that call ends (2026-12-31: embed server died between calls,
  eval silently ran lexical-only at hit 0.58 with 415/420 degraded — always
  check the `degraded` count). Run the embed server AND the eval inside ONE
  foreground shell call (start, poll the `"listening"` log line, run, trap
  kill).
  `kbevalseed` flags: `-fixtures` (not `-fixture`), and the target DB
  must already exist (`createdb` first).
- **Done this session (Phase 4):** dev+feature-only sweep (8 floor
  configs, pre-registered criteria: max dev no-answer empty s.t. dev Hit
  −0.03 tolerance, feature gates green, confusables not worse).
  **Result 1: dense-only (lexical off, dense 0.50) dominates hybrid in
  every dev bucket with gates green** (dev hit 0.911 vs 0.851, mrr 0.761
  vs 0.485, conf 15 vs 19) → selected as the frozen operating point.
  **Result 2: score floors cannot fix no-answer abstention** — authored
  confusables are near-domain and outscore gold; every config abstaining
  >1/30 breaks feature positive controls. That gap is a mechanism
  problem (answerability judgment), documented as future work, not a
  tuning failure. **Single frozen-holdout verification: Hit 0.924 /
  Recall 0.895 / MRR 0.707 / nDCG 0.739, gate leaks 0** (hybrid was
  0.838/0.814/0.528/0.589); paired CI excludes zero on all four metrics.
  v1 FROZEN. NOTE: operating point = env config, not a code-default
  change; product default decision left for the user (REPORT.md next
  action 4).
- **Done this session (v1.1 summary-rich variant):** user challenged the v1
  freeze — only 5/874 v1 docs had summaries, so "dense-only wins" held only
  for summary-poor corpora. Built `eval/open-docs/v1.1/`: LLM-generated L0
  summaries (general-purpose assistant via Glean, production-prompt style,
  frozen; 856/856 generated, 0 failures, mean 174 chars) merged into the 856
  section docs; 18 feature docs byte-identical (verified); same 420 queries/
  principals; `validate.py` 0 errors. Seeded `kb_v11_eval` (874 docs, 861
  summaries, summary index 860 — 1 stale feature doc correctly dropped).
  **2×2 ablation (hybrid/dense-only × summary on/off):** dense-only still
  dominates at full coverage (hit 0.934 vs 0.854, paired CI excludes zero on
  all 4 metrics) → v1 operating point generalizes to summary-rich corpora.
  Summary channel's general-retrieval contribution is small (dense −0.013
  [−0.037,+0.008]; hybrid ±0.000) but it is REQUIRED for L0-only feature
  cases (4 channel misses, feature 1.000→0.938 without it). Cross-check:
  v1.1 dense-only+summary-off == v1 dense-only exactly (holdout 0.924, dev
  0.911). Report: [`eval/open-docs/v1.1/REPORT.md`](eval/open-docs/v1.1/REPORT.md).
  Generation scripts (`.tmp/gen_summaries.py`, `.tmp/build_v11_fixture.py`)
  are local-only, not committed; summaries are frozen in the fixture.
- **Done this session (decisions + code default, SUPERSEDED same day):**
  user adjudicated all 4 open items. **(1) F1–F3**: F1 exact-009 = errata
  only (recorded in v1 REPORT.md Errata section, no data change); F2 multi =
  multi-section evidence confirmed (already locked in AUTHORING.md); F3 keep
  both weak filter cases. **(2) Private suite**: local-only directory, NOT
  versioned (reproducibility tradeoff accepted by user). **(3) CI tiers**:
  PR smoke = feature-split gates; nightly = full 420 × v1/v1.1 at the frozen
  operating point (implementation pending). **(4) code default**: first
  implemented as dense-only (`LexicalDefaultOff` name-gate), then REVERSED
  the same day per user directive — see the "pilot 缺陷修复 + hybrid 默认"
  entry below for the final semantics.
- **Done this session (pilot 缺陷修复 + 代码默认翻转为 hybrid, user
  directive 2026-12-31: "修复3中问题。4中提到的默认设定，按照真实repo最优来调"):**
  (a) **P1 — admin sync 绑定请求生命周期**: `internal/httpapi/admin.go`
  `GitHubSync` 和全量 `reindexIDs` 改用 `context.WithoutCancel(r.Context())`，
  客户端断开不再中断同步/重建索引。(b) **P3 — 取消的 summary job 孤儿条目
  阻断重入队**: 根因 = `CancelSummaryJob` 只跳过 queued 条目，running 条目
  租约到期后被 requeue 进已死 job，既挡去重又挡部分唯一索引
  `summary_job_items_active_doc_idx`。修复（`internal/store/summaries.go`）：
  `CreateSummaryJob` 事务内先把父 job 非 running 的 queued/running 孤儿扫为
  `skipped`（`superseded: parent job no longer running`）；
  `RequeueExpiredSummaryItems` join `summary_jobs`，父 job 不在 running 的
  过期条目关闭为 skipped 而非 requeue。回归测试
  `TestCancelledJobItemsDoNotBlockReenqueue`（两条路径都覆盖）通过。
  (c) **summary 并发 vs llama.cpp --parallel 错配（~2.5x cache 抖动）**:
  `compose.yaml` `KB_SUMMARY_CONCURRENCY` 默认跟随
  `${KB_SUMMARY_PARALLEL:-1}`（嵌套默认，`docker compose config` 验证
  PARALLEL=4 → CONCURRENCY=4），`.env.example` 注明耦合关系。
  (d) **代码默认 dense-only → hybrid**: 真实 repo pilot 证据（dense-only
  在 OOV 标识符语料结构性失败 dev Hit 0.879，hybrid 1.000）推翻上午的
  dense-only 默认。`Service.LexicalDefaultOff` + `lexicalPlan(denseDown)`
  删除，改为 `lexicalFloor()`（显式 `LexicalMinScore` 优先，否则 0）；
  lexical 通道恒参与融合；`cmd/kb`/`cmd/kbeval` 的 BGE-M3 名称门控删除。
  **新语义**: env 未设 = hybrid（lexical 无 floor + dense 0.50）；
  `KB_LEXICAL_MIN_SCORE=999999` = dense-only（逐 case 复现冻结 v1/v1.1
  报告）；`>0` = 带 floor 的 hybrid；`=0` = 显式 hybrid。
  **验证**: `go build ./...`、全量 `go test ./... -p 1`（13 pkgs，
  `TestLexicalFloor` 4 例替代 `TestLexicalPlan`）、`go vet ./...` 全绿；
  E2E on kb_v11_eval（420 例，MPS embed server 18095 同 shell 前台拉起）—
  无 env 运行与冻结 hybrid 报告 **0 case diff 全精度一致**
  （0.8543046357615894/0.8311/0.5486/0.6090, conf 47），
  `KB_LEXICAL_MIN_SCORE=999999` 与冻结 dense-only 报告 **0 case diff
  全精度一致**（0.9338/0.9186/0.7459/0.7767, conf 49）。**注意**: 第一次
  E2E 跑出 hit 0.58 是 embed server 进程被 shell 会话回收导致 415/420
  degraded（lexical-only），不是代码问题 —— server 必须与 eval 在同一个
  前台 shell 调用内拉起（见 Operator lessons）。Docs updated (bilingual):
  `.env.example`, `README.md`(+zh), `docs/askqu-design.md`(+zh),
  `eval/README.md`(+zh)。Blob: `blob/2026-12-31-two-corpus-evaluation.md`
  (+zh) 结尾段落改写，如实记录默认设定当天翻转 + tripwire 被一次判断提前
  触发。
- **Done this session (deploy 层改名 + TKE 部署决策, user decisions
  2026-12-31):** (a) **改名**: deploy 层全部 `kb-*` → `askqu-*`（k8s
  Deployment/Service/ConfigMap/Secret 名与 label、compose 服务 `kb`→`api`、
  容器名 `kb`→`api`），覆盖 `deploy/k8s/`(含 baked)、compose.yaml、
  README/ADMIN_GUIDE/askqu-design/summary-design 双语共 21 文件 176 行纯
  替换。二进制名（`cmd/kb` 等）、Go module `teamkb`、`KB_*` 环境变量
  **故意不动**（全量改名要迁移每个现有部署的 env，不值得）。验证：
  `docker compose config -q` 通过、全部 yaml parse 通过、repo 级残留
  grep 为零（eval/ 冻结 fixture 不动）。(b) **TKE 部署决策（用户）**:
  目标平台腾讯云 TKE；PG 用 **TencentDB for PostgreSQL**（前提：确认
  所选地域/规格的 `vector` 扩展 ≥0.8，硬依赖；达不到就退回集群内
  pgvector/pgvector:pg16 + CBS PVC）；先手动控制台跑通，**不写
  Terraform**（以后需要再补）；镜像推 TCR 个人版（VPC 内拉取），入口
  Service type=LoadBalancer 自动开 CLB + 免费 DV 证书终止 TLS；
  `KB_DEV_AUTH=0`。**全部用烘焙镜像（用户决定 2026-12-31）**：部署走
  `deploy/k8s/baked/`（TEI 烘 BGE-M3 ~2.1GB + llama.cpp 烘 Qwen GGUF，
  运行时零外网、免模型 PVC；API 侧 `KB_EMBEDDING_MODE=openai` 指向
  `http://askqu-tei/v1`，`SEND_DIMENSIONS=0`）。构建期仍需 HF 访问——
  国内构建加 `--build-arg HF_ENDPOINT=https://hf-mirror.com`，TEI 基础
  镜像在 ghcr.io 可能也要镜像。TEI 无状态可直接加副本（100 QPS 路径
  不一定需要 GPU）。TKE 控制台部署手册已在 chat 中给用户（未入仓库，
  需要时再整理成 deploy/ 文档）。
- **Done this session (源管理设计定稿, user decisions 2026-12-31):**
  设计文档 `docs/source-management.md` + `.zh-CN.md`（askqu-design §6.3
  双语已加指针）。三项用户决策：(a) **可见性** = 管理权仅 owner+admin，
  但源的名字/描述/owner 对全员可发现（便于找到该找谁要权限），内容
  阅读按用户/组显式共享——三层模型（管理/发现/读内容）严格分离；
  (b) **去重** = 按 (kind, 规范化URL) 去重，重复添加返回已有源并提示
  申请权限；(c) **P0 全量** = 所有权 + 用户源 CRUD + `source_secrets`
  （KB_SECRET_KEY 加密，只写不读）+ 统计端点 + `source_sync_runs`。
  连接器路线：Confluence P1（schema 已留 kind，REST v2 + CQL 增量，
  email+API token）、推送 ingestion API P1（`POST /api/sources/{id}/ingest`
  按 external_id upsert，覆盖 Obsidian/Notion/CI 长尾）、**Obsidian 不
  写连接器**（vault 在 git = GitHub 连接器已覆盖）、Google Docs P2
  （OAuth 用户授权 + refresh token，最重）。其他决策：删源默认软删
  （source_deleted）+ 可选异步 purge；每用户/每源配额；paused 暴露到
  UI；webhook 同步 P2；ACL reconciliation 保持手动 + UI 漂移提示。
  **下一步 = 实施 P0**（等用户开工指令）。
- **Done this session (rerank ablation, NEGATIVE RESULT):** user approved
  the rerank plan; implemented eval-side tooling (`kbeval -rerank-min-score`
  abstention gate, per-result `RerankScore` + per-case
  `returned_rerank_scores` in reports; `embed_server.py --reranker-model`
  already existed; model was in HF cache). Pre-registered τ criteria
  (dev+feature only, holdout untouched). **Result: rejected at every τ** —
  (a) pure reorder REGRESSES dev slightly (hit 0.921 vs 0.931, MRR 0.742 vs
  0.771); (b) no usable score separation (no-answer top p90=0.93 vs
  answerable gold p10=0.02); (c) feature gate fails at ALL τ — exactly the
  4 summary-bucket L0 cases score ≈0.0002 (content-based gates structurally
  incompatible with L0-only recall); (d) 12/41 hard negatives score >0.5
  (authored near-domain confusables defeat topical verification). Report:
  `eval/open-docs/v1.1/RERANK-ABLATION.md`. Product rerank NOT justified;
  tooling kept for future ablations. No-answer gap twice-confirmed as
  mechanism problem; viable paths re-ranked (consumption-layer
  verification > LLM judge on full text > channel-aware rerank).
- **Done this session (relevance hint, user directive):** expose a relevance
  signal instead of leaving callers clueless on no-answer (consumption-layer
  path 1 from RERANK-ABLATION.md). `retrieval.Result` gains `relevance`
  (high/medium/low) + `relevance_score` (best dense cosine across chunk and
  L0-summary hits; omitted when dense has no opinion — degraded or
  lexical-only hit). Bands `high ≥ 0.70` / `medium ≥ 0.60` calibrated on the
  v1.1 dev split only (110 answerable + 41 no-answer, run
  `.tmp/v11-relevance-dev-feature.json`): low = 59% of no-answer top-1 vs 8%
  of gold; high = 38% of gold vs 7% of no-answer; the 4 L0 summary feature
  cases land medium (0.66–0.67). Semantics documented as topical match, NOT
  answerability (hard negatives still score high) in `docs/askqu-design.md`
  §8.5/§8.8 and the `kb_search` MCP tool description. Eval reports now record
  `returned_relevance_scores` per case (offline recalibration). Tests:
  `TestRelevanceLabel`; full `go test ./... -p 1` green (13 pkgs).
- **Done this session (agent 接入套件, user approved full scope):**
  `skills/askqu/SKILL.md` — thin usage procedure for agents consuming the
  MCP tools: when to use, search → outline → read-verify flow, relevance
  band interpretation table (incl. absent = dense has no opinion), the
  no-answer honesty contract (never cite loosely-related docs; "not found"
  may mean no permission), anti-patterns (snippet-as-answer, relevance as
  gate, degraded silence), per-caller authz note. Auto-invocation enabled
  via description triggers. USER_GUIDE §6: mcp.json config example + skill
  install instructions; README MCP row points at the skill. Docs-only
  change, no code touched.
- **Done this session (bilingual docs, user decision: static docs both
  languages, English canonical at X.md, Chinese at X.zh-CN.md):** 30 doc
  pairs converted by 7 parallel subagent batches + skill by parent. ZH
  sources went through `git mv` (history preserved); EN sources gained
  zh-CN translations. Language switcher = first line of each file (after
  frontmatter for SKILL.md). Policy enforced going forward via a new
  AGENTS.md hard constraint (edit static docs in BOTH languages same
  commit; HANDOFF/PROGRESS and eval/open-docs/sources/ corpus exempt).
  Mechanical verification passed: 30 pairs, switchers, numeric-token and
  code-block parity (only benign artifacts: translated code comments,
  ±1-token phrasing), rename bodies byte-identical to HEAD, link
  integrity, exemptions untouched. USER_GUIDE both versions document the
  skill's zh-CN variant install. ENV CAVEAT for future agents: the file
  tool layer served phantom/stale content to multiple subagents this
  session (reads not matching disk, silently dropped batched writes) —
  verify file state with git/shell before trusting reads in this
  environment.
- **Done this session (完全体审计 + gap closure, user approved closing all
  3):** audited the whole product against the design contract before
  real-repo onboarding. Verdict: functionally complete except 3 small
  gaps, now closed — (a) MCP `kb_search` gains the full filter set
  (doc_type/domain/audience/applies_to/tag passthrough; REST already had
  it; design contract `kb_search(query, filters?, limit?)` now true),
  with integration test asserting filter passthrough; (b) web UI search
  results render the relevance badge (高/中/低, green/amber/light);
  (c) MCP server instructions now explain relevance semantics (hint, not
  answerability). Accepted boundaries documented (not blockers): OIDC /
  standard MCP OAuth, GitHub App installation auth, 100 QPS cold-query
  capacity, real Glean, K8s apply, /metrics, UI automation. Full
  `go test ./... -p 1` green (13 pkgs), `npm run build` (tsc+vite) green.
  **Real-repo onboarding runbook (next):** read-only tokens → admin add
  source → sync → spot-check; run summary model + summary job (L0 needed
  for feature cases); issue pilot user tokens; agent mcp.json + skill;
  Phase 5 private holdout from real query logs (local-only).
- **Current objective:** all decisions landed; rerank path closed; relevance
  hint shipped. Next:
  (a) CI workflows per the decided tiers (PR = feature gates, nightly =
  full 420 × v1/v1.1 — needs PG + BGE-M3 in CI; CPU embedding speed is the
  open infra question); (b) Phase 5 private suite = local-only (no repo
  work); (c) no-answer mechanism work IF the user wants it — next candidate
  is an LLM answerability judge on full section text with channel-aware
  treatment, its own dev/holdout ablation.
- **Verification this session:** Phase 1 (earlier): v1 build checks — repo-doc
  keys/fields byte-identical to frozen v0.1 (200/200, zero diffs); all 55 v0.1
  gold keys resolve in v1; `validate.py` 0 errors after every batch. Phase 2:
  full `go test ./...` green (with `KB_TEST_DATABASE_URL`, `-p 1`); v1 seed of
  874 docs; feature run 39/39 gates green (hit=1.000, leaks=0,
  channel_misses=0); 3/3 mutations detected (stale-drop off, group membership
  added, filter stripped); `validate.py` 0 errors on the 420-case dataset.
  Phase 3: full `go test ./...` green after the runner change; baseline +
  5 mutations run end-to-end on the 874-doc corpus (numbers above);
  determinism cross-check — 39/39 feature cases byte-identical returned sets
  across two independent hybrid runs; all mutation reverts verified by SQL
  counts; `report_stats.py` CIs + paired comparison computed.
  Phase 4: 8-config sweep on dev+feature only (holdout untouched until the
  single verification); per-bucket dev comparison hybrid vs dense-only
  (dense-only wins/ties all); paired bootstrap CI on the delta; feature
  gates green for the chosen point (hit=1.000, gleak=0, chmiss=0).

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
- Results: [`eval/open-docs/REPORT.md`](eval/open-docs/REPORT.md) (v0.1);
  [`eval/open-docs/v1/REPORT.md`](eval/open-docs/v1/REPORT.md) (v1 baseline +
  mutations, 2026-12-30).
- **v1 corpus built 2026-12-30**: `eval/open-docs/v1/` (874 docs = 856 section
  docs / 52 files + 18 hand-authored feature docs; holdout 33 files = 13 repo
  + 20 source, dev 19 source files, feature split separate) from
  `prepare_v1.py` over `sources/` (39 pinned public docs; see
  `sources/SOURCES.md`). **420 cases = holdout 250 + dev 131 + feature 39.**
- **v1.1 summary-rich variant built 2026-12-30**: `eval/open-docs/v1.1/` —
  v1 + frozen LLM-generated L0 summaries on all 856 section docs (same 420
  queries); 2×2 channel ablation confirms the frozen operating point at full
  summary coverage. See `v1.1/README.md` (provenance) and `v1.1/REPORT.md`.

## Eval tooling available

- `cmd/kbevalseed`: deterministic doc UUIDs; supports `-workers N` (default 1) for parallel indexing; disposable DB name must contain `eval`. Feature fields: `lifecycle`, `source_acl`, `summary_source`, `stale_summary`; `-principals <json>` seeds extra groups/users (alice/all-employees/security-secret always seeded).
- `cmd/kbeval`: per-GET/Load eval; flags include `-k`, `-manifest`, `-user` (default principal), `-min-hit`, `-min-recall`, `-min-no-answer`, `-fail-on-leak`, `-rerank-url`. Cases may declare `principal.user` and `expect_channels`; channel misses fail the run when declared.
- `eval/tools/report_stats.py`: Wilson CI, cluster bootstrap by Qasper paper / source file / first gold doc, paired cluster bootstrap comparison.
- Python evals need `pyarrow` (added to `tools/requirements.txt`; local packages under `.cache/py`).
- Qasper generator: `PYTHONPATH=$PWD/.cache/py python3 eval/qasper-public/prepare.py`.

### Local eval environment used

- Host Postgres data dir: `.tmp/pg`, port `55432`; disposable DBs `kb_qasper_eval`, `kb_internal_eval`, `kb_indexing_eval` (Go integration tests), `kb_v1_eval` (v1 seeded corpus), `kb_v11_eval` (v1.1 seeded corpus, summary index restored after ablation) were used.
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
   holdout 250 + dev 131, `validate.py` 0 errors).
5. ~~Build public feature fixtures~~ (done 2026-12-30: `v1/feature-docs.json`
   18 docs + 39 feature cases; dataset now 420 cases).
6. ~~Extend eval runner/seeder~~ (done 2026-12-30: per-case principal,
   expect_channels, lifecycle/source_acl/summary_source/stale_summary seeding,
   leak vs no_answer vs channel-miss metrics). Doc-level evidence anchors
   remain open (currently section-key gold only).
7. ~~v1 baseline + mutations + public report + Phase 4 dev tuning +
   frozen operating point~~ (done 2026-12-30,
   `eval/open-docs/v1/REPORT.md`; v1 FROZEN at dense-only/0.50). **Next:
   F1–F3 adjudication, private suite (Phase 5), CI tiers, product
   default decision.** Keep real pilot validation in a private suite.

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
