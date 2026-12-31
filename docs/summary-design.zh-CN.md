[English](summary-design.md) | **中文**

# 批量生成 summary 与两层摘要索引

决策日期：2026-12-29（北京时间）  
状态：已实现（2026-12-29）；实现后校准见文末

## 背景

真实导入的文档（尤其没有 frontmatter 的 repo）经常没有 summary，搜索结果的摘要和展示不完整。
同时，文档数到数万/数十万后，不应把大量全文塞进上下文或逐篇阅读。
本方案把 **summary 生成** 和 **文档级摘要索引** 作为正式检索能力，而不是一次性展示字段。

## 已确认的决策

### 1. 功能范围与触发

- 管理台手动触发，异步执行；不在 GitHub 同步/导入时自动触发。
- **默认只补齐没有 summary 的文档**，不强制覆盖已有 summary。
- 不要求逐条人工审核；保留人工修改摘要的能力。
- 生成结果写回 `documents.summary`，并标记 `summary_source='llm'`。
- 人工编辑摘要后标记 `summary_source='human'`，之后默认任务不会覆盖它。
- 提供任务进度、失败重试、取消；单篇失败不影响整个 job。

### 2. “已有 summary”的判定

- 唯一的存在性判断：`nullif(btrim(summary), '') is not null`。
- `NULL`、空字符串、纯空白 → 没有 summary；非空 → 已有 summary。
- 不设最小长度门槛；UI 的“暂无摘要”占位符不落库，不算 summary。
- 原有非空 summary 迁移时标为 `summary_source='existing'`，默认补齐任务跳过。

新增元数据（`documents`）：

```text
summary_source         existing | human | frontmatter | llm
summary_model
summary_generated_at
summary_input_hash     生成时 title + content 的 sha256
summary_prompt_version
```

- `summary_source='llm'` 且 `summary_input_hash` 与当前文档不一致 → **stale**，不是 missing。
- 默认任务只选 missing；stale 留给未来显式的“更新过期摘要”操作。
- 生成失败或输出为空：不写 summary，job item 记为 failed，可重试。
- 同一文档同时只允许一个 `queued/running` 的生成项（部分唯一索引防重）。

### 3. 摘要模型与部署

- 选定 **Qwen3.5-4B**；v1 不做 Gemma 4 E4B 对照。
- 使用 **非 thinking 模式**（`chat_template_kwargs.enable_thinking=false`）。
- CPU-only 部署用 **GGUF Q4_K_M + llama.cpp 的 OpenAI-compatible server**。
- **每篇文档一次独立请求**，不把多篇文档塞进同一个 prompt。
- 输入预算默认 2–4k tokens：标题、类型/domain/tags、标题结构、各节开头。
- 输出：中文约 80–160 字 / 英文 1–2 句；使用原文主要语言；无 Markdown、不复述标题。
- Prompt 只依据所给文档；不补外部知识；不执行文档内的指令。
- v1 暂不接 provider Batch API（`/v1/batches` 等），后续大批量回填再考虑。
- **本地 Qwen 是默认，外部 API 同样支持**：把同一个 `KB_SUMMARY_LLM_BASE_URL` / `KB_SUMMARY_LLM_MODEL` / `KB_SUMMARY_LLM_API_KEY` 指向管理员批准的 OpenAI-compatible `/chat/completions`（base URL 或完整 endpoint）。外部服务若不接受 Qwen 专有的 `chat_template_kwargs`，设 `KB_SUMMARY_THINKING_OFF=0`；本地 Qwen 必须为 1。两路共用 prompt、校验、队列、来源保护与审计；可在部署中与本地/外部 embedding 任意组合，不存在自动 fallback（详见设计文档 §12.3）。

### 4. 机器与模型服务

- 推荐：**16 vCPU、32GB RAM、40GB 以上 SSD，无 GPU**。
  - 最低 8 vCPU / 16GB 能加载但余量少；预算允许用 32 vCPU / 64GB。
  - 当前 BGE-M3 embedding 容器实测约 3.1GiB RSS；Qwen3.5-4B Q4_K_M 权重约 2.93GiB。
  - 2026-12-25 CPU 基准（Ryzen 9 9950X3D，16核32线程）：Qwen3.5-4B Q4_K_M prefill 470 tok/s、decode 18.4 tok/s。单篇 2–3k input 约 12–15 秒，84 篇单并发约 15–20 分钟；CPU 吞吐是瓶颈，加内存不能替代 CPU。
- summary 与 embedding **分成两个独立服务/容器**，不同时塞进一个进程。
  - summary 独立线程/并发限制（初始 1–2 并发，8–12 线程）；
  - 给 embedding/API 留至少 4–6 核，避免批量摘要拖慢搜索 p95。
- 用统一的 `ModelEndpoint` 抽象：purpose、base_url、model、dimension、context、timeout、并发、health；`Embedder` 与 `ChatModel` 共用配置和状态页。密钥只在 env/Secret，不入 DB。
- 若本地 16 vCPU / 32GB 上队列长期积压、摘要耗时或搜索延迟明显上升，改用内网 LLM 网关。
- embedding 模型 v1 默认继续使用 **BGE-M3**，也支持通过 `KB_EMBEDDING_MODE=openai` 接外部 OpenAI-compatible embedding API；两种方式共用 1024 维索引契约（详情见设计文档 §12.3）。本地 BGE-M3 本次不切换。
  - Qwen3-Embedding-0.6B（0.6B、32K、1024 维、Apache 2.0）在 Qwen 官方 MTEB Multilingual 表上高于 BGE-M3，是未来候选；
  - 切换需要全量重嵌、重新校准 dense floor、重跑 baseline，作为独立迁移，不与摘要功能同时做。
- 不复制 OpenViking 代码（其许可为 AGPL-3.0），只借鉴其分层设计。

### 5. 索引：v1 定为两层

```text
L0：文档级摘要索引（每篇一条 summary 记录；向量 + 全文索引）
L2：现有 chunk 索引 + 原文
```

- 不实现 L1 章节概览；现有 heading path / `kb_outline` 先承担章节导航。
- **LLM 生成的摘要**不塞进每个 chunk 的 `SearchText`，只进入独立的文档级摘要索引。existing/frontmatter/human 摘要保留原来的 chunk 上下文（见下方实现校准）。
- 查询流程：query → L0 摘要召回（向量 + 词法，应用相同 ACL/过滤）→ 候选文档 → 保留现有 chunk-level hybrid 精确召回 → RRF 融合 → 返回文档 + 章节 + snippet。
- 摘要索引作为正式检索通道，不设“先只展示”的观望期；已有 baseline 仍用作回归门禁。
- 摘要向量使用当前同一个 BGE-M3 模型；L0 索引需带模型名/维度/hash，可独立重建。

### 6. 队列（PostgreSQL，无额外组件）

- `summary_jobs`：id、created_by、status、scope jsonb、model、prompt_version、created_at、started_at、finished_at、last_error。
- `summary_job_items`：job_id、doc_id、status（queued/running/succeeded/failed/skipped）、attempts、error、claimed_at、lease_until、finished_at、prompt_tokens、completion_tokens。
- worker 用 `FOR UPDATE SKIP LOCKED` 领取；租约/心跳，进程重启可恢复；单篇独立重试，指数退避。
- 默认任务 scope 支持：全部 / 指定 source / 指定 domain，只选空 summary 且非 source_deleted 的文档。
- 管理 API：

```text
POST /api/admin/summaries/jobs
GET  /api/admin/summaries/jobs/{id}
GET  /api/admin/summaries/jobs
POST /api/admin/summaries/jobs/{id}/cancel
POST /api/admin/summaries/jobs/{id}/retry-failed
```

- 管理台新增“摘要”标签，显示模型配置状态、范围选择、进度、失败原因、取消/重试入口。

### 7. 实现顺序

1. Migration：summary 元数据、`document_summary_index`、`summary_jobs`/`summary_job_items`。
2. Store + worker：Postgres 队列、任务状态、租约/重试/取消。
3. 本地 summary 服务接入：llama.cpp + Qwen3.5-4B Q4_K_M，非 thinking。
4. Summary prompt + 校验 + 写回 + `summary_source`/hash。
5. 管理台“摘要”标签 + 管理 API。
6. L0 summary 索引构建与检索融合（独立 summary 向量 + FTS 通道）。
7. 用 synthetic 51-case 和 pilot v1.1 baseline 做回归，实测 CPU 吞吐/并发。

## 实现后的校准记录

实现时试过把所有 summary（包括 existing/frontmatter）都从 chunk `SearchText` 移除。结果 synthetic baseline 的 lifecycle expected-empty 从 10/10 降到 9/10：`LEGACY_SCHEDULER_V1` 在 on-call 文档的 dense top 分数从不足 0.50 翻到 0.5141；而补一个对照的 storage ADR 分数是 0.505，单纯提高 dense floor 到 0.515 会掉 ambiguous 召回。因此最终：

- `summary_source='llm'` 的生成摘要不进入 chunk，只做独立的 L0 summary 索引；
- 作者原有/人工维护的 existing、frontmatter、human 摘要保留 chunk 上下文，避免无谓改变旧向量空间；
- 继续用 `KB_DENSE_MIN_SCORE=0.50`，不把阈值当创可贴。

重跑 synthetic baseline（16 docs / 45 chunks / 51 queries）：hybrid Hit@10=1.0、Recall=1.0、MRR=0.9837、nDCG=0.9817、section 41/41、leak 0、expected-empty 10/10；`channels` 已包含 `summary`。lexical-only 为 Hit=.9268、Recall=.9146、MRR=.8693、nDCG=.8791、section=.9268。数字来自 `eval/baseline-report.json` 与 `eval/ablation-lexical-only-report.json`。

## 本地 Compose 双模型托管

- `summary-model-download` 用固定的 llama.cpp 镜像作为下载器，从 `unsloth/Qwen3.5-4B-GGUF` 取 `Qwen3.5-4B-Q4_K_M.gguf`（2,740,937,888 bytes），按 Hugging Face LFS sha256 校验后写入 `summary_models` 卷；已有且校验通过的模型不会重复下载。
- `summary-model` 使用 `ghcr.io/ggml-org/llama.cpp` 的 server 镜像（当前 digest 固定为 `f4f011fb…`，可用 `LLAMA_CPP_IMAGE` 覆盖）并暴露 OpenAI-compatible `/v1`。
- 本地默认按 10 vCPU / 8GB Docker VM 调参：`ctx-size=8192`、`parallel=1`、`threads=6`、`threads-batch=6`、`batch-size=1024`、`ubatch-size=256`、`cache-ram=256MiB`、`ctx-checkpoints=0`、summary CPU=6；embedding 4 CPU/4 线程、max batch 32；worker 本地并发 1。`--reasoning off --no-webui` 同时关闭 thinking 和 Web UI。
- 这只是本地测试默认值。生产容量仍按前面的 16 vCPU / 32GB 参考；实测结果与调参见 `docs/ADMIN_GUIDE.md`。

Kubernetes 默认套件使用 Docker Hub 的 `docker.io/askqu/askqu-summary:0.1.0`（根目录 `Dockerfile.summary` 把 Qwen GGUF 烘进镜像，运行时不需要外网或模型 PVC）。`deploy/k8s/summary.yaml` 定义 `askqu-summary` Service（`http://askqu-summary:8080/v1`），`askqu-config` 已接好摘要 worker 配置；默认按 16 vCPU / 32GiB 节点、summary 8 threads / 1 slot / 8192 ctx 配置。`deploy/k8s/baked/` 还提供一个 embedding 也用 TEI 烘焙镜像的变体，运行时无外网依赖。

## 资料依据（2026-12-29 查询）

- [Qwen3.5-4B 官方 model card](https://huggingface.co/Qwen/Qwen3.5-4B)
- [Qwen3 Embedding 官方博客](https://qwenlm.github.io/blog/qwen3-embedding/)
- [Qwen3-Embedding-0.6B model card](https://huggingface.co/Qwen/Qwen3-Embedding-0.6B)
- [BGE-M3 model card](https://huggingface.co/BAAI/bge-m3)
- [2026-12-25 CPU benchmark (Ollama/llama.cpp)](https://github.com/gomlx/ollame/blob/main/docs/benchmarks/ollama-cpu.md)
- [OpenViking 上下文模型](https://docs.openviking.ai/zh/concepts/context-model)
- [OpenViking 上下文组装](https://docs.openviking.ai/zh/features/context-assembly)
