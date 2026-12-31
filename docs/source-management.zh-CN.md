[English](source-management.md) | **中文**

# 源管理设计

状态：**P0 已实施 2026-12-31**（迁移 `0006_source_ownership.sql`、`/api/sources*` 端点、`/sources` 页面）；**P1 已实施 2026-12-31**——推送式 ingestion API（迁移 `0007_push_source.sql`，kind `push`，`POST /api/sources/push` + `POST /api/sources/{id}/ingest`）与 Confluence 连接器（`internal/confluencesource`：CQL `lastmodified` 增量、storage-format→markdown、basic-auth 凭证存 `source_secrets`，kind `confluence_basic`）。
取代 MVP 的"仅 admin 管理源"模型。相关文档：
[askqu-design.md](askqu-design.zh-CN.md)（总体设计、ACL 求值）、
[summary-design.md](summary-design.zh-CN.md)（统计口径涉及的摘要流水线）。

## 现状（截至本文撰写时）

- `source_connections`（`kind` 为 `github`/`confluence`/`native`）只能由
  admin 通过 `/api/admin/sources` 管理；没有 owner 字段。
- GitHub 连接器已完整（tarball 增量同步、frontmatter、include/exclude、
  owner/default/reader 三组）。Confluence 仅在 schema 里留了 `kind`。
  凭证是单个全局 `KB_GITHUB_TOKEN`。
- 源级统计只有文档数、最后 commit、`last_synced_at`。
- 可复用的现有地基：`documents.owner_type/owner_id`、
  `source_acl_snapshots.allowed_users`、每源的
  `owner_group`/`default_group`/`reader_group`、含 `source_deleted` 的
  文档生命周期，以及 **`config jsonb` 永不存密** 的不变量。

## 1. 所有权与权限

三个层级严格分开，不得混用：

| 层级 | 谁 | 得到什么 |
| --- | --- | --- |
| **管理** | 源 owner + admin | 改配置、轮换凭证、触发同步、暂停/恢复、删除、共享 |
| **发现** | 每个登录用户 | 只能看到源的 `display_name`、`description`、kind 和 owner——仅此而已 |
| **读内容** | 被共享到的用户/组 | 该源文档出现在其搜索结果中 |

要点是"可发现但内容隔离"：用户能知道某个源存在、该找谁要权限，
但看不到其中任何一篇文档。

Schema：

```sql
alter table source_connections
  add column owner_user_id text,                 -- null = 系统/admin 建的全局源
  add column created_by text not null default 'system',
  add column description text not null default '';
```

- 管理权判定：`owner_user_id == 调用者` 或调用者是 admin。
- 内容阅读权复用现有机制，**不引入新的可见性概念**。用户建的源默认
  **仅 owner 可读**（`source_acl_snapshots.allowed_users` 已支持按用户
  放行）。共享 = owner 选一个自己所在的 KB 组（`reader_group`）和/或
  逐个授权用户。~~申请权限的流程本身在 P0 保持线下~~ **访问申请已
  实现（2026-12-31）**：发现层用户调用 `POST
  /api/sources/{id}/access-requests` 申请；owner/admin 在 /sources 页
  批准或拒绝（`POST /api/access-requests/{id}/approve|deny`，申请人
  可 `DELETE` 撤回）。批准在同一事务里把申请人加入 `allowed_users`
  **并回填现有 `source_acl_snapshots`**，权限立即生效，无需等下次
  同步。
- **去重（已定）**：按 `(kind, 规范化 URL)` 去重。添加已存在的
  repo/space 时返回已有源并提示"向 owner/admin 申请权限"，而不是
  悄悄重复烧 embedding/摘要算力。

## 2. 凭证

`config jsonb` 永不存密的不变量保持不变。新表：

```sql
create table source_secrets (
  source_connection_id uuid primary key references source_connections(id) on delete cascade,
  kind text not null,              -- github_pat, confluence_basic, ...
  ciphertext bytea not null,       -- 用服务端 KB_SECRET_KEY 加密
  updated_at timestamptz not null default now()
);
```

- 用户添加私有 repo 时贴一次只读 PAT；同步 worker 按源解析凭证。
  全局 `KB_GITHUB_TOKEN` 降级为"admin 建的、没配自己凭证的源"的兜底。
- 凭证值在 API 上只写不读：可设置/替换，永不回显。

## 3. 统计与同步可观测性

新表记录每一次同步运行：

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

`GET /api/sources`（用户：自己管理的或可读的源；admin：全部）每个源返回：

- **文档数**（按生命周期 status 分：active/deprecated/…）
- **录入进度**：chunks+embedding 与当前版本一致（`indexed_version`
  匹配）的文档占比
- **最新同步**：时间 + 源版本（commit SHA）+ 最近一次 run 的
  added/updated/deleted 计数与错误
- **summary 覆盖**：`document_summary_index` 中新鲜摘要 / 文档总数
  （stale 的单独标出；stale-drop 机制已能识别）

`GET /api/sources/{id}/runs` 返回历史 run 列表供排障。
发现列表（§1）对无阅读权的用户刻意只暴露名字/描述/owner——不给统计。

## 4. 连接器路线

| 连接器 | 计划 |
| --- | --- |
| **GitHub** | 已完成；按 §2 扩展 per-source 凭证 |
| **Confluence** | **已完成（P1，2026-12-31）。** CQL 拉取 space 下全部 page，`lastmodified` 增量；storage format XHTML 转 markdown（`StorageToMarkdown`）；按全量 page-ID 列表做删除扫描；凭证 = email + API token（basic auth）入 `source_secrets`（`confluence_basic`），全局回退 `KB_CONFLUENCE_EMAIL`/`KB_CONFLUENCE_API_TOKEN` |
| **推送 ingestion API** | **已完成（P1，2026-12-31）。** 源 kind `push` + `POST /api/sources/{id}/ingest` 按 `external_id` upsert 文档（markdown + 元数据；`"deleted":true` 删除）。内容哈希跳过、草稿自动发布、`source_deleted` 复活，ACL/共享规则与 GitHub 源一致。一个 API 覆盖长尾——Obsidian（社区插件）、Notion 导出脚本、CI 定时推送——不用写 N 个连接器 |
| **Obsidian** | **不写专用连接器。** vault 在 git 里（obsidian-git 是常见配置）已被 GitHub 连接器覆盖；其他情况走推送 API |
| **Google Docs** | **P2，最重。** 必须 OAuth 2.0 用户授权 + refresh token 存储/轮换（service account 看不到用户文档，除非域级委派）。源单位 = Drive 文件夹，Docs 经 Drive export API 转 markdown。真有需求再做 |

## 5. 其他决策

1. **删除语义**：删源默认软删文档（`source_deleted`，检索立即停止），
   可选异步 purge（清 chunks/embeddings/summaries，回收存储）。
2. **配额**（**已实现 2026-12-31**）：每用户最大源数
   （`KB_MAX_SOURCES_PER_USER`，默认 20，非 admin 建源时校验）与每源
   最大文档数（`KB_MAX_DOCUMENTS_PER_SOURCE`，默认 5000，ingest/同步时
   校验——超限只挡新文档，已有文档照常更新）。`0` 表示不限制。
3. **暂停/恢复**（**已实现 2026-12-31**）：`POST
   /api/sources/{id}/status`（`{"status":"paused"|"active"}`）加 /sources
   页面的暂停/恢复按钮。暂停后同步（loader 本就跳过 `paused`）与推送
   ingest 停止，已导入内容照常可检索。
4. **Webhook 同步**（**已实现 2026-12-31**）：`POST /api/webhooks/github`
   用 `KB_GITHUB_WEBHOOK_SECRET` 校验 `X-Hub-Signature-256`（未配置则端点
   关闭）；收到 `push` 事件后异步同步仓库与分支都匹配的存活源（暂停的源
   与其他分支跳过；未知仓库返回 202 以免 GitHub 重试）。同步运行照常
   记入 `source_sync_runs`。
5. **ACL reconciliation 边界**：自动把 repo 实际协作者镜像进
   `reader_group` 是深水区（GitHub org/team 嵌套）。v1 保持手动映射，
   但源页面提示"reader_group 与 repo 实际权限可能漂移"。

## 分期

- **P0（已定，全量）**：所有权 + 用户源 CRUD + `source_secrets` +
  统计端点 + `source_sync_runs`。
- **P1（已完成 2026-12-31）**：Confluence 连接器 + 推送 ingestion API。
- **未分期加固（已完成 2026-12-31）**：配额 + 暂停/恢复（§5.2–5.3）。
- **P2**：webhook 同步已完成 2026-12-31（§5.4）；访问申请流已完成
  2026-12-31（§1）；Google Docs OAuth 保留，确有需求时再建。
