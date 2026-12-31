[English](ADMIN_GUIDE.md) | **中文**

# AskQu（问渠）管理员手册

本文面向部署、配置、导入与维护 AskQu（问渠）的人。普通使用见 [用户手册](USER_GUIDE.md)。

## 1. 快速启动（Docker Compose）

```bash
cp .env.example .env       # .env 已被 git 忽略
docker compose up -d --build
docker compose ps           # postgres / embedding healthy，api running
curl http://127.0.0.1:8080/healthz
```

Compose 内的连接：

- KB → `postgres:5432`
- KB → `http://embedding:8090/embed`
- 宿主机：`127.0.0.1:8080`（由 `KB_HTTP_BIND` / `KB_PORT` 控制）

首次启动 embedding 容器会下载 BGE-M3（约 2.3GB）到 `hf_cache` 卷，等待时间取决于网络。

![管理台：左侧导航进入，顶部概览 / 用户 / 组与成员 / GitHub 来源四个可点击标签](images/admin-console.png)

## 2. 第一位管理员与用户

全新数据库首次启动时会自动创建默认管理员 `admin`，初始密码 `admin`，并设置 `must_change_password=true`。用登录页“账号密码”登录后，必须先设置至少 8 个字符的新密码；改密前除 `GET /api/me` 和改密接口外，所有 API 都返回 403 `password_change_required`。改密后旧密码立即失效。`Bootstrap` 不会重置已经设置过的密码。

![首次登录强制改密页](images/admin-first-login.png)

本地开发模式（`KB_DEV_AUTH=1`）仍可直接用任意开发身份登录，但不要暴露到共享/公网环境。若需额外管理员或恢复用 Token，仍可使用镜像里的 `/kbadmin`：

```bash
docker compose exec api /kbadmin \
  -user admin -email admin@example.com -admin -groups compute,storage \
  -token-name bootstrap -token-days 30
```

raw token 只在输出出现一次，数据库只保存 SHA-256。之后可用管理员 Bearer Token：

```bash
curl -X POST http://127.0.0.1:8080/api/admin/users \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"id":"alice","email":"alice@example.com","groups":["compute"]}'
curl -X POST http://127.0.0.1:8080/api/admin/users/alice/tokens \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"name":"laptop","expires_in_days":30}'
```

首次密码登录 / 改密（浏览器会自动完成同样的流程）：

```bash
curl -X POST http://127.0.0.1:8080/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin"}'
curl -X POST http://127.0.0.1:8080/api/auth/change-password \
  -H 'Authorization: Bearer kb_…' -H 'Content-Type: application/json' \
  -d '{"current_password":"admin","new_password":"at-least-eight-chars"}'
```

管理员登录 Web 后，左侧导航会出现“管理台”（`/admin`）。管理台顶部是四个可点击标签，也支持直接访问 `/admin?tab=...`：

- “概览”：用户、组、来源和文档数；可点击统计卡片或快捷入口进入对应标签。
- “用户”：列出用户，创建用户并设置 KBGroup / admin；可为用户签发一次性显示的 30 天 Token。
- “组与成员”：创建 KBGroup，添加/移除组员；最后一个 `kb-admins` 成员不能通过 UI/API 移除（409）。
- “GitHub 来源”：查看来源状态/最近同步/文档数，编辑来源配置，触发“立即同步”和“重建全部索引”。

任何用户都能在左侧导航进入“账户”（`/account`）：列出自己的 Token、创建（30 天有效）并撤销。`POST /api/tokens`、`GET /api/tokens`、`DELETE /api/tokens/{id}` 仍可直接调用。`KBGroup` 成员关系变化影响下一次请求的授权。创建用户、签发 Token、读取管理员列表仍可用 CLI / 管理员 API。

## 3. GitHub 导入

### 在控制台配置来源（推荐）

管理台 → “GitHub 来源” → “添加 / 编辑 GitHub 来源”：

- 仓库 URL 或 `owner/repo`
- branch（留空取默认分支）
- space_name、domain
- owner_group、default_group
- reader_group（源 ACL；留空= `allow_all`）
- include / exclude 路径前缀
- default_tags、path_tag_rules（JSON）

保存后数据库 `source_connections.config` 会保留这些非秘密配置；点“保存并同步”立即从 DB 读取配置并同步。等价 API：

```bash
curl -X POST http://127.0.0.1:8080/api/admin/sources/github \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"repo_url":"https://github.com/acme/compute","owner_group":"compute","default_group":"all-employees","include":["docs/","README.md"]}'
```

访问仓库的凭据只来自服务端环境变量 `KB_GITHUB_TOKEN`（只读 Token，不入库、不在表单中）；未配置时只能访问公开仓库，管理台“GitHub 来源”会显示 Token 是否已配置。来源配置保存后无需重启；除手动“立即同步”外，服务每 30 分钟从数据库读取最新来源配置。

`KB_GITHUB_REPOS_JSON` 仅作为首次启动 bootstrap：只插入尚不存在的 repo，之后的控制台配置优先，不会被 env 覆盖。

在 `.env` 设置 bootstrap（可选）：

```dotenv
KB_GITHUB_TOKEN=<只读 Token>
KB_GITHUB_REPOS_JSON='[{"owner":"acme","repo":"compute","owner_group":"compute","space_name":"compute","domain":"compute"}]'
KB_GITHUB_SYNC_INTERVAL=30m
```

`owner_group`、`default_group` 等缺失的 KBGroup 会在保存/同步时自动创建。`reader_group` 不填时按 repo 可读 `allow_all` 处理；设置后源 ACL 限定到该组。

同步会读取默认分支的 tarball、解析 `.md`/`.mdx`、按内容 hash 幂等 upsert；文件删除变 `source_deleted`，错误时本轮不推进 cursor。同步在启动时及周期巡检触发；管理员可在管理台“GitHub 来源”查看 `source_connections.last_synced_at` / 最近错误状态 / cursor commit，并点击“立即同步”。如需 push 触发同步：设置 `KB_GITHUB_WEBHOOK_SECRET`，并在 GitHub（仓库或组织）添加指向 `POST /api/webhooks/github` 的 webhook，使用该 secret、content type `application/json`、仅订阅 push 事件——匹配的源会在 push 后立即同步（暂停的源与未跟踪的分支会跳过）。

### 元数据默认值（当前实现）

- `doc_type`：frontmatter `type` 若为支持类型 → 匹配的 `path_tag_rules.doc_type` → 路径提示（`adr`/`runbooks`/`faq`/`how-to`/`postmortem`/`reference`/`decisions`）→ `note`。
- `domain`：frontmatter `domain` 优先；否则取 repo 配置的 `domain`；repo 配置未填时 `Normalize` 会用 repo 名。
- `audience`、`applies_to`：frontmatter 对应字段，默认空。
- `tags`：frontmatter 的 `tags` 数组 → （repo `default_tags` 与匹配 `path_tag_rules[].tags` 的并集）→ 内置默认（有意义目录段 + 标题关键词）。没有任何来源时为空。手工编辑或 `PATCH` 设置 `source=human`，导入 seed 设置 `source=import`。
- `title`：frontmatter `title` → 正文 H1 → 文件名；`summary`：frontmatter `summary`，没有则为空。
- frontmatter 只在**首次导入**作为 seed。之后同步只更新标题/正文/版本/来源 ACL 等；控制面修改过的元数据、owner、可见性不会被覆盖（标题仍以源为准）。

### 标签（tags）

- 当前标签是单一名词表（`namespace=generic`），不参与 ACL。`domain`、`audience`、`applies_to` 仍是独立元数据，不等于 tag。
- 默认值来自：frontmatter `tags` → repo 配置 `default_tags` + 匹配的 `path_tag_rules` → 内置路径目录/标题关键词（确定性）。不会调用 LLM。
- 内置规则示例：`docs/runbooks/payment-retry.md` 会得到 `doc_type=runbook`、tags 包含 `runbook`、`payment`、`retry`；`docs/adr/0007-storage.md` 会得到 `doc_type=adr`、tags 以 `adr` 开头。`docs/`、`documentation/` 等泛目录不生成 tag；`readme`/`index` 等泛名跳过。
- 标题关键词最多 4 个，过滤常见英文停用词与管理类词（runbook/guide/faq 等）；中文标题当前主要依赖路径和人工编辑。`path_tag_rules` 是最确定的适配方式：`{"prefix":"docs/adr/","tags":["architecture"],"doc_type":"adr"}`。
- 标签不会拼到 chunk 的检索文本里（实测会损害 section 命中）；它们用于展示、过滤和人工发现，不会代替语义检索。
- 人工编辑 `tags` 仍会整体替换该文档现有标签；默认只在首次导入时 seed，后续同步不覆盖人工值。
- 用户可在新建/编辑页输入逗号分隔 tags，或 `PATCH /api/docs/{id}` 传 `tags` 数组；保存时会 trim、转小写、去重，并替换该文档现有标签。`lock_version` 仍需正确。
- 搜索页可按类型、`domain`、`tag` 过滤；HTTP 搜索支持 `doc_type`、`domain`、`audience`、`applies_to`、`tag`。过滤只能缩小已授权的候选集，不会改变 ACL。
- frontmatter/tags seed 仅在首次导入时写入；之后同步不会覆盖人工标签。修改过的 tags 在文档详情显示为 `#tag`。
- 目前没有标签管理页、同义词/合并、建议队列或 namespace 管理；这些不是 1.0 试用范围。

检索相似度阈值：`KB_DENSE_MIN_SCORE` 默认 0.50（BGE-M3 校准值），低于阈值的 dense 候选会被丢弃，避免无答案问题返回任意 neighbor。设 0 可关闭阈值做对比；换 embedding 模型后需用 `eval/BASELINE.md` 重新校准。

## 4. Embedding：本地或外接 API

### 本地 BGE-M3（Compose 默认）

`embedding` 服务使用 `BAAI/bge-m3`（1024 维，归一化）。`tools/embed_server.py` 可单独运行：

```bash
python3 tools/embed_server.py --port 8090 --device mps --max-batch 64
```

Compose 默认把 embedding 限到 4 CPU / 4 线程、`--max-batch 32`，给同机摘要模型留 CPU；直接运行 `embed_server.py` 的示例不受这个限制。

### 外接 OpenAI-compatible API

设置 `KB_EMBEDDING_MODE=openai`、`KB_EMBEDDING_URL`（base URL 或完整 endpoint）、`KB_EMBEDDING_MODEL`、`KB_EMBEDDING_API_KEY`、`KB_EMBEDDING_DIM=1024`。请求形如标准 `/embeddings` 的 `model/input/dimensions`；`KB_EMBEDDING_SEND_DIMENSIONS=0` 可不传 dimensions。当前 `vector` 列固定为 1024 维，模型输出必须匹配。

Compose 下改用外接时：`docker compose stop embedding`，确保 `.env` 已改好，然后 `docker compose up -d postgres && docker compose up -d --no-deps --build api`。不要再跑会拉起本地 embedding 的完整 `docker compose up -d`。

### 切换模型后重建索引

不同 embedding 模型不能共用向量空间。切换 provider/model 后停止写入并执行：

```bash
docker compose exec api /kbreindex
# 或单篇
docker compose exec api /kbreindex -doc <uuid>
```

命令会重新切块并替换 chunks/embeddings（保留文档版本和 ACL）。切换期间旧向量可能暂时无法命中新模型，请在维护窗口执行并验证检索。

## 5. 批量生成摘要

Docker Compose 本地环境默认把两个模型一起托管：`embedding` 用 BGE-M3，`summary-model` 用 llama.cpp + Qwen3.5-4B Q4_K_M。一次性容器 `summary-model-download` 会从 Hugging Face 下载 Qwen3.5-4B Q4_K_M GGUF（约 2.74GB）到 `summary_models` 卷并验证 sha256，成功后 `summary-model` 才启动；`kb` 的 `KB_SUMMARY_LLM_BASE_URL` 默认指向 `http://summary-model:8080/v1`。纯后端/外部部署未设置 `KB_SUMMARY_LLM_BASE_URL` / `KB_SUMMARY_LLM_MODEL` 时仍默认关闭。

本地完整双模型验收可直接运行 `bash tools/smoke_models.sh`（等待下载完成，验证 BGE-M3 `/embed` 返回 1024 维，验证 Qwen `/v1/chat/completions` 返回非空摘要且没有 `reasoning_content`）。首次启动查看：

```bash
docker compose ps              # 等 summary-model healthy；summary-model-download 应 exited 0
docker compose logs -f summary-model
```

当前 Compose 默认参数按 10 vCPU / 8GB Docker VM 调过，避免两个模型同时吃满内存/CPU：

```text
KB_SUMMARY_CTX_SIZE=8192          KB_SUMMARY_PARALLEL=1
KB_SUMMARY_THREADS=6              KB_SUMMARY_THREADS_BATCH=6
KB_SUMMARY_BATCH_SIZE=1024        KB_SUMMARY_UBATCH_SIZE=256
KB_SUMMARY_CACHE_RAM=256          KB_SUMMARY_CTX_CHECKPOINTS=0
KB_SUMMARY_CPUS=6                 KB_SUMMARY_CONCURRENCY=1
KB_EMBEDDING_THREADS=4            KB_EMBEDDING_CPUS=4
KB_EMBEDDING_MAX_BATCH=32
```

如果换更大的机器，提升 `KB_SUMMARY_THREADS` 时也要提升 `KB_SUMMARY_CPUS`，并给在线 embedding/API 留 4–6 核。`KB_SUMMARY_PARALLEL` 和 `KB_SUMMARY_CONCURRENCY` 要一起考虑；本地先用 1，避免 KV slot 平分 8192 ctx 后单篇 prompt 放不下。`summary-model` 还关闭了 webui 和 thinking，`--cache-ram 256` 限制 prompt cache 内存。

本机 16GB M4、Docker VM 10 CPU / 7.65GiB 可用内存实测：两模型 healthy 且常驻时 `docker stats` 约 embedding 1.5GiB + summary 3.1GiB（embedding 请求峰值约 2.7GiB，总和仍低于 7.65GiB）；Qwen 首次冷加载约 30s、重载约 6s。用 `docs/summary-design.md` 这类 9.5k 字符文档做真实 job：发布索引约 17s，prompt 1746 tokens 的 prefill 21.98s（79.45 tok/s），生成 75 tokens 4.07s（17.95 tok/s），模型总耗时 26.04s、job 28.2s，生成 117 字摘要并写入 L0 索引，搜索 `channels` 出现 `summary`。

### 外部 OpenAI-compatible summary API

摘要不限定本地 Qwen：把下面这组 env 指向管理员批准的 OpenAI-compatible `/chat/completions`（云模型或公司网关），重启 kb 即可；摘要 prompt、队列、来源/hash 审计与本地模式完全一致。`KB_SUMMARY_LLM_BASE_URL` 可以是 `/v1` base 或完整 endpoint。

```bash
KB_SUMMARY_LLM_BASE_URL=https://api.example.com/v1
KB_SUMMARY_LLM_MODEL=external-chat-model
KB_SUMMARY_LLM_API_KEY=...
KB_SUMMARY_THINKING_OFF=0   # 外部泛用 API 不接受 Qwen 专有 chat_template_kwargs 时设为 0
```

- 本地 Qwen 模式必须保持 `KB_SUMMARY_THINKING_OFF=1`；外部模型不需要 Qwen thinking 参数时设为 `0`，否则可能因未知字段返回 400。
- 其它通用选项：`KB_SUMMARY_LLM_API_KEY`、`KB_SUMMARY_CONCURRENCY=1`、`KB_SUMMARY_TIMEOUT`、`KB_SUMMARY_MAX_INPUT_TOKENS`、`KB_SUMMARY_MAX_OUTPUT_TOKENS`。不配置 URL/模型则 worker 关闭，不自动回退外部。
- 外部 API 会接收文档标题与摘录，属于数据出域决定；只用管理员批准的服务。密钥只放 env/Secret，不要写入 ConfigMap、日志或数据库。
- 本地服务建议 16 vCPU / 32GB RAM 起步、embedding 与摘要独立、worker 并发 1–2；外部 API 模型按供应商的上下文/速度设置 `KB_SUMMARY_TIMEOUT` 与输出上限。管理台 → **摘要** 会显示当前模型名；若显示“未配置”，检查 env 是否注入 kb 容器并重启。
- Embedding 与 summary 可独立选择本地/外部（Embedding 见 §4：`KB_EMBEDDING_MODE=openai` + `KB_EMBEDDING_URL/MODEL/API_KEY`；本地用 `http`）。同一索引里 chunk 与 summary 必须用同一个 embedding 模型与 1024 维；summary 用哪个模型不影响 embedding 索引。

管理台 → **摘要** → 选择来源范围（可选）/ domain（可选）→ **开始批量生成摘要**。任务异步运行并自动刷新进度；可取消，失败项可重试。默认只选择 `coalesce(btrim(summary),'')=''` 且非 `source_deleted` 的文档。已有摘要、frontmatter 摘要和 `summary_source='llm'` 的 stale 摘要都不在默认范围；同一文档不能同时处于两个 queued/running 任务项。

来源追踪：LLM 结果写 `summary_source='llm'`、`summary_model`、`summary_generated_at`、`summary_input_hash`、`summary_prompt_version`。人工在编辑页改 summary 后变成 `human`；下一次默认任务不会覆盖。`summary_source='llm'` 但 hash 与当前 title+content 不一致是 stale（不是 missing）。

等价 API：

```text
GET  /api/admin/summaries
POST /api/admin/summaries/jobs        {"source_id": "<uuid, 可空>", "domain": "可空"}
GET  /api/admin/summaries/jobs/{id}
POST /api/admin/summaries/jobs/{id}/cancel
POST /api/admin/summaries/jobs/{id}/retry-failed
```

`POST /jobs` 在模型未配置时返回 `503 summary_disabled`。worker 使用 PostgreSQL `FOR UPDATE SKIP LOCKED`、5 分钟租约、最多 3 次尝试和退避；进程重启会回收过期租约。摘要另建文档级 `document_summary_index`（BGE-M3 1024 维向量 + FTS）；检索响应 `channels` 中出现 `summary` 表示它参与了 RRF。查看设计依据见 [summary-design.md](summary-design.md)。

## 6. 运行与维护

- 日志：`docker compose logs -f api`；健康检查：`GET /healthz`。
- `docker compose down` 保留 `pgdata` / `hf_cache` / `summary_models`；`down -v` 会清空数据库和两个模型的缓存（重新下载 Qwen 约 2.74GB）。
- 备份：`docker compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB"' > api-backup.sql`（恢复前停止 api，用 `psql` 导入）。
- 修改 Go 代码后：`docker compose up -d --build api`；改前端后先 `cd web && npm run build`。
- 文档删除：**KB 原生文档**的 owner / owner group / admin 可在正文页点“删除”，永久删除文档、版本、chunks 和 embedding；没有回收站。GitHub 导入文档不能从 KB 硬删除（源同步会再导入），请把状态标为 `deprecated`/`superseded` 或在源仓库删除。管理员页有“重建全部索引”；单篇可用 CLI `/kbreindex -doc <id>`；`POST /api/admin/reindex` 和 `/admin` 的“立即同步”均可使用。
- 中文词法通道使用 PostgreSQL `simple` 配置，分词较基础；中文查询质量目前主要依赖语义通道。
- **检索质量**：每次搜索都会写入 `query_logs`（principal、查询词、结果 id、延迟）。管理后台「质量」页（`/admin?tab=quality`，后端 `GET /api/admin/quality`）展示 7/30 天无结果率、30 天高频查询和最近无结果样本——这是知识覆盖缺口的核心信号。**隐私**：查询日志包含用户 id 和原始查询词，仅 admin 可读；大规模推广前应制定保留/脱敏策略（设计文档建议 30–90 天）。
- **审计导出**：`GET /api/admin/audit?format=csv&since=YYYY-MM-DD`（仅 admin；不带 `format=csv` 返回 JSON，默认窗口 30 天，上限 1 万行）导出审计轨迹——owner 转移、生命周期变更、复核计划、访问授权、反馈处理等。「质量」页有「导出审计 CSV」按钮。
- 当前不支持 Okta OIDC、100 QPS 任意查询、HA/K8s 集群验收；这些不属于第一版 1.0 的个人项目试用范围。
