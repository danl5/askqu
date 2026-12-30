[English](mvp-acceptance.md) | **中文**

# AskQu（问渠）MVP 验收报告

日期：2026-12-30（v0.6 更新）

依据：`docs/askqu-design.md` v0.6

结论：**功能闭环可作为内部 pilot 使用；尚有 4 个外部资料/配置项和 1 个容量缺口，未达到无条件签收。**

## 已验证的能力

| 能力 | 状态 | 证据 |
|---|---|---|
| GitHub 只读导入 | 已实现，已用 mock GitHub + 真实 `danl5/askqu` 仓库验证 | 2026-12-29：commit 83366ba，include README.md + docs/ 导入 5 篇 active（files=9），0 errors；默认 domain=askqu、tags=askqu/docs；hybrid 查询 top-1 命中管理员手册。另有 mock 集成测试覆盖同 commit 跳过、更新重索引、删除 tombstone、source ACL |
| KB 原生文档 | 已实现 | API 创建/编辑/PATCH 乐观锁/发布；UI 新建、编辑、发布；PostgreSQL 集成测试 |
| 精确 + 模糊混合检索 | 已实现并在真实 pgvector 上验证 | 词法 + dense + RRF；真实 BGE-M3：词面无重合查询 lexical-only hit=0，hybrid hit=1 top-1（1024 维、HNSW） |
| 文档级 ACL | 已实现 | 源 ACL ∩ KB policy；restricted 替换默认；fail-closed；admin superuser；直读、列表、搜索、outline 都用同一授权逻辑 |
| Owner 治理 | 已实现 | 默认 owner=创建者 team；owner 转移；deprecated/reactivate/superseded 生命周期；审计 |
| 用户级认证 | 已实现（pilot） | 用户名密码登录：默认 `admin/admin`、bcrypt 哈希、首登强制改密（弱密码/旧密码验证 + 403 门禁）；per-user opaque token（hash 存储、过期、撤销）；REST/MCP Bearer；401 验证 |
| MCP 接入 | 已实现 | 官方 Go SDK：Streamable HTTP `/mcp`，`kb_search / kb_outline / kb_read / kb_list`；dev 身份和 Bearer 都验证 |
| Web UI | 已实现 | 夜涌/晨光双主题、登录页、强制改密页、搜索、文档列表/详情、新建/编辑、发布、可见性、owner/lifecycle；管理台四个可点击标签；Vite build 通过，内嵌 Go 服务 |
| 评测 harness | 已实现，并有固定 baseline | 51-case fixture（16 docs/45 chunks，稳定 doc UUID）；摘要通道加入后 hybrid Hit@10=1.0、Recall=1.0、MRR=.984、nDCG=.982、section hit=41/41、leak=0、expected-empty=10/10；lexical-only ablation=Hit .927；见 `eval/BASELINE.md` |
| Glean 基础兜底 | 已实现（mock 验证） | 0 本地结果触发；用户邮箱 `X-Glean-ActAs`；结果不写本地索引；Glean 失败不影响本地搜索 |
| 本地 embedding | 已实现 | `tools/embed_server.py` BAAI/bge-m3；`HTTPEmbedder`；pgvector HNSW 实际读写验证 |
| Embedding provider 可切换 | 已实现 | 本地 BGE-M3 / OpenAI-compatible external API；`cmd/kbreindex` 全量或单篇重建；改模型切换流程已验证 |
| 摘要与 L0 索引 | 已实现 | 管理台“摘要”手动 job（PostgreSQL lease/retry/cancel）；Qwen3.5-4B Q4_K_M 本地 llama.cpp 非 thinking；只补空 summary，来源/hash 记录，人工编辑保护；`document_summary_index` 向量 + FTS 接入 RRF `summary` 通道 |
| 管理闭环 / 生命周期 | 已实现 | `/admin` 概览/用户/组/来源/摘要标签、`/account`；用户/组/Token；最后一个 admin 409 保护；原生文档删除（导入文档由源治理）；来源状态/立即同步/重建索引 |
| 标签与搜索过滤 | 已实现 | tags 来自 frontmatter → `default_tags`/`path_tag_rules` → 内置路径目录 + 标题关键词；UI/API 可编辑；搜索按 doc_type/domain/audience/applies_to/tag 收窄 |

## 验证命令

```bash
go test ./...
go vet ./...
cd web && npm run build
KB_TEST_DATABASE_URL=... KB_TEST_RESET_SCHEMA=1 go test -p 1 ./...
go run ./cmd/kbeval -queries eval/queries.jsonl -user <pilot-user> -k 10
go run ./cmd/kbload -base http://127.0.0.1:8080 -dev-user alice -qps 100 -concurrency 20 -duration 15s
docker compose build && docker compose up -d
```

最近一次：unit/integration tests、vet、npm build 均通过。PostgreSQL 14 + pgvector 0.8.6
临时实例上完成全量迁移（0001/0002/0003）。

## 容量结论

详见 `loadtest/README.md`。测试语料 201 篇/802 chunks，20 并发，目标 100 QPS：

- 词法-only：达到约 **98.7 QPS**，p95 35 ms；
- 完整 hybrid：CPU 串行约 12 QPS；MPS 约 34 QPS；MPS + 动态 batching 约 **53 QPS**，p95 843 ms；
- 增加有界 query-vector cache 后，重复查询组合热缓存达到约 **98.0 QPS**，p95 47 ms；冷启动/任意新查询仍约 53 QPS（p95 843 ms）。
- **当前单机 BGE-M3 对任意新查询无法在 100 QPS 下达到可接受延迟。** 需要 GPU 推理、水平扩展 embedding worker，或产品接受冷查询的较低目标。

## 未关闭 / 未验证

1. **真实 pilot repo**：已用 `danl5/askqu` 做过一次 live 同步（5 篇）；仍需在 plan 的 compute/storage pilot repo 上验收。GitHub App 安装认证未实现，目前是 token 直连。
2. **真实 Glean API**：没有实例/token；只做了 mock contract test。真实的权限与配额行为需管理员配合验证。
3. **Okta OIDC / 标准 MCP OAuth**：目前是 dev 身份头 + 个人访问令牌（真实用户级）。浏览器 SSO 和 OAuth 动态客户端流程未实现。
4. **真实用户评测集 / holdout**：已有合成 fixture baseline（51 cases）、Qasper 公共锚点（895 题）和 AskQu 文档内部 holdout v0.1（81 题）；仍需从实际 pilot 文档与真实查询日志中标注并双人复核新的 holdout 集（目标 200+80），验证现有 baseline 不是对 fixture/仓库文档过拟合。详见 [eval-plan.md](eval-plan.md)。
5. **容量**：任意查询的 hybrid 100 QPS 未达成；热查询缓存可以接近 100 QPS（见上）。
6. **UI 自动化**：Vite build 与 HTTP 烟测通过；没有浏览器自动化脚本做点击/视觉回归。
7. **Phase 2+ 功能**未纳入本次 MVP：LLM 标签建议队列、冲突/错放检测（§11.6）、review 提醒/工作台等仍需后续实现。
8. **容器**：Docker Compose 已实际 build/start 验证（postgres+pgvector、embedding、summary-model、KB API 都 healthy；宿主机访问 8080，create→publish→hybrid search→摘要 job 通过）。K8s 清单已通过 strict schema 校验，尚未 apply 到 Kubernetes 集群。

## MVP 签收条件

- 提供 2 个 pilot GitHub repo 的只读 token 并跑一次真实同步 + 人工抽查；
- 在固定 fixture baseline、Qasper 公共锚点和内部 v0.1 之外，补真实 pilot 文档/用户查询 holdout 并双人复核；
- 明确 hybrid 的容量目标：若 100 QPS 是硬要求，需准备 GPU embedding 服务或批准多副本扩容并复测；
- 确认 Okta 接入优先级（现有个人 Token 可先支持 pilot 的 API/MCP 调用）。
