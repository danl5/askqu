**English** | [中文](source-management.zh-CN.md)

# Source management design

Status: **P0 implemented 2026-12-31** (migration `0006_source_ownership.sql`,
`/api/sources*` endpoints, `/sources` web page); **P1 implemented
2026-12-31** — push ingestion API (migration `0007_push_source.sql`, kind
`push`, `POST /api/sources/push` + `POST /api/sources/{id}/ingest`) and the
Confluence connector (`internal/confluencesource`: CQL `lastmodified`
incremental, storage-format→markdown, basic-auth credential in
`source_secrets` as kind `confluence_basic`).
Supersedes the MVP's "admin-only sources" model. Related:
[askqu-design.md](askqu-design.md) (overall design, ACL evaluation),
[summary-design.md](summary-design.md) (summary pipeline the stats surface).

## Current state (as of this writing)

- `source_connections` (`kind` in `github`/`confluence`/`native`) is managed
  only by admins via `/api/admin/sources`; there is no owner column.
- The GitHub connector is complete (tarball incremental sync, frontmatter,
  include/exclude, owner/default/reader groups). Confluence exists only as a
  schema `kind`. Credentials are a single global `KB_GITHUB_TOKEN`.
- Per-source stats are limited to document count, last commit, and
  `last_synced_at`.
- Already in place to build on: `documents.owner_type/owner_id`,
  `source_acl_snapshots.allowed_users`, per-source
  `owner_group`/`default_group`/`reader_group`, document lifecycle status
  including `source_deleted`, and the `config jsonb` invariant of **never
  storing secrets**.

## 1. Ownership and permissions

Three distinct tiers — do not conflate them:

| Tier | Who | What they get |
| --- | --- | --- |
| **Manage** | source owner + admins | edit config, rotate credential, trigger sync, pause/resume, delete, share |
| **Discover** | every authenticated user | sees the source's `display_name`, `description`, kind, and owner — nothing else |
| **Read content** | users/groups the source is shared with | documents from the source surface in their search results |

Discoverability with content isolation is the point: a user can find that a
source exists and know who to ask for access, without seeing a single
document from it.

Schema:

```sql
alter table source_connections
  add column owner_user_id text,                 -- null = system/admin-created global source
  add column created_by text not null default 'system',
  add column description text not null default '';
```

- Management checks: `owner_user_id == caller` or caller is admin.
- Content read access reuses the existing machinery — no new visibility
  concept. A user-created source defaults to **owner-only reading**
  (`source_acl_snapshots.allowed_users` already supports per-user grants).
  Sharing = the owner picks a KB group they belong to (`reader_group`) and/or
  grants individual users. ~~The access-request flow itself stays manual in
  P0~~ **Access requests are implemented (2026-12-31):** `POST
  /api/sources/{id}/access-requests` from the discover tier; the owner/admin
  approves or denies from the /sources page (`POST
  /api/access-requests/{id}/approve|deny`, the requester can withdraw with
  `DELETE`). Approval appends the requester to `allowed_users` **and
  backfills existing `source_acl_snapshots` in the same transaction**, so
  access is immediate — no waiting for the next sync.
- **Dedupe (decided):** sources are deduplicated by `(kind, canonical URL)`.
  Adding an existing repo/space returns the existing source with a
  "request access from owner/admin" hint instead of silently burning
  duplicate embedding/summary compute.

## 2. Credentials

The `config jsonb` never-secrets invariant stays. New table:

```sql
create table source_secrets (
  source_connection_id uuid primary key references source_connections(id) on delete cascade,
  kind text not null,              -- github_pat, confluence_basic, ...
  ciphertext bytea not null,       -- encrypted with server-side KB_SECRET_KEY
  updated_at timestamptz not null default now()
);
```

- A user adding a private repo pastes a read-only PAT once; the sync worker
  resolves credentials per source. The global `KB_GITHUB_TOKEN` becomes the
  fallback for admin-created sources without their own secret.
- Secret values are write-only over the API: set/replace, never read back.

## 3. Stats and sync observability

New table recording every sync run:

```sql
create table source_sync_runs (
  id uuid primary key default gen_random_uuid(),
  source_connection_id uuid not null references source_connections(id) on delete cascade,
  started_at timestamptz not null default now(),
  finished_at timestamptz,
  status text not null default 'running',   -- running/success/error
  added int not null default 0, updated int not null default 0,
  deleted int not null default 0, unchanged int not null default 0,
  error text
);
```

`GET /api/sources` (users: sources they manage or can read; admins: all)
returns per source:

- **documents** by lifecycle status (active/deprecated/…)
- **indexing progress**: share of documents whose chunks+embeddings are
  current (`indexed_version` matches)
- **last sync**: time, source version (commit SHA), and the latest run's
  added/updated/deleted counts and error
- **summary coverage**: fresh entries in `document_summary_index` vs total
  (stale ones flagged separately; the stale-drop mechanism already detects
  them)

`GET /api/sources/{id}/runs` lists run history for troubleshooting.
The discover listing (§1) deliberately exposes only name/description/owner —
no stats — to users without read access.

## 4. Connector roadmap

| Connector | Plan |
| --- | --- |
| **GitHub** | Done; extend with per-source credentials (§2) |
| **Confluence** | **Done (P1, 2026-12-31).** Space → pages via CQL, incremental on `lastmodified`; storage-format XHTML rendered to markdown (`StorageToMarkdown`); deletion sweep against the full page-ID listing; credential = email + API token (basic auth) in `source_secrets` (`confluence_basic`), global fallback `KB_CONFLUENCE_EMAIL`/`KB_CONFLUENCE_API_TOKEN` |
| **Push ingestion API** | **Done (P1, 2026-12-31).** Source kind `push` + `POST /api/sources/{id}/ingest` upserts a document by `external_id` with markdown + metadata (`"deleted":true` retires it). Content-hash skip, draft→publish, revive from `source_deleted`, same ACL/sharing rules as GitHub sources. One API covers the long tail — Obsidian (community plugin), Notion export scripts, CI push jobs — without building N connectors |
| **Obsidian** | **No dedicated connector.** A vault in git (the common obsidian-git setup) is already served by the GitHub connector; anything else uses the push API |
| **Google Docs** | **P2, heaviest.** Requires OAuth 2.0 user consent with refresh-token storage/rotation (a service account cannot see user docs without domain-wide delegation). Source unit = Drive folder; Docs exported to markdown via the Drive export API. Build only when actually demanded |

## 5. Additional decisions

1. **Delete semantics**: deleting a source soft-deletes its documents
   (`source_deleted`; retrieval stops immediately) by default, with an
   optional async purge that removes chunks/embeddings/summaries to reclaim
   storage.
2. **Quotas** (**implemented 2026-12-31**): max sources per user
   (`KB_MAX_SOURCES_PER_USER`, default 20, enforced on create for non-admins)
   and max documents per source (`KB_MAX_DOCUMENTS_PER_SOURCE`, default 5000,
   enforced at ingest/sync — new documents over the cap fail, updates still
   apply). `0` disables either limit.
3. **Pause/resume** (**implemented 2026-12-31**): `POST
   /api/sources/{id}/status` with `{"status":"paused"|"active"}` plus a
   pause/resume button on the /sources page. Pausing stops syncing (the
   loaders already skip `paused`) and push ingestion; retrieval keeps
   working.
4. **Webhook sync** (**implemented 2026-12-31**): `POST
   /api/webhooks/github` verifies `X-Hub-Signature-256` against
   `KB_GITHUB_WEBHOOK_SECRET` (unset = endpoint disabled) and, on `push`
   events, asynchronously syncs every live source whose repo and tracked
   branch match (paused sources and other branches are skipped; unknown
   repos get 202 so GitHub does not retry). Runs land in
   `source_sync_runs` like any other sync.
5. **ACL reconciliation boundary**: automatically mirroring a repo's actual
   collaborators into `reader_group` is deep water (GitHub org/team
   nesting). v1 keeps the mapping manual, but the source page warns that
   `reader_group` may drift from the repository's real permissions.

## Phasing

- **P0 (decided, full scope):** ownership + user source CRUD +
  `source_secrets` + stats endpoint + `source_sync_runs`.
- **P1 (done 2026-12-31):** Confluence connector + push ingestion API.
- **Unphased hardening (done 2026-12-31):** quotas + pause/resume (§5.2–5.3).
- **P2:** webhook sync done 2026-12-31 (§5.4); access-request workflow done
  2026-12-31 (§1); Google Docs OAuth remains — build only when actually
  demanded.
