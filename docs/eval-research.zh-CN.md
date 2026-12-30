[English](eval-research.md) | **中文**

# 检索评测调研与建议

日期：2026-12-30  
状态：调研结论，待实施  
目标：回答“OpenViking 的测试是否适合 AskQu；现有公开集怎么用；自建测试集怎样才算可信”。

执行：见 [eval-plan.md](eval-plan.md) 与 [eval/qasper-public/REPORT.md](../eval/qasper-public/REPORT.md)、[eval/open-docs/REPORT.md](../eval/open-docs/REPORT.md)。

## 0. 结论

**没有一个现成公开测试集可以直接证明 AskQu 的检索效果。建议同时做三件事，而不是二选一：**

1. 保留当前 51-case synthetic baseline，定位为 **PR 级快速回归 smoke**，不作为效果认证；
2. 引入 **Qasper validation split** 作为第一个公共证据检索锚点，先做小规模 pilot，再决定是否纳入常规门禁；
3. 做 **内部盲测 holdout** 作为真正的主验收集，覆盖真实语料、中文/英文、多文档、过滤、无答案和 ACL；
4. 用“故意做坏的检索器”验证这套题确实有辨别力，并把样本量/置信区间写进报告。

OpenViking 的价值主要在评测工程与公开数据来源，而不是它的分数或框架可以直接套到 AskQu。它的 `benchmark/RAG` 是端到端 RAG（检索 → 生成答案 → LLM 评分）框架，不是 chunk/摘要索引的检索质量评测。**不要复制其代码**：OpenViking 是 AGPL-3.0，而 AskQu 是 Apache-2.0；可以借鉴评测方法和使用上游公开数据集，但适配器/评测器应由 AskQu 自己实现。

## 1. 当前 51-case baseline 能说明什么

现状（`eval/BASELINE.md`、`eval/baseline-report.json`）：

- 16 docs / 45 chunks / 51 cases；41 answerable、10 expected-empty（5 no_answer + 3 permission + 2 lifecycle）。
- Bucket：exact 11、fuzzy 11、mixed 8、ambiguous 5、filter 6。
- Hybrid：Hit@10=1.0、Recall=1.0、MRR=0.9837、nDCG=0.9817、section 41/41、leak 0、expected-empty 10/10。
- 所有 query 是项目内固定 fixture；`KB_DENSE_MIN_SCORE=0.50` 也是在这套 fixture 上定的；`eval/BASELINE.md` 已明确提示“use a separate holdout set before treating absolute numbers as general quality”。

它做得好的地方：确定性 seed/UUID、按 bucket 报告、`must_not_return` 权限门禁、无答案与 lifecycle、逐题 JSON 报告。这些应保留。

但它还不足以建立“真实世界检索效果好”的信心：

- **规模太小、覆盖偏斜**：41 个 answerable query 实际只覆盖 14 篇文档，最多的一篇对应 8 个 query；同一文档内的多个 query 和同一作者的设计不是独立样本。
- **统计不确定性很大**：41/41 的 Hit@10 用 Wilson 95% 区间约 **[0.914, 1.0]**；样本量根本不能区分 90% 和 100%。如果 400 条左右且约 90%，区间仍约 ±3 个百分点；同一文档多个 query 还要按文档聚类 bootstrap，实际精度更低。
- **天花板效应**：Hit/Recall 都是 1.0，只剩 MRR/nDCG 的排序问题，很难检测新能力（例如 summary 索引）带来的改进，也无法说明还能泛化到未见 query。
- **标签类型单一**：目前 section hit 是“top-K 内是否命中某条 anchor”的布尔值，evidence 只到 anchor；没有多证据 span recall、证据支持度、跨文档多证据覆盖率等指标。
- **同源风险**：corpus、query、bucket 都由项目自己设计，阈值也在同一份数据上选；很容易“题目刚好适合当前 chunker/RRF”。这不是作弊，但属于 in-sample 验证。
- **缺少“测试集本身有效”的证据**：需要证明它能区分 lexical-only、dense-only、无 summary 通道、无 ACL、错误 chunking 等不同实现。

**定位**：它适合当单元/回归测试，失败就阻止合并；不适合当“对外效果证明”。

## 2. OpenViking 的测试到底是什么

调研版本：volcengine/OpenViking `main`（2026-12-30 读取）。官方 [benchmark 总览](https://github.com/volcengine/OpenViking/blob/main/benchmark/README_zh.md) 明确区分三条路径：

| 子套件 | 测什么 | 对 AskQu 是否适用 |
|---|---|---|
| `benchmark/RAG` | 资料摄取 → 检索 top-k → LLM 生成答案 → LLM judge；支持 Qasper、SyllabusQA、FinanceBench、Locomo，另有 BrowseComp-Plus 适配 | **部分适用**：可借鉴其数据适配器和指标字段，但不能直接作为 chunk/summary 检索验收 |
| `benchmark/locomo` | 多会话用户记忆（memory extraction / recall） | **不适用**；官方文档自己警告“测试 Memory 和测试 RAG 是两回事，不要用 RAG 测试记忆” |
| `benchmark/document_understanding` | OmniDocBench/PureDocBench 的图片/PDF→Markdown 版面、表格、公式 | **不适用**：那是文档解析，不是检索 |

### 2.1 RAG 分数的组成

OpenViking RAG 评估的核心是：

- 对每个问题检索 top-k（其公开示例 `retrieval_topk=5`），拼成 context；
- 让 LLM 按 dataset 模板生成答案；
- 计算 Answer F1、LLM judge 的 0–4 分、平均 evidence Recall，以及 token/延迟/摄取成本。

这意味着分数同时受 retrieval、chunk 拼接顺序、答案 prompt、生成模型、judge 模型影响。**同一套检索器换了答案 prompt 或 judge，分数就会变**，不能把它的总 Accuracy 当作 AskQu 检索器指标。

其 [`metrics.py`](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/src/core/metrics.py) 里的 `check_recall` 也不是标准 IR 的 `Recall@k`：它把多个 retrieved text 拼成一个字符串，对每条 evidence 做严格 substring 或 token coverage≥0.8 的“是否出现在上下文里”，然后取命中比例。**没有按排名加权的 nDCG、MRR，也没有证据出现的位次。**其 RAG README 自己明确写着“这里的 Recall 不是标准文档 Recall@k”。

### 2.2 三个会直接影响结论的适配细节

1. **Qasper adapter 把论文标题拼进问题**：`Based on the paper "{paper_title}", {question}`（[qasper_adapter.py](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/src/adapters/qasper_adapter.py)）。这使检索变成了“已知论文名的情况下找论文内证据”，不是“从所有文档中找对文档”。如果直接照搬，对我们全库文档级召回是过度乐观的；反过来，若删掉标题直接问，很多题又会因为 “this paper” 缺乏指代而不可回答。
2. **Qasper adapter 丢弃所有 annotation 都为 unanswerable 的题**（同上）。所以它的 RAG benchmark 基本没有 no-answer 指标，不能证明“无答案不乱返回”。
3. **FinanceBench 原始文档是 PDF**，要靠其文档理解管线先转 Markdown；SyllabusQA 也是教学材料且非商业许可；Locomo 是记忆评测。用它们比较 AskQu，会把 PDF/OCR/解析误差混进检索结论。

> 结论：**OpenViking 的 RAG harness 可以用于“端到端回答能力”的参考或 smoke，不适合当 AskQu 检索质量的主裁判。**它的数据源（尤其 Qasper）有复用价值，但要用 AskQu 自己的适配器。

### 2.3 许可

OpenViking 仓库为 **AGPL-3.0**（见 [LICENSE](https://github.com/volcengine/OpenViking/blob/main/LICENSE)）；AskQu 是 Apache-2.0。不要 vendor/复制它的 benchmark 代码或 adapter 的代码到本仓库（包括有实质改编的片段）。数据集要分别看各自许可：

- Qasper：CC BY 4.0；
- RAGBench：CC BY 4.0；
- FinanceBench 开源样本：CC BY-NC 4.0（不可当作无约束商业测试）；
- SyllabusQA：CC BY-NC-SA 4.0；
- T2Retrieval：Apache-2.0。

## 3. 值得选的公开测试集

| 数据集 | 实际规模 / 测什么 | 证据标注 | 对 AskQu 的用途 | 结论 |
|---|---|---|---|---|
| **Qasper** [数据集卡](https://huggingface.co/datasets/allenai/qasper) | 1,585 篇 NLP 论文、5,049 问题；官方 validation 281 篇 / 1,005 问题；论文全文 QA | paragraph evidence（另有 highlighted evidence）、extractive/free-form/yes-no/unanswerable | **公共证据检索锚点**：把论文 JSON 转 Markdown，测“已知论文的 chunk/evidence 检索”；用 validation split 固定子集 | **首选，先做 pilot**；不是全库文档检索，也不是 ACL 验证 |
| **FinanceBench** [repo](https://github.com/patronus-ai/financebench) | 公开样本 150 QA / 约 84 份财报 PDF（官方完整集 10,231 Q）；数字计算/金融问答 | evidence_text、page、justification | 长文档数字证据、金融域；需 PDF→Markdown，且 CC BY-NC 4.0 | 第二阶段可选，不作为基础门禁 |
| **SyllabusQA** [论文](https://arxiv.org/abs/2403.14666) | 39 份课程大纲 / 5,078 问题 | 课程材料的答案证据 | 教育领域、单文档问答；许可 NC-SA | 暂不选 |
| **RAGBench** [论文](https://arxiv.org/abs/2407.11005) / [数据卡](https://huggingface.co/datasets/galileo-ai/ragbench) | ~100k RAG 样例、12 子集、5 行业；答案句子支持/relevance 标注，样本自带候选 documents | sentence-level supporting/relevant sentences | 适合做 **答案忠实度/归属**、标注 schema 参考；自带候选文档不是全库检索 | 后续选做，不用于检索主验收 |
| **BEIR** [论文](https://arxiv.org/abs/2104.08663) | 18 个 retrieval 数据集的零样本基准；nDCG@10 等 | qrels | 只用于 **embedding 模型/检索模型选择**，不能验证 AskQu 的 ACL、chunking、summary 索引 | 模型选型可选 |
| **MTEB C/T2Retrieval** [任务页](https://leaderboard.mteb.org/tasks/T2Retrieval) | 大规模中文 passage retrieval，Apache-2.0 | qrels | 中文召回能力/embedding 模型的补充检查；语料非团队 Markdown | 需要中文覆盖时可选，不纳入每次 PR |
| **CRAG** [论文](https://arxiv.org/abs/2406.04744) | 4,409 QA、5 域、8 类；web search/KG mock API | 事实答案、检索器判分 | 端到端 RAG 评测；不是闭集内部语料 | 暂不作为 AskQu 主验收 |
| **BrowseComp-Plus** [repo](https://github.com/texttron/BrowseComp-Plus) | 带 corpus + qrels 的复杂检索集；OpenViking 已加适配 | qrels、evidence、gold docs | 未来做大规模 agentic/硬检索压力测试；入库成本高 | 以后再做 |
| Locomo | 多轮对话用户记忆 | 对话证据 | 不测文档检索 | **不使用** |

**只选一个公开集的话选 Qasper**：它有真实的非作者问题、evidence span、unanswerable 和 CC BY 4.0，且论文结构可以自然转 Markdown。但它只能证明“证据检索有信号”，不能说“AskQu 团队知识库效果好”。

## 4. 推荐评测体系（3+1 层）

| 层 | 内容 | 频率 | 作用 |
|---|---|---|---|
| L0 | 单元/集成测试：ACL 求值、RRF、chunk anchor、来源保护、provider 契约 | 每次提交 | 快速、确定性保证 |
| L1 | 当前 51-case synthetic baseline | 每次 PR / 改动检索 | 快速回归，低于门槛/泄漏即失败 |
| L2 | 公共锚点：Qasper validation 的固定样本（先 100–200 问），可选 embedding 模型的 BEIR/T2Retrieval | 版本发布/模型变更 | 提供外部效度，避免只对自家 fixture 过拟合 |
| L3 | **内部盲测 holdout**（主验收） | 每次发布候选、定期滚动 | 真实语料、查询、中文/英文、多跳、过滤、无答案、ACL 的真正门禁 |
| L4（可选） | 端到端回答评分：引用支持度、groundedness、token 效率 | 单独报告 | 检查检索结果是否足够回答问题，不进入检索主指标 |

检索主指标建议：

- `DocRecall@k`、`MRR@10`、`nDCG@10`（binary relevance 与 graded relevance 分开报告）；
- **EvidenceRecall@k** = 被返回的 top-k section 覆盖的必需 evidence anchor/span 比例；同时报告 `AnyEvidence@k` 和 `AllEvidence@k`；
- **NoAnswerFP**：无答案题返回任意文档的比例（越低越好）；ACL/`must_not_return` 泄漏必须是 0；
- 对含 filters 的 query，报告“过滤条件遵守率”，并在指标中保留 bucket 分桶；
- P50/P95 延迟、查询 embedding 上游错误率、summary/embedding token 成本按 provider 分开记录；不要把延迟平均覆盖掉。

**为什么不能只看 LLM judge/Accuracy**：这是 OpenViking RAG README 自己也提示的混淆；而且 judge 不稳定、贵、不可复现。judge 可以作为 L4 的辅助信号，必须先与人工抽检对齐，不作为主门禁。

## 5. 内部 holdout 怎么造，才不是自嗨

### 5.1 先冻结语料，再写题

- 从真实、有代表性的文档快照建评测 corpus：跨多个来源/领域、中英混合、长短文档、重复/多视角、deprecated/stale、受限组。保留原始 ACL、权限组、状态。
- 至少留出一批“开发时没看过的文档”作为 final holdout；如果现实上只能按 query 切分，也要按 document 分组留出，同一文档的题不能跨 dev/test。
- 记录 corpus 的 commit/版本/hash；文档更新后报告过期，不悄悄重标。

### 5.2 Query 来源与标注

- **真实来源优先**：用户支持问题、Slack/工单/故障复盘里真实的提问、站会/访谈中“我记得有篇文档……”的说法。先收集原话，再校准成可评测 query。
- **Constructed 补充**（用 LLM 起草可以，但必须人工验收）：每个 query 至少写：
  - `query`（用户会怎么问，不能复制标题）；
  - `bucket`（exact / paraphrase / mixed / multi-doc / ambiguous / filter / lifecycle / no_answer / permission）；
  - `gold`：必需 doc_id + 必需 anchor/evidence span；不要只写文档名；
  - `acceptable`（可选：真正合理的替代文档，和 required 区分）；
  - `must_not_return`（ACL/生命周期禁止的文档 id）；
  - `notes`（为什么答案是这些证据）。
- **至少两个独立标注者**，先标 20 条统一口径，然后 100% 双标或至少 20% 双标 + 争议仲裁；报告一致性（cohen's kappa / 分歧数）。每条 answerable 必须有可定位、足够支撑答案的 evidence span；证据不足或含混的题删掉，不要硬凑。
- **no_answer 要造得难**：不能只是“婚假”这种明显不相关词；要做近域负例：同一产品相邻版本、同一功能不存在、名字相似但无该属性、只有过时文档。每个 no_answer 记录“为什么没有答案”。
- **权限/生命周期不是顺带测试**：单独列 bucket；每个角色/组至少覆盖 positive 与 denied 情况，`must_not_return` 必须精确到文档 id。
- **不要泄漏**：query 里不出现标题全文或 anchor 原文；不要把检索输出或当前 summary 作为题面。对于用 LLM 从 chunk 造题，只能用于起草，必须由人验证“不看 context 也能问出这个问题”且不能把词面答案照抄。

### 5.3 建议配额（首个正式版本）

先做 **200 answerable + 80 negative**，证明流程后再扩到 **300–400 answerable + 100 negative**：

| 类别 | 首个目标 | 说明 |
|---|---:|---|
| exact 标识符/路径/错误码 | 50 | 测词法与字符保留 |
| 自然改述/跨语言 | 50 | 测语义与中文 |
| mixed（标识符 + 语境） | 30 | 最像真实 incident query |
| 多文档/多跳 | 25 | 必须返回多个证据；现行 baseline 几乎没有 |
| ambiguous（多个合法答案） | 20 | 标 gold 集合，不强行只有一个 |
| filter/scope/生命周期 | 25 | 显式 domain/doc_type/tag/status |
| summary 可回答（题面线索只在摘要） | 0 先观察 | 先设 10–20 条诊断切片，确认 L0 贡献 |
| **no_answer 近域负例** | 50 | 与 answerable 同等重要 |
| **permission** | 20 | 0 泄露硬门禁 |
| **lifecycle** | 10 | deprecated/superseded/source_deleted 不得返回 |

数值是起点不是教条；关键是每个 bucket 有最小 n，报告有置信区间，不要把 5 条 ambiguous 的 1.0 当“稳定”。

### 5.4 拆分与盲测

- 一份 `dev`（可查看、用于调阈值/调 RRF/写 prompt）与一份 `holdout`（不进开发循环）。
- Holdout 的文件负责人/目录权限与开发分离，版本锁定（hash/签名）；每次发布才跑，报告只给聚合指标和失败类别，不把逐题细节用于调参直到下次轮换。
- 若必须用 LLM 生成题：先让它基于文档写，再让另一个独立的人/模型审核“answerable、证据、无泄漏”；只允许人工确认的题进入 holdout。
- 轮换：每季度/每次大改后换 10–20% holdout，保留旧集防止漂移；每次报告固定版本。

### 5.5 用“变异测试”验证测试集有效

这是回答“造出来能不能检测”的关键。每个故意破坏都要让相应 bucket 明显变差：

| 故意破坏 | 预期应该掉分的指标 |
|---|---|
| 关闭 lexical 通道/把 BM25 权重置零 | exact/mixed/标识符 bucket |
| 关闭 dense/把向量换成随机或 wrong model | paraphrase/中文/跨语言 bucket |
| 关闭 summary 通道或清空 summary index | summary-sensitive slice；若没有掉分，说明题面不依赖摘要 |
| 去掉 ACL/`must_not_return` 检查 | leak > 0，必须失败 |
| chunk 不分段/错 anchor/截断正文 | EvidenceRecall/SectionHit |
| RRF 换成随机或只按 doc ID 排序 | MRR/nDCG 应显著下降 |
| 去掉 status 过滤 | lifecycle bucket 出现 forbidden docs |
| 调高 dense floor（如 0.8） | answerable 召回下降；同时 no_answer FP 下降，体现取舍 |

如果所有故意破坏都还拿高分，说明测试集太容易或指标没覆盖该能力；要加 hard negatives、paraphrase 和跨文档题。也要测**空转/随机检索**：不能偶然得高分。

### 5.6 样本量与统计

- 当前 41 个 answerable 的 95% CI 约 [0.914,1.0]；要测出 2–3 个点的改进，需要配对比对和更大的配对样本。首个正式 holdout 用 200–400 条 answerable，并同时收集 50–100 条负例；
- 报每个 bucket 的 n 与 Wilson 95% CI；MRR/nDCG 用 **按文档聚类的 bootstrap**（同一文档多题不独立）；
- 比较两个版本用同一组 query 的 paired bootstrap / permutation，报告差值与 CI，不要只看总平均；
- 先固定 3–5 个关键门禁（例如 leak=0、no_answer 不低于基线、exact recall 不下降），再看平均提升。目标值应在第一轮 holdout 上预先定，不能事后改。

## 6. 建议的落地顺序

### Step 1（先做，1–2 天）

- 下载 **Qasper validation**（281 papers / 1,005 questions，CC BY 4.0），自己写轻量适配器，不复制 OpenViking AGPL 代码。
- 固定先跑 100–200 问的小样本：raw question + 必要的论文指代；**不要直接把论文标题拼进 query 后再把它称为“全库文档检索”**。明确它测的是“给定论文/已知上下文时的 chunk 证据检索”。
- 从 raw questions 里挑包含 `unanswerable` 的题做负例（OpenViking adapter 默认丢了它们）。

### Step 2（主验收，1–2 周）

- 建一批内部 200 answerable + 80 negative 的盲测集（先标注 20 条试标，统一口径）。
- 先把当前 `kbeval` 补上 evidence/span 级指标与按文档 CI；`AcceptableDocs` 与 `Gold` 的语义要区分（当前实现把 acceptable 也算进 recall 的分母，规模化前要决定）。
- 用 §5.5 的 mutation 清单跑一次，确认每项都有预期跌幅。

### Step 3（稳定后）

- 每次 PR 跑 L0+L1（秒级）。
- 每次候选发布/模型/阈值变更跑 L2+L3；L4 只作为报告附录。
- 模型选型（BGE-M3 vs 其他本地/外部 embedding）在单独的 BEIR/T2Retrieval 子集和内部 holdout 上都看；阈值只在 dev 集调，holdout 不参与调参。

## 7. 不建议现在做的事

- 不把 OpenViking 的 `benchmark/RAG` 整套跑分搬进来当 AskQu 指标；它的分数受生成/裁判模型影响，而且依赖 OpenViking 服务与 AGPL 代码；
- 不用 Locomo / OmniDocBench 作为检索效果证明；
- 不直接把 FinanceBench/SyllabusQA 当主集（PDF/OCR 链路与许可证都不匹配）；
- 不继续只用 51 条同源 fixture 并把 1.0 当作质量证明；
- 不靠 LLM 自动生成几千条题而不人工审核——那只是把“自己出题、自己判卷”放大。

## 8. 来源（2026-12-30 访问）

- [OpenViking benchmark 总览（中文）](https://github.com/volcengine/OpenViking/blob/main/benchmark/README_zh.md)
- [OpenViking RAG 评测说明（中文）](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/README_zh.md)
- [OpenViking RAG metrics.py](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/src/core/metrics.py)
- [OpenViking Qasper adapter](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/src/adapters/qasper_adapter.py)
- [OpenViking LICENSE（AGPL-3.0）](https://github.com/volcengine/OpenViking/blob/main/LICENSE)
- [Qasper dataset card（CC BY 4.0）](https://huggingface.co/datasets/allenai/qasper)
- [FinanceBench repo（CC BY-NC 4.0 数据卡）](https://github.com/patronus-ai/financebench)
- [SyllabusQA（CC BY-NC-SA 4.0）](https://arxiv.org/abs/2403.14666)
- [RAGBench（CC BY 4.0）](https://arxiv.org/abs/2407.11005) / [data card](https://huggingface.co/datasets/galileo-ai/ragbench)
- [BEIR](https://arxiv.org/abs/2104.08663)
- [T2Retrieval (MTEB)](https://leaderboard.mteb.org/tasks/T2Retrieval)
- [CRAG](https://arxiv.org/abs/2406.04744)
- [BrowseComp-Plus](https://github.com/texttron/BrowseComp-Plus)
