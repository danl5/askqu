# askqu 管理员手册

本文面向部署、配置、导入与维护 askqu 的人。普通使用见 [用户手册](USER_GUIDE.md)。

## 1. 快速启动（Docker Compose）

```bash
cp .env.example .env       # .env 已被 git 忽略
docker compose up -d --build
docker compose ps           # postgres / embedding healthy，kb running
curl http://127.0.0.1:8080/healthz
```

Compose 内的连接：

- KB → `postgres:5432`
- KB → `http://embedding:8090/embed`
- 宿主机：`127.0.0.1:8080`（由 `KB_HTTP_BIND` / `KB_PORT` 控制）

首次启动 embedding 容器会下载 BGE-M3（约 2.3GB）到 `hf_cache` 卷，等待时间取决于网络。

## 2. 第一位管理员与用户

本地开发模式（`KB_DEV_AUTH=1`）可直接用任意开发身份登录；不要在共享/公网环境保持开启。

生产/关闭 dev auth 后，从镜像里的 `/kbadmin` 创建首位管理员并拿一次初始 Token：

```bash
docker compose exec kb /kbadmin \
  -user admin -email admin@example.com -admin -groups compute,storage \
  -token-name bootstrap -token-days 30
```

raw token 只在输出出现一次，数据库只保存 SHA-256。之后用管理员 Bearer Token：

```bash
curl -X POST http://127.0.0.1:8080/api/admin/users \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"id":"alice","email":"alice@example.com","groups":["compute"]}'
curl -X POST http://127.0.0.1:8080/api/admin/users/alice/tokens \
  -H "Authorization: Bearer kb_..." -H 'Content-Type: application/json' \
  -d '{"name":"laptop","expires_in_days":30}'
```

当前用户/Token 管理主要是 CLI + API；没有专门的管理页面。`POST /api/tokens` 自建令牌，`GET /api/tokens` 列出，`DELETE /api/tokens/{id}` 撤销。`KBGroup` 成员关系变化影响下一次请求的授权。

## 3. GitHub 导入

在 `.env` 设置：

```dotenv
KB_GITHUB_TOKEN=<只读 Token>
KB_GITHUB_REPOS_JSON='[{"owner":"acme","repo":"compute","owner_group":"compute","space_name":"compute","domain":"compute"}]'
KB_GITHUB_SYNC_INTERVAL=30m
```

`owner_group`、`default_group` 等必须是已经存在的 KBGroup 名称（可用 `kbadmin -groups compute,storage` 创建）。`reader_group` 不填时按 repo 可读 `allow_all` 处理；设置后源 ACL 限定到该组。

同步会读取默认分支的 tarball、解析 `.md`/`.mdx`、按内容 hash 幂等 upsert；文件删除变 `source_deleted`，错误时本轮不推进 cursor。当前没有 webhook，只有启动时及周期巡检。

### 元数据默认值（当前实现）

- `doc_type` 默认 `note`；frontmatter `type` 若为支持类型则覆盖。
- `domain`：frontmatter `domain` 优先；否则取 repo 配置的 `domain`；repo 配置未填时 `Normalize` 会用 repo 名。
- `audience`、`applies_to`：frontmatter 对应字段，默认空。
- `title`：frontmatter `title` → 正文 H1 → 文件名；`summary`：frontmatter `summary`，没有则为空。
- frontmatter 只在**首次导入**作为 seed。之后同步只更新标题/正文/版本/来源 ACL 等；控制面修改过的元数据、owner、可见性不会被覆盖（标题仍以源为准）。

### 当前“标签”能力

`tags` / `document_tags` 表已预留，但**还没有 API/UI**。因此：

- 现在没有自动的 tag 列表，也没有什么“默认 tags”会被写入；
- 目前可手工指定的只是 `domain`、`audience`、`applies_to`、`doc_type`（文档详情 → 编辑，或 `PATCH /api/docs/{id}`，带 `lock_version`）；
- 详见 `README.md` 的 "GitHub 导入配置"。

## 4. Embedding：本地或外接 API

### 本地 BGE-M3（Compose 默认）

`embedding` 服务使用 `BAAI/bge-m3`（1024 维，归一化）。`tools/embed_server.py` 可单独运行：

```bash
python3 tools/embed_server.py --port 8090 --device mps --max-batch 64
```

### 外接 OpenAI-compatible API

设置 `KB_EMBEDDING_MODE=openai`、`KB_EMBEDDING_URL`（base URL 或完整 endpoint）、`KB_EMBEDDING_MODEL`、`KB_EMBEDDING_API_KEY`、`KB_EMBEDDING_DIM=1024`。请求形如标准 `/embeddings` 的 `model/input/dimensions`；`KB_EMBEDDING_SEND_DIMENSIONS=0` 可不传 dimensions。当前 `vector` 列固定为 1024 维，模型输出必须匹配。

Compose 下改用外接时：`docker compose stop embedding`，确保 `.env` 已改好，然后 `docker compose up -d postgres && docker compose up -d --no-deps --build kb`。不要再跑会拉起本地 embedding 的完整 `docker compose up -d`。

### 切换模型后重建索引

不同 embedding 模型不能共用向量空间。切换 provider/model 后停止写入并执行：

```bash
docker compose exec kb /kbreindex
# 或单篇
docker compose exec kb /kbreindex -doc <uuid>
```

命令会重新切块并替换 chunks/embeddings（保留文档版本和 ACL）。切换期间旧向量可能暂时无法命中新模型，请在维护窗口执行并验证检索。

## 5. 运行与维护

- 日志：`docker compose logs -f kb`；健康检查：`GET /healthz`。
- `docker compose down` 保留 `pgdata` / `hf_cache`；`down -v` 会清空数据库和模型缓存。
- 备份：`docker compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB"' > kb-backup.sql`（恢复前停止 kb，用 `psql` 导入）。
- 修改 Go 代码后：`docker compose up -d --build kb`；改前端后先 `cd web && npm run build`。
- 当前没有删除/回收站；只能把文档标为 `deprecated` 或 `superseded`。手动重建索引有 `/kbreindex`；GitHub 同步状态和“立即同步”还没有管理面板，需要看日志。
- 中文词法通道使用 PostgreSQL `simple` 配置，分词较基础；中文查询质量目前主要依赖语义通道。
- 当前不支持 Okta OIDC、Confluence、Webhook、100 QPS 任意查询、HA/K8s 集群验收；这些不属于第一版 1.0 的个人项目试用范围。
