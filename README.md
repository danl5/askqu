![AskQu 问渠](docs/images/askqu-logo.svg)

# AskQu · 问渠

> 问渠那得清如许？为有源头活水来。

AskQu（问渠）是“团队大脑”第一阶段：一个可被不同 Agent 和团队成员共同使用、权限可信、由 owner 治理的共享知识库。

名字取自朱熹《观书有感》：知识之所以清澈、常新，不是因为静态收藏，而是因为有可信的源头、可追溯的版本和持续流动的更新。

完整设计见 [docs/askqu-design.md](docs/askqu-design.md)（v0.4，已吸收三轮评审）。
最新验收结论见 [docs/mvp-acceptance.md](docs/mvp-acceptance.md)；负载测试数据见 [loadtest/README.md](loadtest/README.md)。
带界面截图的 [用户手册](docs/USER_GUIDE.md) 与 [管理员手册](docs/ADMIN_GUIDE.md) 可直接作为使用参照。

## 当前状态

设计已取消所有阻塞性问题，已实现可试用的 v1.0 MVP 候选：

- Go 项目骨架；
- 领域模型与授权求值：`source ACL ∩ KB policy`、`restricted` 覆盖默认 ACL、fail-closed、admin superuser、draft 可见性（`internal/domain`）；
- 精确 token 提取与 RRF 融合、按文档聚合（`internal/search`）；
- PostgreSQL schema migration：`0001_init.sql`（文档/版本/ACL/owner、KBGroup、全文 GIN、audit、outbox）与独立的 `0002_embeddings.sql`（pgvector HNSW）；
- 存储层：migration runner、身份/KBGroup 解析、ACL 读取与 `AuthorizeGet`、原生文档 draft/发布、可见性更新、审计与 outbox 写入（`internal/store`）。
- HTTP API server（`internal/httpapi`，`cmd/kb`）：dev auth、`GET /api/me`、文档列表/详情、KB 原生文档创建、发布、文档级可见性更新。
- 检索链路：Markdown heading-aware chunker、索引重建（原子替换 chunks + embeddings）、PostgreSQL 全文检索、pgvector dense 检索、RRF 融合、`GET/POST /api/search`。
- GitHub connector：只读 GitHub REST API + tarball 导入 Markdown/MDX；frontmatter seed 元数据；首次/更新/删除/游标语义；source ACL 快照（`allow_all` 或 `reader_group`）；启动时同步并每 30 分钟 reconcile。
- MCP server（`internal/mcpserver`）：Streamable HTTP，端点 `/mcp`；工具 `kb_search`、`kb_outline`、`kb_read`、`kb_list`；每次调用按 HTTP 身份求值 ACL，只读。
- Web UI（`web/`，React + TypeScript + Vite）：搜索、文档列表、文档详情、新建/编辑 KB 原生文档、发布、可见性、标签/领域/受众/适用范围、开发身份切换；生产构建内嵌进 Go 二进制。
- Glean 基础兜底：本地 0 结果时使用 Glean Client API 搜索；用户级身份通过 `X-Glean-ActAs`；结果标记为外部来源、不写本地索引。
- 评测 harness：`cmd/kbeval` + `internal/eval`，按 bucket 统计 Hit/Recall/MRR/nDCG/section hit/leak/no-answer，并支持权限泄漏门禁。
- 本地语义检索：`tools/embed_server.py` 运行真实 `BAAI/bge-m3`（1024 维，归一化）；Go `HTTPEmbedder` 调用内部 embedding 服务；pgvector HNSW + 两通道 RRF 已实际验证。

尚未实现：Okta OIDC / 标准 MCP OAuth 动态客户端流程（目前有 dev header 身份 + per-user personal access token）、任意 hybrid 查询的 100 QPS 容量（201 docs 冷路径约 53 QPS，热缓存约 98 QPS）、完整自动化 E2E 回归。

## Docker Compose 本地启动

需要 Docker Engine + Compose v2。Compose 会通过内部 DNS 互访启动 API、PostgreSQL 和两个模型服务（另有一个一次性模型下载器）：

```
宿主机 :8080 ──▶ kb (Go API + Web UI) ──▶ postgres:5432   (pgvector/pgvector:pg16)
                                       ├─▶ embedding:8090 (BAAI/bge-m3, HTTP)
                                       └─▶ summary-model:8080 (Qwen3.5-4B Q4_K_M, llama.cpp /v1)
```

```bash
cp .env.example .env            # local defaults; .env is git-ignored
docker compose build
docker compose up -d
docker compose ps
curl http://127.0.0.1:8080/healthz
```

- 浏览器打开 <http://127.0.0.1:8080>：全新数据库会自动创建默认管理员 **`admin` / 初始密码 `admin`**；首次登录会强制修改密码（至少 8 个字符），改密成功前除 `/api/me` 外的 API 都会被 403 拦截。本地开发模式也仍可用开发身份 `alice` 登录。
- `embedding` 第一次启动会下载 `BAAI/bge-m3`（约 2.3GB）到 `hf_cache` 卷；`summary-model-download` 一次性下载并做 sha256 校验 Qwen3.5-4B Q4_K_M GGUF（约 2.74GB）到 `summary_models` 卷，随后才启动 `summary-model`。首次启动可能等待数分钟；`kb` 会等 postgres、embedding 和 summary-model 都 healthy 后才启动。
- Compose 的本地默认参数按当前 10 vCPU / 8GB Docker VM 调过：summary ctx 8192、parallel 1、threads 6、worker 并发 1，embedding 4 核/4 线程、max batch 32；summary-model 限制 6 CPU，给在线检索留 4 核。换成更大的机器可调 `KB_SUMMARY_THREADS` / `KB_SUMMARY_CPUS` / `KB_SUMMARY_CTX_SIZE` 等，见 `.env.example`。
- 宿主机只暴露 API/Web 的 `127.0.0.1:8080`；DB 和 embedding 只在 Compose 网络内。需要改端口时在 `.env` 设置 `KB_PORT=8081`；要让局域网访问 Web，设 `KB_HTTP_BIND=0.0.0.0`（默认开启的 `KB_DEV_AUTH=1` 只适合本机，先看下面安全提示）。
- 内部地址分别是 `http://embedding:8090/embed` 和 `postgres:5432`，不需要在宿主机安装 PostgreSQL、pgvector 或 Python 依赖。
- 查看日志：`docker compose logs -f kb`；停止：`docker compose down`（保留数据卷）；要连数据卷一起删除：`docker compose down -v`。
- 关闭 dev auth（`.env` 设 `KB_DEV_AUTH=0`）后，仍可用默认管理员账号密码登录；`kbadmin` 保留用于创建额外管理员或恢复用 Token：

```bash
docker compose exec kb /kbadmin \
  -user admin -email admin@example.com -admin -groups compute,storage \
  -token-name bootstrap -token-days 30
```

- GitHub 导入 / Glean 兜底通过 `.env` 中的 `KB_GITHUB_*` / `KB_GLEAN_*` 打开；默认都不启用。
- 修改代码后运行 `docker compose up -d --build kb` 重新构建 API（Web UI 的 `web/dist` 已嵌进 Go 二进制；改了前端先 `cd web && npm run build` 再重建）。

## 本地运行

```bash
KB_DATABASE_URL="postgres://postgres@localhost:5432/kb?sslmode=disable" \
KB_DEV_AUTH=1 KB_ADDR=127.0.0.1:8080 go run ./cmd/kb

curl -H 'X-KB-Dev-User: alice' http://127.0.0.1:8080/api/me
curl -H 'X-KB-Dev-User: alice' http://127.0.0.1:8080/api/docs
```

开发身份 `X-KB-Dev-User` 只有在 `KB_DEV_AUTH=1` 时才生效，生产必须接 Okta OIDC。
浏览器打开 `http://127.0.0.1:8080/`，登录页支持账号密码（默认 `admin / admin`，首登强制改密）、个人访问令牌和本地开发身份。当前 API：`GET /healthz`、`POST /api/auth/login`、`POST /api/auth/change-password`、`GET /api/me`、`GET /api/docs`、`POST /api/docs`、`GET /api/docs/{id}`、`PATCH /api/docs/{id}`、`POST /api/docs/{id}/publish`、`PUT /api/docs/{id}/visibility`、`POST /api/docs/{id}/owner`、`POST /api/docs/{id}/status`、`GET /api/groups`、`GET/POST /api/tokens`、`DELETE /api/tokens/{id}`、`POST /api/admin/sources/github`、`GET /api/admin/sources`、`POST /api/admin/sync`、`GET/POST /api/search`。

### 用户级访问令牌（API / MCP）

用已登录的开发身份创建个人令牌（raw token 只在创建响应中出现一次，数据库只存 SHA-256）：

```bash
curl -X POST http://127.0.0.1:8080/api/tokens \
  -H 'X-KB-Dev-User: alice' -H 'Content-Type: application/json' \
  -d '{"name":"mcp-laptop","expires_in_days":30}'

curl -H 'Authorization: Bearer kb_…' http://127.0.0.1:8080/api/me
curl -H 'Authorization: Bearer kb_…' http://127.0.0.1:8080/api/tokens
```

- 同一 token 可用于 REST API 和 MCP `/mcp` 的 `Authorization: Bearer` 头；权限按 token 用户的当前 `KBGroup` 每次请求重新求值。
- UI 登录页也支持粘贴访问令牌；`DELETE /api/tokens/{id}` 可撤销。过期/撤销/错误 token 一律 401。
- 这替代了“所有个人 Agent 共用一个 Token”的风险；Okta OIDC / 标准 OAuth 流程仍留待后续。

全新数据库首次启动时，`Bootstrap` 自动创建管理员 `admin`（bcrypt 哈希，`must_change_password=true`），因此不必先跑 `kbadmin` 才能登录。已有的旧 `admin` 行若还没有密码，升级后也会被设置为初始密码 `admin` 并要求改密；已有密码不会被重置。`kbadmin` 仍可作为创建额外管理员 / Token 的运维工具：

```bash
KB_DATABASE_URL=... go run ./cmd/kbadmin \
  -user admin -email admin@example.com -admin -groups compute,storage \
  -token-name bootstrap -token-days 30

# 之后管理员可用 Bearer Token 创建用户与其 Token：
# POST /api/admin/users               {"id":"alice","email":"...","groups":["compute"]}
# POST /api/admin/users/alice/tokens  {"name":"agent-laptop"}
```

首次密码登录：

```bash
curl -X POST http://127.0.0.1:8080/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin"}'
# → response 含 token 与 must_change_password=true

curl -X POST http://127.0.0.1:8080/api/auth/change-password \
  -H 'Authorization: Bearer kb_…' -H 'Content-Type: application/json' \
  -d '{"current_password":"admin","new_password":"<至少 8 个字符的新密码>"}'
```

容器镜像与 Kubernetes 最小单副本部署见 `Dockerfile`、`Dockerfile.embed`、`deploy/k8s/README.md`
（API 1 副本、embedding 1 副本、summary-model 1 副本、PVC 缓存 BGE-M3；生产不要设 `KB_DEV_AUTH`）。

### 构建 Web UI

```bash
cd web
npm install
npm run build
cd ..
go run ./cmd/kb
```

Web UI 的构建产物在 `web/dist`，由 `web/embed.go` 嵌入 Go 服务；路由型 URL（如 `/docs/{id}`）会回退到 `index.html`。

搜索使用 `q` / JSON `{"query":"...", "limit":8}`。目前本地 PostgreSQL 未安装 pgvector 时 `KB_EMBEDDING_MODE` 留空即可使用 lexical-only 检索；设置 `KB_EMBEDDING_MODE=hash` 会启用仅用于开发的 hashing 向量（需要先应用 `0002_embeddings.sql`），不代表真实语义质量。

### 本地语义检索（BGE-M3 + pgvector）

```bash
# one-time (workspace-local Python packages; model cache stays in .cache/hf)
python3 -m pip install --target .cache/py sentence-transformers

PYTHONPATH=.cache/py HF_HOME=.cache/hf TOKENIZERS_PARALLELISM=false \
  python3 tools/embed_server.py --model BAAI/bge-m3 --port 8090
```

另一个终端启动服务并启用 HTTP embedding：

```bash
KB_DATABASE_URL="postgres://postgres@localhost:5432/kb?sslmode=disable" \
KB_DEV_AUTH=1 \
KB_EMBEDDING_MODE=http \
KB_EMBEDDING_URL=http://127.0.0.1:8090/embed \
KB_EMBEDDING_MODEL=BAAI/bge-m3 \
KB_EMBEDDING_DIM=1024 \
go run ./cmd/kb
```

需要 PostgreSQL 安装 `pgvector` 扩展（0002 迁移建立 HNSW 索引）。模型第一次运行从 HuggingFace 下载到 `HF_HOME`，之后可预下载/离线部署。本地 `tools/embed_server.py` 只在进程内推理，不调用外部 embedding API。首次运行模型加载可能需要几十秒。

### 外接 OpenAI-compatible embedding

除了本地 BGE-M3，也可以把 `KB_EMBEDDING_MODE` 设为 `openai`，调用兼容 OpenAI `/embeddings` 协议的外接服务（OpenAI、内部网关、兼容实现均可）：

```bash
KB_EMBEDDING_MODE=openai \
KB_EMBEDDING_URL=https://api.openai.com/v1 \
KB_EMBEDDING_MODEL=text-embedding-3-small \
KB_EMBEDDING_API_KEY=... \
KB_EMBEDDING_DIM=1024 \
KB_EMBEDDING_SEND_DIMENSIONS=1 \
go run ./cmd/kb
```

- `KB_EMBEDDING_URL` 可填 base URL（如 `.../v1`，会自动补 `/embeddings`）或完整 endpoint。
- 当前数据库的 `vector` 列固定为 1024 维，`KB_EMBEDDING_DIM` 必须与真实输出维度一致；OpenAI `text-embedding-3-*` 可用请求参数 `dimensions=1024`。不支持 `dimensions` 参数的兼容服务设 `KB_EMBEDDING_SEND_DIMENSIONS=0`。
- Dense 余弦相似度下限默认 `KB_DENSE_MIN_SCORE=0.50`（BGE-M3 fixture 校准）；低于阈值的候选会被丢弃，`0` 可关闭。换模型后按 `eval/BASELINE.md` 重新校准。
- 同一套索引不能混用两个模型/维度。修改 `KB_EMBEDDING_MODE` / URL / model 后，停止写入并重建向量：

```bash
go run ./cmd/kbreindex                    # 全部文档
go run ./cmd/kbreindex -doc <doc-id>      # 单篇文档
```

Compose 默认启动本地 `embedding` 和 `summary-model`；改用外部 embedding API 时先停掉它：`docker compose stop embedding`，然后 `docker compose up -d postgres && docker compose up -d --no-deps --build kb`（不要执行会拉起 embedding 的完整 `docker compose up -d`）。切换完成后执行 `docker compose exec kb /kbreindex`。改用外部 summary endpoint 则覆盖 `KB_SUMMARY_LLM_BASE_URL` / `KB_SUMMARY_LLM_MODEL`。

用户和运维文档见 [docs/USER_GUIDE.md](docs/USER_GUIDE.md) 与 [docs/ADMIN_GUIDE.md](docs/ADMIN_GUIDE.md)。

### GitHub 导入配置

推荐在控制台配置来源：管理员进入 `/admin` → **GitHub 同步与索引** → 填写“添加 / 编辑 GitHub 来源”（仓库 URL、branch、Space、domain、owner/default/reader group、include/exclude、default_tags、JSON path_tag_rules）→“保存并同步”。等价 API：

```bash
curl -X POST http://127.0.0.1:8080/api/admin/sources/github \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"repo_url":"https://github.com/acme/compute","owner_group":"compute","default_group":"all-employees","include":["docs/","README.md"]}'
```

- `repo_url` 可填 `https://github.com/owner/repo` 或 `owner/repo`。
- GitHub 访问凭据仍是**服务端环境变量 `KB_GITHUB_TOKEN`**（建议只读），不会存储在 `source_connections.config` 或 UI 表单里；未配置 Token 时只能访问公开仓库。`/admin` 会显示 Token 是否已配置。
- `reader_group` 是源 ACL 组（留空=按 repo 可读的 `allow_all`）；`owner_group` 必填。缺失的 KBGroup 会在保存时自动创建。
- 来源配置保存在 PostgreSQL 的 `source_connections.config`；admin 修改后无需重启，点“立即同步”即可使用（周期轮询每 30 分钟也会读取最新配置）。

`KB_GITHUB_REPOS_JSON` 仍保留为**首次启动 bootstrap**：只插入尚不存在的 `owner/repo` 行，不覆盖控制台保存的已有配置。若你想用 env 作为初始配置：

```bash
KB_GITHUB_TOKEN=<read-only token> \
KB_GITHUB_REPOS_JSON='[
  {"owner":"acme","repo":"compute","owner_group":"compute","space_name":"compute","domain":"compute","default_tags":["compute"],"path_tag_rules":[{"prefix":"docs/adr/","tags":["architecture"],"doc_type":"adr"}]},
  {"owner":"acme","repo":"storage","owner_group":"storage","space_name":"storage","domain":"storage"}
]' \
go run ./cmd/kb
```

- `owner_group` 必填，是导入文档的初始 owner（`KBGroup`）；`default_group` 默认 `all-employees`。缺失组会自动创建。
- `reader_group` 可选：设置后源 ACL 只允许该 `KBGroup`；不设置则按题设的 pilot 假设 `allow_all`（源 repo 对全公司可读）。repo 有独立访问限制时应设置它。
- `include` / `exclude` 是路径前缀数组；`branch` 省略时取默认分支。
- 每 30 分钟巡检；可用 `KB_GITHUB_SYNC_INTERVAL` 改时长（Go duration）。同 commit 跳过；内容更新写新版本并重索引；源文件消失标 `source_deleted` 并移除 chunks。
- 导入时的默认元数据：`doc_type` 优先 frontmatter `type` → matching `path_tag_rules.doc_type` → 路径提示（`adr`/`runbooks`/`faq`/`how-to`/`postmortem`/`reference` 等）→ `note`；`domain` 取 frontmatter 的 `domain`，否则用本 repo 配置的 `domain`（配置为空时等于 repo 名）；`audience` / `applies_to` 默认空，可由 frontmatter 提供。frontmatter 只在**首次导入**作为 seed，之后以控制面编辑为准。
- 标签 `tags` 来源：frontmatter `tags` → repo 配置 `default_tags` 与匹配的 `path_tag_rules.tags` 的并集 → 内置确定性兜底（有意义的目录段 + 标题关键词）。不会调用 LLM，也不会凭空捏造；第一版没有 `frontmatter`/配置的 repo 也能得到比如 `runbook`、`payment`、`retry` 这样的默认 tags。`path_tag_rules` 示例：`{"prefix":"docs/adr/","tags":["architecture"],"doc_type":"adr"}`。之后以控制面编辑为准。
- 新建/编辑页面可修改 tags，搜索支持 `doc_type`、`domain`、`tag` 过滤。`domain`、`audience`、`applies_to` 仍是独立元数据，不是 ACL。详见管理员手册。

### 批量生成摘要（Compose 默认托管）

管理台 → **摘要** 可为缺少 summary 的文档手动创建异步任务。默认只选 `coalesce(btrim(summary),'')=''` 的文档，不覆盖已有摘要、人工摘要或 stale 的 LLM 摘要；LLM 生成的摘要会标记 `summary_source='llm'`、模型和输入 hash，人工修改后转为 `human`。任务队列在 PostgreSQL 中（`summary_jobs`/`summary_job_items`），支持进度、取消、失败重试和租约恢复。

摘要服务走 OpenAI-compatible chat completions。Docker Compose 默认会托管本地 `summary-model`（Qwen3.5-4B-Q4_K_M GGUF + llama.cpp，已关闭 thinking）；纯后端/外部部署不设置 `KB_SUMMARY_LLM_BASE_URL` / `KB_SUMMARY_LLM_MODEL` 时仍默认关闭。CPU 生产建议 16 vCPU / 32GB RAM 以上，例如：

```bash
# 将 KB_SUMMARY_LLM_BASE_URL 指向这个服务（通常以 /v1 结尾）
llama-server -m Qwen3.5-4B-Q4_K_M.gguf --host 0.0.0.0 --port 8000 \
  --ctx-size 8192 --parallel 1 --threads 6 --reasoning off
```

```bash
KB_SUMMARY_LLM_BASE_URL=http://127.0.0.1:8000/v1
KB_SUMMARY_LLM_MODEL=Qwen3.5-4B-Q4_K_M
KB_SUMMARY_CONCURRENCY=1
KB_SUMMARY_TIMEOUT=300s
```

配置后管理台“摘要”会显示模型名；未配置时不会启动 worker，地址不可达时任务会失败并在管理台显示错误。本地双模型冒烟可运行 `bash tools/smoke_models.sh`。其它参数和设计取舍见 [docs/summary-design.md](docs/summary-design.md)。摘要另建文档级 L0 索引（向量 + FTS），`/api/search` 的 `channels` 会出现 `summary`；LLM 摘要不再塞进每个 chunk 的检索文本，已有/frontmatter 摘要保留原有 chunk 上下文以兼容旧索引。

### MCP 接入

MCP 端点：`http://<kb-host>:8080/mcp`（Streamable HTTP）。

开发模式（`KB_DEV_AUTH=1`）下客户端需发送 `X-KB-Dev-User: <id>`；当前返回 401 否则拒绝。生产环境的 Okta OIDC / OAuth Resource Server 接入尚未实现，不能直接把这个 dev 身份头暴露到不受信任网络。

工具：

- `kb_search` → 文档级结果 + 章节 anchor + match reason；
- `kb_outline(doc_id)` → 章节目录、heading path、token 数；
- `kb_read(doc_id, anchor)` → 指定章节正文与 source/version；
- `kb_list(doc_type?, domain?, space?)` → 浏览可见文档。

每次工具调用都从请求头解析具体 principal，再走同一套 ACL 求值；没有共享超级 Token。

### Glean 兜底（基础版）

```bash
KB_GLEAN_API_BASE="https://your-instance-be.glean.com" \
KB_GLEAN_TOKEN="<glean token>" \
go run ./cmd/kb
```

- 默认按 global token + `X-Glean-ActAs: <当前用户邮箱>` 调用普通 `POST /rest/api/v1/search`（绝不用 admin search）；`KB_GLEAN_GLOBAL_TOKEN=0` 时可使用 user-scoped token。
- 触发条件：本地知识库返回 0 个结果；或在 UI/API 搜索时显式带 `glean=1`。低相关分数阈值尚未自动放开，需先用评测集校准。
- 外部结果在搜索响应 `fallback.results` 中返回，UI 显示为“Glean 外部结果”，不进入本地索引、不参与本地 ACL 模型；Glean 自己按代表用户身份过滤权限。
- Glean 超时/失败不影响本地检索。

### 评测

```bash
KB_DATABASE_URL="postgres://postgres@localhost:5432/kb?sslmode=disable" \
go run ./cmd/kbeval -queries eval/queries.jsonl -user alice -k 10 -json eval/report.json
```

JSONL 字段、分桶与标注规范见 `eval/README.md`；示例模板见 `eval/queries.example.jsonl`。`must_not_return` 命中默认导致非零退出（权限门禁）。

1.0 固定 baseline 在 [eval/BASELINE.md](eval/BASELINE.md)：16 篇 fixture 文档、45 chunks、51 条查询，覆盖 exact/fuzzy/mixed/ambiguous/filter/no_answer/permission/lifecycle；当前 hybrid 结果 Hit@10=1.0、Recall=1.0、MRR=0.984、nDCG=0.982、section hit=41/41、leak=0、expected-empty=10/10。`kbevalseed` 生成由 doc_key 派生的稳定 UUID，运行 `cmd/kbevalseed` + `cmd/kbeval` 可重复生成同一报告。

### 负载测试

```bash
KB_LOAD_TOKEN=kb_… go run ./cmd/kbload -base http://127.0.0.1:8080 \
  -qps 100 -concurrency 20 -duration 15s -json load-report.json
```

2026-12-28 的 201 篇 / 802 chunks 实测：词法-only 达到 98.7 QPS（p95 35ms）；完整 BGE-M3 hybrid 在单机 MPS + dynamic batching 下约 53 QPS（p95 843ms），加入有界 query-vector cache 后，重复查询组合的热缓存可达 98.0 QPS（p95 47ms）。任意新查询的冷路径仍需 GPU 或水平扩展 embedding worker。详见 `loadtest/README.md`。

## 目录

```
docs/                 详细设计文档
internal/domain/      核心领域类型与 ACL 求值
internal/search/      精确查找/RRF 等确定性检索组件
migrations/           PostgreSQL schema
```

## 测试

```bash
GOCACHE=$PWD/.cache/go-build go test ./...
```

PostgreSQL 集成测试（会重置测试库的 public schema，只能指向一次性测试库）：

```bash
KB_TEST_DATABASE_URL="postgres://postgres@localhost:5432/kb_test?sslmode=disable" \
KB_TEST_RESET_SCHEMA=1 go test ./internal/store
```

本地没有 pgvector 时，集成测试只应用 `0001_init.sql`；`0002_embeddings.sql` 需在安装 pgvector 的 PostgreSQL 上验证。

## 1.0 收尾清单

1. 在选定 pilot repo 上跑真实 GitHub 同步验收，并抽查源 ACL / owner；Glean 如需启用再配真实凭证；
2. 用 `eval/BASELINE.md` 的固定 51-case baseline 做回归；再逐步补真实用户查询与 holdout 集，避免只对 fixture 过拟合；
3. 按实际团队规模确定是否接 Okta OIDC / 标准 MCP OAuth（pilot 可先使用个人 Token）；
4. 若任意新查询的 100 QPS 是硬要求，准备 GPU 或横向扩展 embedding worker 并重测；个人项目试用可接受当前容量。
