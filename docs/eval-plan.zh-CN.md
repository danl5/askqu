[English](eval-plan.md) | **中文**

# 检索测试集构建与执行计划（v0.1）

日期：2026-12-30  
后续方案：本文件记录 v0.1 执行结果；公开/私有评测边界与 v1 计划见 [公开测试集与私有验证集方法论](eval-dataset-v1-plan.md)。
依据：[docs/eval-research.md](eval-research.md)  
状态：v0.1 已执行完成；v1 扩展到 200+80 的真实业务 holdout 仍待真实 pilot 语料与第二标注人。

## 0. 目标

把评测从“51 条自造 fixture 的回归测试”升级为可以支撑发布决策的分层测试体系：

1. **公共锚点**：可复现的 Qasper validation 证据检索集，防止只对自家 fixture 过拟合；
2. **内部 holdout**：冻结的 AskQu 文档语料与查询，覆盖精确、改述、多文档、过滤、无答案、权限和生命周期；
3. **指标与不确定性**：证据/章节级指标、Wilson 置信区间、按文档/论文聚类的 bootstrap；
4. **有效性验证**：用故意做坏的检索器和变异测试证明测试集有辨别力；
5. **回归门禁**：保留 51-case synthetic baseline 作为 PR 级快速回归。

核心原则：

- 公开集只提供外部信号，不替代内部语料/ACL 验收；
- holdout 在冻结后不用于调阈值、不改题面来迁就系统；
- 不把 LLM judge/答案准确率作为检索主指标；
- 不把 OpenViking 的 AGPL 代码复制进 AskQu（Apache-2.0）。

## 1. 测试集分层

| 层 | 内容 | 规模（本版） | 频率与用途 |
|---|---|---|---|
| L0 | Go 单元/集成测试、ACL/RRF/provider 契约 | 现有测试集 | 每次提交；确定性正确性 |
| L1 | synthetic baseline `eval/queries.1.0.jsonl` | 16 docs / 45 chunks / 51 cases | 每次 PR；快速回归，不作为效果证明 |
| L2 | Qasper validation 公共锚点 | 281 papers → 4,352 section docs / 895 条门禁题（另有 32 条多 gold 暂排除、60 条 unanswerable 留作回答充分性） | 发布/模型或阈值变更；外部证据检索信号 |
| L3 | AskQu 文档内部 holdout v0.1 | 13 files → 200 section docs / 81 cases（66 answerable + 15 negative） | 发布候选；内部证据检索/过滤/无答案/ACL 主验收 |
| L4 | 答案忠实度/引用支持度（可选） | 待接入 | 后续补充，只作报告，不作检索主门禁 |

## 2. L2：Qasper 公共锚点

### 2.1 数据与固定方式

- 源：QASPER v0.3 validation，CC BY 4.0；281 papers / 1,005 questions。
- 固定 `eval/qasper-public/validation.parquet`，SHA-256 写入 `prepare.py` 与 `DATASET_NOTICE.md`。
- 语料转换：每篇论文拆成 section 文档（另含 Abstract 与 Figures/Tables caption 文档），共 4,352 docs。
- 查询：`In the paper "<title>", <question>`，显式说明它是**已知论文上下文下的 section evidence retrieval**，不是跨论文文档找源。
- 标签：每条 evidence 段落映射到包含它的最小 section；2,085/2,085 evidence 成功映射。
- 895 条进入主门禁（每题 gold section ≤3）；32 条多 gold 放入 `queries.excluded-multi-gold.jsonl` 待人工审查；60 条全标注 unanswerable + 18 条无 evidence 题保留在 `unanswerable.jsonl` / 源数据中，后续做答案充分性，不混入检索 no-answer 指标。

### 2.2 输出文件

```text
eval/qasper-public/
  validation.parquet
  DATASET_NOTICE.md
  prepare.py                 # 校验 sha256，生成 fixture/queries/stats
  queries.jsonl              # 生成后可提交；895 门禁题
  queries.excluded-multi-gold.jsonl
  unanswerable.jsonl
  manifest.json              # kbevalseed 输出的 doc_key -> doc_id
  report.json
  REPORT.md
```

`fixture.json`（约 8MB）由 `prepare.py` 确定性生成，默认放 `.cache/eval/qasper-public/`，不提交整份大 JSON；数据和生成器已固定，可重现。

### 2.3 运行方式

```bash
# 需要一次性 eval DB；embedding server 使用本地 BGE-M3 + MPS
PYTHONPATH=$PWD/.cache/py python3 eval/qasper-public/prepare.py

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_qasper_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbevalseed -fixtures .cache/eval/qasper-public/fixture.json \
  -manifest eval/qasper-public/manifest.json -reset

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_qasper_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbeval -queries eval/qasper-public/queries.jsonl \
  -manifest eval/qasper-public/manifest.json -user alice -k 10 \
  -json eval/qasper-public/report.json

python3 eval/tools/report_stats.py \
  --queries eval/qasper-public/queries.jsonl \
  --report eval/qasper-public/report.json
```

## 3. L3：内部 holdout v0.1

### 3.1 冻结语料

- 来源：AskQu 仓库 13 篇 Markdown 文档（README、用户/管理员手册、设计、摘要设计、评测文档、K8s 部署文档、loadtest 等），排除 `PROGRESS.md`。
- 按与 chunker 相同的 Markdown heading 规则拆成 200 个 section 文档。
- 元数据由冻结 fixture 固定：
  - `docs/eval-research.md`（20 sections）→ `restricted`，`security-secret` 组，用于 ACL 用例；
  - `loadtest/README.md`（2 sections）→ `deprecated`，用于生命周期用例；
  - 其余按 file/section 分配 `doc_type`、`domain`、`tag`，用于 filter 用例。
- 冻结文件：`eval/open-docs/fixture.json`、`eval/open-docs/sections.jsonl`、`eval/open-docs/queries.jsonl`（2026-12-30 由 `eval/internal/` 改名而来）。文档变更不应自动改变已发布的 holdout；新版本走新的版本号。

### 3.2 标注与覆盖（v0.1）

| bucket | n | 说明 |
|---|---:|---|
| exact | 15 | 配置项、API、错误码、命令 |
| fuzzy | 16 | 改述/中文问题 |
| mixed | 10 | 精确 token + 自然语言 |
| multi | 10 | 需要多个 section 证据 |
| ambiguous | 5 | 多个合法答案/视角 |
| filter | 10 | `doc_type` / `domain` / `tag` |
| no_answer | 10 | 不支持/越界功能，期望空结果 |
| permission | 3 | 仅存在于 restricted 文档的查询，期望空结果且无泄漏 |
| lifecycle | 2 | 仅存在于 deprecated 文档的查询，期望空结果 |
| **合计** | **81** | **66 answerable + 15 negative** |

标注规则：
- 每条 answerable 给出 `doc_key`（section-level gold）；每题尽量只要求一个 section；
- 无答案/权限/生命周期用例显式记录预期空结果；权限/生命周期用例带 `must_not_return_keys`；
- 查询不直接复制标题；允许 exact bucket 使用真实用户会输入的标识符；
- **限制**：v0.1 是单标注人、自建语料；尚未具备两人独立标注与真实用户查询日志，不能冒充最终生产验收。v1 扩展需要真实 pilot 语料、第二标注人与 200+80 的规模。

### 3.3 输出与运行

```text
eval/open-docs/
  prepare.py                  # 冻结语料生成器（只在新版本时运行）
  sections.jsonl
  fixture.json
  queries.jsonl
  manifest.json
  report.json
  REPORT.md
```

运行方式与 Qasper 相同，数据库用 `kb_open_docs_eval`（旧名 `kb_internal_eval` 亦可），seed 使用 `eval/open-docs/fixture.json`、`eval/open-docs/manifest.json`，run 使用 `eval/open-docs/queries.jsonl`。

## 4. 指标与统计

`kbeval` 现有指标（保持兼容）：

- 文档级 `Hit@K`、`Recall@K`、`MRR`、二进制 `nDCG@K`；
- `section_hit`（指定 anchor 时）；
- `no_answer` 空结果率；
- `must_not_return` 泄漏数（硬门禁 0）。

本版对 section-level 语料（Qasper/internal）把每个 section 作为一个文档：gold doc = 证据所在 section，因此文档级 Recall@10 可直接解释为 section evidence recall@10 的代理指标。

新增 [eval/tools/report_stats.py](../eval/tools/report_stats.py)：

- 对 Hit / no_answer 输出 Wilson 95% 置信区间；
- 对 Recall / MRR / nDCG 做按簇 bootstrap（Qasper 按 paper，internal 按源文件，synthetic 按首个 gold doc）；
- 支持同一 query 集的 paired cluster bootstrap 差异比较。

## 5. 测试集有效性验证（必须执行）

对 L1/L2/L3 至少执行以下变异，并记录预期跌幅：

| 变异 | 预期信号 |
|---|---|
| 关闭 dense（`KB_EMBEDDING_MODE=off`） | fuzzy/跨语言、部分 exact 下降；no_answer 可能上升 |
| 关闭 lexical | exact/标识符 bucket 下降 |
| 关闭 ACL / 构造 restricted 泄漏 | `LeakCount > 0`，门禁必须失败 |
| 去掉 deprecated 生命周期过滤 | lifecycle 命中 forbidden docs |
| 调整/关闭 dense floor（如 0） | no_answer 假阳性上升 |
| 错误 chunking/删章节（如可构造） | section/recall 下降 |
| 随机排序基线 | MRR/nDCG 降至随机附近 |

如果某个变异没有让对应指标/桶变差，说明题目或指标不敏感，应补题或修正标注；不允许事后改 holdout 来让分数好看。

## 6. 验收门槛（v0.1 初始，待结果校准）

- 硬门禁：`LeakCount = 0`；任何 permission/lifecycle forbidden docs = 0；
- public anchor 和 internal holdout 全部记录结果、n、CI、失败类别；
- mutation 测试必须有可观察的差异；
- 不把 Qasper/LLM answer score 当作 AskQu 世界效果；发布报告必须同时列出 L1/L2/L3 与已知局限；
- expanded holdout 目标是 200–400 answerable + 50–100 negative，并完成双人标注后，才把它称为 v1 正式验收集。

## 7. 执行检查清单

- [x] 固定 Qasper validation 原文件、校验 sha256、写许可说明；
- [x] Qasper prepare：生成 section fixture、895 条门禁题、evidence 映射统计；
- [x] 冻结 AskQu 文档语料为 200 个 section（13 个源文件）；
- [x] 内部 holdout v0.1：81 条查询（66 answerable + 15 negative）；
- [x] 分析脚本：Wilson CI + cluster bootstrap + paired 比较；
- [x] Qasper baseline 运行与报告（[REPORT.md](../eval/qasper-public/REPORT.md)）；
- [x] open-docs holdout baseline 运行与报告（[REPORT.md](../eval/open-docs/REPORT.md)）；
- [x] lexical/dense/no-answer/ACL 变异测试与报告；
- [x] README / eval 导航更新、提交推送。

## 8. v0.1 执行结果摘要

- Qasper（895 answerable，275 paper clusters）：Hit@10 **0.809**
  [0.782, 0.833]，Recall@10 **0.742** [0.712, 0.773]，MRR **0.363**，
  nDCG@10 **0.438**，leak 0。lexical-only 变体 Recall 降至 0.472；dense-only
  升至 0.851，说明公共锚点对 dense 通道敏感且仍有提升空间。
- 内部 holdout（66 answerable + 15 negative，9 file clusters）：Hit@10
  **0.955**，Recall@10 **0.903** [0.854, 0.943]，MRR **0.699**，nDCG@10
  **0.728**，leak 0。lexical-only Recall 降至 0.568；dense-only MRR 升至
  0.789。
- 主要未解决风险：15 条 negative 中只有 1 条返回空结果；near-domain
  no-answer 会返回“相关但不回答”的文档（尤其品牌词 `AskQu` 触发词法命中）。
  这需要单独的 dev 集校准 lexical/dense floor 或增加 answerability 判定，
  本 holdout 保持冻结。
- 有效性验证：临时给 alice 放开 `security-secret` 产生 3 个 forbidden
  leak，`kbeval` 以非零退出；临时把 deprecated 文档置 active 产生 2 个
  leak，同样被门禁拦住。ACL/lifecycle 门禁不是空转。
