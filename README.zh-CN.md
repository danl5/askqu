[English](README.md) | **中文**

![AskQu 问渠](docs/images/askqu-logo.svg)

# AskQu · 问渠

> 问渠那得清如许？为有源头活水来。

**AskQu 是一个面向团队和 AI Agent 的自托管共享知识库：权限可信、原文可追溯、精确与语义同跑，并带独立的文档级摘要索引。**

它把 GitHub 文档和 KB 原生文档汇集到一处，提供搜索 UI、管理控制台和 MCP 工具（`kb_search` / `kb_outline` / `kb_read` / `kb_list`）；由 owner 治理，所有访问在服务端按当前身份求值。

**为什么这么设计：阅读 [AskQu 决策日志](https://danl5.github.io/askqu/)——关于检索、评测与拒答决策的、带数据的散文。**

## 核心亮点

- **权限先于召回**：`source ACL ∩ KB policy`；`restricted` 覆盖默认可见组；每次请求都做最终授权校验，fail-closed。
- **混合检索，两条 chunk 通道 + 一条摘要通道**：全文保错误码/路径/符号，BGE-M3 向量保同义改写与跨语言，RRF 融合，按文档分组返回章节和证据。
- **两层索引，摘要不污染 chunk**：L0 是文档级摘要索引（独立向量 + FTS），L2 是现有 chunk 索引与原文。摘要召回候选文档，章节证据仍来自 chunk。
- **管理员异步摘要任务**：PostgreSQL 队列（`SKIP LOCKED` + 租约 + 重试）；默认只补空 summary，不覆盖已有/人工/stale 摘要；记录来源、模型和 input hash。
- **本地/外部模型双路径**：默认在本地托管 BGE-M3（1024 维）+ Qwen3.5-4B Q4_K_M（GGUF，llama.cpp，CPU，非 thinking），两者独立服务；也可把 embedding 或 summary 分别接到外部 OpenAI-compatible API。
- **Agent 原生接入**：MCP Streamable HTTP、用户级访问令牌、逐次 ACL 求值；搜索/阅读返回带 anchor 与 `source`/版本的可追溯结果。

## 架构

```text
Browser / Agent ── REST / MCP ──▶ kb (Go API + summary worker)
                                  ├─▶ PostgreSQL + pgvector
                                  │     docs / ACL / chunks / summary index / jobs
                                  ├─▶ embedding:8090  BGE-M3 (1024d)
                                  └─▶ summary-model:8080  Qwen3.5-4B Q4_K_M (llama.cpp /v1)
```

摘要索引分层：**L0 文档级 summary**（向量 + FTS）→ 候选文档 → **L2 chunk 证据**（词法 + 向量）。详细设计见 [docs/askqu-design.md](docs/askqu-design.md)，摘要决策与实测校准见 [docs/summary-design.md](docs/summary-design.md)。

## 模型选择：本地托管或外部 API

embedding 与 summary 都支持两种提供方式，可独立选择；默认是本地模型。两者共用稳定的 provider 接口，业务逻辑不绑定某个模型名。选择是部署级配置，不是每次查询按用户切换。

| 能力 | 本地托管（默认） | 外部 API |
|---|---|---|
| Embedding | `KB_EMBEDDING_MODE=http`；BGE-M3（1024 维） | `KB_EMBEDDING_MODE=openai` + `KB_EMBEDDING_URL` / `MODEL` / `API_KEY`，如 `text-embedding-3-small`；要求返回 1024 维（`KB_EMBEDDING_DIM=1024`，不需要 dimensions 字段时设 `KB_EMBEDDING_SEND_DIMENSIONS=0`） |
| Summary | Compose 默认 `http://summary-model:8080/v1`，Qwen3.5-4B Q4_K_M + llama.cpp，非 thinking | `KB_SUMMARY_LLM_BASE_URL` / `MODEL` / `API_KEY` 指向任意 OpenAI-compatible `/chat/completions`；泛用外部服务若不接受 Qwen 的 `chat_template_kwargs`，设 `KB_SUMMARY_THINKING_OFF=0` |

换 embedding 模型或供应商必须全量重建索引并重新校准阈值；summary 模型记录在 `summary_model`，默认任务不会因为换模型而重写已有摘要。外部 API 会把文档片段发给所选服务，需管理员批准并遵守数据出域要求；不会自动 fallback 到外部模型。完整契约见 [设计文档 §12.3](docs/askqu-design.md) 与 [管理员手册](docs/ADMIN_GUIDE.md)。

## 快速开始

需要 Docker Engine + Compose v2。默认同时托管两个模型；建议 Docker VM 至少 10 vCPU / 8GB（更强的机器可按 `.env.example` 调高参数）。

```bash
cp .env.example .env          # 本地默认配置；.env 已被 gitignore
docker compose up -d --build
docker compose ps
curl http://127.0.0.1:8080/healthz
bash tools/smoke_models.sh    # 验证 BGE-M3 /embed 与 Qwen /v1/chat/completions
```

浏览器打开 <http://127.0.0.1:8080>，默认管理员 **`admin` / `admin`**，首次登录会强制修改密码。

- 首次启动会下载 BGE-M3（约 2.3GB）和 Qwen3.5-4B Q4_K_M GGUF（约 2.74GB，sha256 校验）到具名卷；`kb` 等 postgres、embedding、summary-model 都健康后才启动，可能需要数分钟。
- Compose 本地默认参数按 10 vCPU / 8GB Docker VM 调过：summary ctx 8192、1 slot、6 线程、worker 并发 1；embedding 4 CPU/4 线程、max batch 32。生产建议 16 vCPU / 32GiB RAM 起，**不要把本地 8GB 参数直接当容量承诺**。
- 查看日志 `docker compose logs -f api`；停止 `docker compose down`（保留数据卷）；清空数据与模型缓存 `docker compose down -v`。
- 改代码后重建 API：`docker compose up -d --build api`；改前端先 `cd web && npm run build`，`web/dist` 会嵌入 Go 二进制。

## 关键入口

| 能力 | 入口 / 说明 |
|---|---|
| 搜索 / 文档 / 编辑 | 首页与文档页；`POST /api/search`；过滤支持 `doc_type`、`domain`、`audience`、`applies_to`、`tag` |
| 管理台 | `/admin`：用户与组、GitHub 来源、批量摘要任务 |
| 摘要 | `/admin?tab=summaries`：选择来源/domain → 开始；可看进度、取消、重试失败；只补 `coalesce(btrim(summary),'')=''` 的文档 |
| MCP | `http://<kb-host>:8080/mcp`；开发模式用 `X-KB-Dev-User`，生产用个人访问令牌（Bearer）；端点：`kb_search`、`kb_outline`、`kb_read`、`kb_list`；agent 使用规程 skill 见 [skills/askqu](skills/askqu/SKILL.md) |
| GitHub 导入 | `/admin?tab=sources` 配置 repo、owner/reader 组、include/exclude、tags；`KB_GITHUB_TOKEN` 只放服务端 env/Secret |
| 外部兜底 | 设置 `KB_GLEAN_*`：本地 0 结果或 `glean=1` 时使用 Glean Client API；结果标注为外部来源、不写本地索引 |

## 配置速查

完整变量与默认值见 [.env.example](.env.example)；运维步骤见 [docs/ADMIN_GUIDE.md](docs/ADMIN_GUIDE.md)。

| 变量 | 默认 / 含义 |
|---|---|
| `KB_EMBEDDING_MODE` | Compose 默认 `http`；`BAAI/bge-m3`，`KB_EMBEDDING_URL=http://embedding:8090/embed`，1024 维 |
| `KB_SUMMARY_LLM_BASE_URL` / `KB_SUMMARY_LLM_MODEL` | Compose 默认 `http://summary-model:8080/v1` / `Qwen3.5-4B-Q4_K_M`；纯后端部署不设置即关闭 worker |
| `KB_SUMMARY_CONCURRENCY` / `KB_SUMMARY_TIMEOUT` | 本地 `1` / `300s`；summary 与 embedding 分开限资源 |
| `KB_SUMMARY_CTX_SIZE` / `KB_SUMMARY_THREADS` | 默认 `8192` / `6`；其它 `SUMMARY_*` 参数见 `.env.example` 与 `compose.yaml` |
| `KB_DENSE_MIN_SCORE` / `KB_LEXICAL_MIN_SCORE` | dense 默认 `0.50`；默认为 hybrid（词法常开、无 floor）——标识符密集的语料需要它；设 `KB_LEXICAL_MIN_SCORE>0` 按分数过滤词法，`=999999` 为 dense-only |
| `KB_GITHUB_TOKEN` / `KB_GLEAN_*` | 可选；凭据只放 env/Secret，不入库、不进 ConfigMap |
| `KB_SECRET_KEY` | 可选；32 字节的 base64（`openssl rand -base64 32`），用于加密 `/sources` 用户自建源的专属凭证（`source_secrets`）；不设置则凭证 API 关闭，所有源回退到 `KB_GITHUB_TOKEN` |
| `KB_CONFLUENCE_EMAIL` / `KB_CONFLUENCE_API_TOKEN` | 可选；Confluence 源的全局回退凭证（源专属邮箱 + API Token 在 `/sources` 页面设置并加密存储） |

- 换 embedding 模型/维度必须全量重建：`go run ./cmd/kbreindex`（或 `docker compose exec api /kbreindex`），然后重跑 baseline、重新校准阈值。
- 已有 summary 迁移时标 `existing`；人工编辑标 `human`；LLM 生成标 `llm`，并记录 model / generated_at / input_hash / prompt_version。**stale 不等于 missing，默认任务不会自动更新 stale 摘要**。

## 部署

- **Docker Compose**：本地一键启动 PostgreSQL、embedding、summary-model 和 KB API；见上文。
- **Kubernetes（标准）**：[deploy/k8s/README.md](deploy/k8s/README.md)。默认镜像全部在 Docker Hub：
  `docker.io/askqu/askqu:0.1.0`、`docker.io/askqu/askqu-embed:0.1.0`、`docker.io/askqu/askqu-summary:0.1.0`。
- **烘焙权重 / 无外网运行时**：[deploy/k8s/baked/README.md](deploy/k8s/baked/README.md)。TEI BGE-M3 和 Qwen3.5-4B 权重都烘进镜像，运行时无需 HuggingFace 或模型卷。

## 文档导航

| 想了解 | 文档 |
|---|---|
| 总体设计、数据模型、索引与检索、摘要流程 | [docs/askqu-design.md](docs/askqu-design.md)（重点见 §5.8、§7.9、§8） |
| 摘要模型、两层索引、Compose/参数校准记录 | [docs/summary-design.md](docs/summary-design.md) |
| 使用说明与界面 | [docs/USER_GUIDE.md](docs/USER_GUIDE.md) |
| 管理员 / 运维 / 模型配置 | [docs/ADMIN_GUIDE.md](docs/ADMIN_GUIDE.md) |
| 验收结论与已知边界 | [docs/mvp-acceptance.md](docs/mvp-acceptance.md) |
| 质量基线 | [eval/BASELINE.md](eval/BASELINE.md)（另见 `eval/BASELINE.pilot.md`） |
| 检索评测调研与自建测试集方案 | [docs/eval-research.md](docs/eval-research.md) |
| 检索测试集构建与执行计划 | [docs/eval-plan.md](docs/eval-plan.md) |
| 公开测试集 / 私有验证集方法论与 v1 计划 | [docs/eval-dataset-v1-plan.md](docs/eval-dataset-v1-plan.md) |
| Qasper 公共证据检索锚点 | [eval/qasper-public/REPORT.md](eval/qasper-public/REPORT.md) |
| 公开文档 holdout v0.1 | [eval/open-docs/REPORT.md](eval/open-docs/REPORT.md) |
| Agent 交接上下文 | [HANDOFF.md](HANDOFF.md)（入口：[AGENTS.md](AGENTS.md)） |
| 负载测试 | [loadtest/README.md](loadtest/README.md) |

## 开发与验证

```bash
# Go 单元测试
GOCACHE=$PWD/.cache/go-build go test ./...

# PostgreSQL 集成测试（会重置测试库 schema，只能用一次性库）
KB_TEST_DATABASE_URL="postgres://postgres@localhost:5432/kb_test?sslmode=disable" \
KB_TEST_RESET_SCHEMA=1 go test ./...

# 前端
cd web && npm install && npm run build
```

固定 synthetic baseline（16 篇、45 chunks、51 queries）：Hit@10=1.0、Recall=1.0、MRR=0.984、nDCG=0.982、section 41/41、leak=0、expected-empty 10/10。`kbevalseed` 生成稳定 UUID，重复运行报告字节一致。`cmd/kbscore` 与 `tools/tune_thresholds.py` 用于阈值校准。

当前边界：Okta OIDC / 标准 MCP OAuth 尚未实现（开发身份 + per-user token 可用）；任意新查询的 100 QPS 需要 GPU 或扩展 embedding worker（现有查询向量缓存下热路径约 98 QPS）；自动标签/冲突检测与自动更新 stale 摘要不在 v1。
