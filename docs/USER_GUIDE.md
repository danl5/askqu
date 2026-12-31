**English** | [中文](USER_GUIDE.zh-CN.md)

# AskQu User Guide

This guide is for members who search, read, and write documents in the knowledge base. For deployment and administration, see the [admin guide](ADMIN_GUIDE.md).
Screenshots come from a local Compose example environment and are for illustration only.

## 1. Access and login

- Web: `http://<kb-host>:8080/`
- REST API: `/api/...` at the same address
- Agent MCP: `http://<kb-host>:8080/mcp` (Streamable HTTP)

Sign-in methods:

1. **Username and password**: a fresh deployment's default admin is `admin` / `admin`. On first login you are required to immediately set a new password of at least 8 characters; you cannot enter the workspace before changing it.
2. **Personal access token**: paste a `kb_...` token on the login page. An administrator can also create a token for you.
3. On a local dev environment with `KB_DEV_AUTH=1`, you can log in with a dev identity (e.g. `alice`). This method must not be exposed to untrusted networks.

A token represents only you; permissions come from the KBGroups you currently belong to. Once revoked or expired, it stops working immediately.

After logging in, open "Account" from the left navigation to view your tokens, create new ones (shown only once), or revoke old ones. Administrators can issue tokens for you from the "Admin console".

The UI offers two themes: the default dark "Night Surge" and the light "Morning Light". Switch at the bottom of the left navigation; the choice is saved locally in the browser.

![Login page: three sign-in methods — username/password, access token, dev identity; default admin on first start is admin/admin](images/user-login.png)

![Account and access tokens page](images/user-account.png)

## 2. Search and reading

![Search home: search box on top, filters by type, domain, and tag below](images/user-search-home.png)

1. On the home page, enter natural language, an error code, a field name, or a path; optionally filter by document type, `domain`, `tag`.
2. Results are grouped by **document**, showing at most a few matching sections per document; `匹配原因` is the hint of `exact` / `semantic` / `both`.
3. Open a document to read it section by section. Documents imported from GitHub show an "Open source file" link.
4. Only `active` documents are searched by default; `deprecated` / `superseded` documents do not appear in normal search.
5. If there are no local results and an administrator has configured Glean, the page shows "Glean external results"; they are not part of the local knowledge base and are not written to the local index.
6. If the page shows `degraded`, only lexical retrieval completed (the embedding service is not configured or temporarily unavailable), and semantic recall may be missing.

Results provide evidence and sections only — no final answer is generated; open the matching sections and verify the original text before quoting.

![Search results page: matching documents, section anchors, snippets, and match reasons](images/user-search-results.png)

![Document detail page: body, metadata, tags, visibility, and governance actions](images/user-document-detail.png)

## 3. Creating and editing KB-native documents

1. Click "New document" on the home page.
2. Fill in the title, summary, document type, domain `domain`, audience `audience`, scope `applies_to`, and the Markdown body.
3. After saving, the document is a `draft`: visible only to its creator, owner, and admins, and not included in default search.
4. When everything looks right, click "Publish"; indexing completes before publishing, and the document becomes `active` only on success.
5. When you edit again, the page submits `lock_version` for optimistic locking; if someone else has already saved changes, you get a conflict prompt — refresh and redo your edits.
6. The owner / owner group / admin of a KB-native document can click "Delete" on the body page to delete it permanently (there is no recycle bin). GitHub-imported documents can only be deleted in the source system or marked expired in KB.

For GitHub-imported documents, GitHub is the source of truth for title and body; KB only allows editing governance metadata such as summary, type, domain, audience, scope, and visibility.

Administrators can batch-generate summaries for documents missing them from the "Summaries" tab of the admin console; generated results show an "AI summary" badge plus the model/generation time in search results and on the document detail page. After a human edits a summary, its source becomes human, and later default backfill jobs will not overwrite it.

![New KB-native document: fill in title, type, domain, audience, tags, and the Markdown body](images/user-new-document.png)

## 4. Metadata and tags

The discovery metadata you can set manually today:

- `doc_type`: `reference` / `howto` / `runbook` / `adr` / `faq` / `postmortem` / `note`
- `domain`: the domain, e.g. `compute`, `payments`
- `audience`: target readers, e.g. `sre`, `engineering`
- `applies_to`: applicable versions, environments, etc.
- `tags`: optional free-form labels, e.g. `retry`, `payments`; used for search filtering and display, automatically lowercased and deduplicated

Documents first imported from GitHub automatically get a set of default tags (from frontmatter/repo configuration, or path directories and title keywords); you can change them later under "Edit". A repo with no configuration at all can still produce tags like `runbook`, `payment`; they only help discovery and filtering and do not grant permissions.

`audience` is a hint, not a permission. Permissions are determined solely by document visibility (inherit / restricted).

On the create/edit page you can enter `tags` (comma-separated), or send `"tags":["retry"]` via `PATCH /api/docs/{id}` (requires `lock_version`). `tags` in a `PATCH` replaces the entire tag list; omitting it leaves the field unchanged. Editing tags on an imported document does not modify the source file, and later GitHub syncs do not overwrite edited control-plane metadata.

## 5. Visibility, owners, and lifecycle

- `inherit`: inherits the default visible groups of the owning space (usually `all-employees`).
- `restricted`: visible only to the listed KBGroups / users; it is not unioned with the default groups.
- Only the owner, owner group members, or admins can modify visibility and metadata.
- A document can be transferred to a KBGroup in the "Governance" panel, or marked expired / re-enabled.
- **Review schedule**: the Governance panel sets a freshness policy (evergreen / review on signal / scheduled review) and a next review date; due documents appear in the sidebar "待办" (`/workspace`) with a one-click "标记已复核". "待办" also lists documents whose tags no human has ever confirmed (mostly machine tags from imports) — confirming stamps them as human-sourced. Both queues contain only documents you can manage.
- **Reader feedback**: every document page has a "反馈" card (visible to any reader) to flag content as wrong, outdated, wrong-perspective, or duplicate, with an optional comment. Reports land in the owner's "待办" queue ("读者反馈"), where they can be marked resolved.
- "待办" also surfaces **duplicate clusters** (active documents with byte-identical content — keep one, retire the rest) and, for admins, **ownerless documents** (owner user deactivated or owner group has zero members; transfer them from the Governance panel).
- `deprecated` documents no longer appear in search by default, but their records remain; KB-native documents can be permanently deleted from the body page — there is no recycle bin.

## 6. Connecting GitHub sources

The `/sources` page (sidebar "知识源") lets any signed-in user connect a GitHub repository:

- **Create**: paste the repo URL or `owner/repo`, optionally pick a branch, a reader KBGroup, individual readers, include/exclude path prefixes, and a per-source GitHub PAT (stored encrypted, write-only; requires the server to set `KB_SECRET_KEY`, otherwise the server-level token applies).
- **Ownership**: you own the sources you create; only you and admins can edit, sync, rotate the credential, or delete them. New sources are readable by you alone until you share them via a reader group or a user list.
- **Tiers**: "我的源" lists what you manage (with document/index/summary counters and the latest sync run), "共享给我" what others shared with you, "发现全部" every other source's name/description/owner so you can ask for access.
- **Access requests**: in "发现全部", click "申请访问" on a source (with an optional message) — the owner sees the request in their "访问申请" panel on the same page; approval adds you to the source's reader list and you can search its documents immediately. You can withdraw a pending request ("撤回"), and re-request after a denial.
- **Delete** is a soft delete: documents stop being searchable immediately, and re-adding the same repo revives the source.
- **Pause/resume**: "暂停" stops syncing (or ingestion, for push sources) while the imported documents stay searchable; "恢复" resumes.
- **Quotas**: the number of sources per user and documents per source are capped (defaults 20 / 5000; admins tune them via `KB_MAX_SOURCES_PER_USER` and `KB_MAX_DOCUMENTS_PER_SOURCE`). Over the limit you get `quota_exceeded` — delete an old source or ask an admin to raise it.
- Creating the same repo twice is rejected with a pointer to the existing source — ask its owner or an admin for access.
- **Confluence sources** ("Confluence" in the create form) import a whole space: base URL (e.g. `https://team.atlassian.net/wiki`) + space key, with an optional email + API token pair (write-only, stored encrypted; without it the server-level `KB_CONFLUENCE_EMAIL`/`KB_CONFLUENCE_API_TOKEN` applies). Sync is incremental on page modification time and retires documents whose pages disappeared; page labels become tags.
- **Push sources** ("推送 API" in the create form) accept documents over HTTP instead of pulling from GitHub — for Obsidian vaults, Notion exports, or CI jobs. After creating one, upsert documents with a personal token: `POST /api/sources/<id>/ingest` with `{"external_id": "notes/a.md", "title": "...", "markdown": "# ..."}` (idempotent per `external_id`; send `"deleted": true` to retire one). Sharing rules are the same as for GitHub sources.

## 7. Using MCP with agents

Configure the Streamable HTTP endpoint in your MCP client with your personal access token:

```json
// 例：~/.cursor/mcp.json（其他客户端见各自配置格式）
{
  "mcpServers": {
    "askqu": {
      "url": "http://<kb-host>:8080/mcp",
      "headers": { "Authorization": "Bearer kb_..." }
    }
  }
}
```

Tools:

- `kb_search`: search matching sections of visible documents;
- `kb_outline(doc_id)`: view a document's outline;
- `kb_read(doc_id, anchor)`: read the body of a section;
- `kb_list`: browse visible documents.

Every call is re-authorized as the current token user; no agent write API is provided.

**Install the usage-policy skill (recommended)**: copy [`skills/askqu/SKILL.md`](../skills/askqu/SKILL.md) from the repository into the agent's skills directory (e.g. `~/.cursor/skills/askqu/SKILL.md`). It teaches the agent the correct retrieval flow (search → outline → read to verify), how to interpret `relevance` hints, and the "say so when there is no answer" contract. It works without the skill, but the skill significantly reduces the misuse of "citing a vaguely related document to fabricate an answer". A Chinese version is at [`skills/askqu/SKILL.zh-CN.md`](../skills/askqu/SKILL.zh-CN.md) — install it as `SKILL.md` instead if your team works in Chinese.

## 8. FAQ

- **401**: the token is invalid, expired, or revoked; log in again or ask an administrator for a new token.
- **A document can't be found**: confirm it is `active` and that you are in the corresponding KBGroup or white-list.
- **Search shows degraded**: an administrator needs to check the embedding service; lexical results remain available.
- **Version conflict when saving an edit**: someone else saved first — refresh the page and redo your changes.
- **Unstable Chinese search quality**: the current lexical tokenization is basic and quality relies mainly on the dense channel; administrators can see the retrieval limitations in the admin guide.
