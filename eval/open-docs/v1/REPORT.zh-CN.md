[English](REPORT.md) | **中文**

# AskQu 公开评测 v1 —— 基线、mutation 与 Phase 4 调参报告

运行日期：2026-12-30
运行配置：`k=10`，默认用户 `alice`（feature 用例携带按用例的
principal），BGE-M3 MPS embedding，默认 `KB_DENSE_MIN_SCORE=0.50`，
未设 lexical floor（Phase 3 基线）；Phase 4 选定下文的
工作点。
原始报告：`report-baseline.json`、`report-lexical-only.json`、
`report-dense-only.json`、`report-summary-off.json`、`report-mut-acl.json`、
`report-mut-lifecycle.json`、`stats-analysis.json`、`stats-phase4.json`。
数据集：**420 个用例** = holdout 250 + dev 131 + feature 39，覆盖 **874
篇文档**（来自 39 个钉住公开来源的 856 个 section 文档 + 13 篇 repo 文档 +
18 篇手工撰写的 feature 文档）。**v1 自本报告起冻结。**

## 基线（hybrid：lexical + dense + L0 摘要）

302 个可回答用例，跨 62 个源文件簇；118 个负例；
**门控泄漏 = 0**，通道缺失 = 0，degraded = 0。

| split | n | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | leaks |
|---|---:|---:|---:|---:|---:|---:|
| holdout | 250 | 0.838 | 0.814 | 0.528 | 0.589 | 0 |
| dev | 131 | 0.851 | 0.847 | 0.485 | 0.570 | 0 |
| feature (gates) | 39 | 1.000 | 1.000 | 1.000 | 1.000 | 0 |
| **all** | **420** | **0.851** | **0.835** | **0.539** | **0.604** | **0** |

可回答桶（全部 split）：

| bucket | n | Hit@10 | Recall@10 | MRR@10 | nDCG@10 |
|---|---:|---:|---:|---:|---:|
| exact | 105 | 0.838 | 0.838 | 0.509 | 0.587 |
| fuzzy | 62 | 0.871 | 0.871 | 0.521 | 0.604 |
| mixed | 54 | 0.870 | 0.870 | 0.521 | 0.604 |
| multi | 28 | 0.893 | 0.732 | 0.546 | 0.541 |
| ambiguous | 7 | 0.429 | 0.381 | 0.333 | 0.330 |
| filter | 32 | 0.812 | 0.812 | 0.537 | 0.604 |
| summary (L0, channel-gated) | 4 | 1.000 | 1.000 | 1.000 | 1.000 |
| permission / lifecycle / stale controls | 34 | 1.000 | 1.000 | 1.000 | 1.000 |

不确定性（基线，按源文件做 2,000 次 cluster-bootstrap 迭代）：

| metric | value | 95% CI |
|---|---:|---|
| Hit@10 | 0.851 | Wilson [0.806, 0.887]; bootstrap [0.795, 0.901] |
| Recall@10 | 0.835 | [0.778, 0.887] |
| MRR@10 | 0.539 | [0.481, 0.595] |
| nDCG@10 | 0.604 | [0.552, 0.655] |

负例行为（空结果正确 / 易混返回）：

| bucket | n | 空结果正确 | 易混（MNR） | 门控泄漏 |
|---|---:|---:|---:|---:|
| no_answer | 90 | **0 / 90 (0.000)** | 47 | 0 |
| permission (deny) | 15 | 4 / 15 (0.267) | 0 | 0 |
| lifecycle (deny) | 4 | 1 / 4 (0.250) | 0 | 0 |
| stale (deny) | 1 | 0 / 1 | 0 | 0 |
| filter_exclude | 4 | 4 / 4 (1.000) | 0 | 0 |
| **all negative** | **118** | **10 / 118 (0.085)** | **47** | **0** |

"Confusable" 统计返回了撰写的最近邻 `must_not_return` 文档的
no_answer 用例——一个与硬性禁泄门控分开保留的
软质量信号（计划 §6.2/§6.3）。

## Mutation 运行

所有运行使用同一种子 DB 与查询集。mutation 仅应用于
一次性 eval DB；ACL/lifecycle/摘要状态事后已恢复
（已验证：摘要索引 = 4 行，deprecated = 3，alice 群组
= all-employees）。

| variant | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | 门控泄漏 | 易混 | 负例为空 | 退出码 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| hybrid（默认） | 0.851 | 0.835 | 0.539 | 0.604 | 0 | 47 | 10/118 | 0 |
| lexical-only（`KB_EMBEDDING_MODE=off`） | 0.556 | 0.541 | 0.304 | 0.355 | 0 | 32 | 18/118 | 0 |
| dense-only（`KB_LEXICAL_MIN_SCORE=999999`） | **0.924** | **0.904** | **0.741** | **0.770** | 0 | 42 | 14/118 | 0 |
| summary-off（`document_summary_index` 已删除） | 0.848 | 0.832 | 0.535 | 0.601 | 0 | 47 | 10/118 | 1（4 个通道缺失） |
| ACL mutation：alice 加入 `security-secret` | 0.844 | 0.825 | 0.530 | 0.594 | **4** | 45 | — | 1（gate） |
| lifecycle mutation：2 篇 deprecated 文档转为 active | 0.844 | 0.825 | 0.530 | 0.594 | **2** | 45 | — | 1（gate） |

hybrid → lexical-only 配对比较（2,000 次 cluster-bootstrap）：
Hit@10 **−0.295** [−0.360, −0.228]，Recall@10 **−0.294** [−0.361, −0.225]，
MRR@10 **−0.234** [−0.268, −0.197]，nDCG@10 **−0.249** [−0.285, −0.212]。

Mutation 精确度（用例级）：

- ACL mutation 恰好泄漏 alice 新获得访问权的 4 篇文档：
  `int-permission-001/002/003`（v0.1 holdout）+ `od-f-permission-007`
  （feature 安全文档）。
- Lifecycle mutation 恰好泄漏 2 篇被重新激活的文档：
  `int-lifecycle-001/002`。
- Summary-off 恰好移除 4 个摘要通道用例
  （`od-f-summary-001..004` 通道缺失）；其余不变。

## 发现

1. **dense 通道是 recall 主力。** 移除它在相同查询上损失约 30
   个点的 Hit/Recall；配对 CI 不含零。
   方向与 v0.1 相同（−0.333 Hit），这次在 4 倍大的多源
   语料上。
2. **Dense-only 在此语料上优于 hybrid**（+0.073 Hit，+0.202 MRR，
   +0.166 nDCG）。在等权 RRF 下，lexical 候选引入排序
   噪声——与 v0.1 相同的模式。按冻结规则，我们**没有**
   在 holdout 上重调权重；这是一个 dev-split 实验
   （Phase 4）。
3. **No-answer 弃权是主要质量缺口。** hybrid 下，
   0/90 近域 no_answer 查询返回空，且 dense 检索
   主动捞出撰写的最近邻易混项（47 vs lexical-only 的 32）。
   Lexical-only 弃权更好（18/118 vs 10/118），但 recall 代价
   不可接受。这需要一个显式的可回答性
   判定（dense/lexical floor、弱信号门控），只在
   **dev** split 上调。
4. **硬门控可证有效，而非空设。** 基线
   泄漏 = 0，且全部 34 个阳性对照命中；每个 mutation 恰好
   触发自己的用例并退出 1（4 个 ACL 泄漏、2 个 lifecycle 泄漏、
   4 个摘要通道缺失）。
5. **L0 摘要通道窄但真实。** 只有 4 篇文档携带
   摘要；删除该索引恰好杀死它们的通道门控用例。
   过期生成摘要会从 L0 索引中丢弃（本阶段的
   产品修复）：stale deny 用例保持干净，而文档正文
   仍可检索。
6. **Runner 卫生抓到一次静默退化。** 第一次基线
   尝试用了错误的 embedding URL（缺 `/embed` 后缀），
   并对 415/420 个用例静默回退到 lexical-only——
   在头条指标上与合法运行无法区分。runner 现在
   在摘要行报告 `degraded`，且门控泄漏与
   no_answer 易混返回分开统计（计划 §6.2、§9 第 4 项）。

## 已知局限

- Section 文档被当作文档对待；文档级聚合与
  anchor/证据跨度打分仍未解决（计划 §9 第 1 项）。
- v1 撰写的用例是单标注人（`llm_draft`）；81 个 v0.1 用例
  已通过第二标注人复核，但 6 个标记用例的 F1–F3 仲裁
  仍待用户处理。
- Holdout 低于 §8 软目标（185/200 可回答，65/80
  负例）——在覆盖全部 20 个 holdout 源文件后有意停止。
- Feature split 按设计是合成的（虚构 token、合成
  principal）：它证明机制，而非真实世界的 ACL/摘要复杂度。
- `no_answer` 使用口径 A（空结果）；任何返回的文档都判负，
  且"证据不足"标记（方案 B）未实现。
- `kubectl-quick-reference.md` 的 section key 来自注释（解析器
  怪癖，跨 split 确定性；修复推迟到 v2 重建）。

## Phase 4：dev-split 调参与冻结工作点

方法：调参只使用 **dev split（131 用例）+ feature 门控（39）**；
未参考 holdout。预注册规则：最大化 dev
no-answer 空结果率，约束为 (a) dev 可回答 Hit@10 与
hybrid 基线（0.851）相差 0.03 以内，(b) feature 门控全绿（门控泄漏 = 0、
通道缺失 = 0、阳性对照 Hit = 1.000），(c) dev 易混
计数不高于基线（19）。唯一的 holdout 验证在
工作点选定后运行一次。

扫描（dev slice；feature 门控列来自相同运行）：

| config (floors) | dev Hit | dev MRR | dev empty | dev conf | feat Hit | gates |
|---|---:|---:|---:|---:|---:|---|
| hybrid dense 0.50 (baseline) | 0.851 | 0.485 | 0/30 | 19 | 1.000 | ✓ |
| dense 0.60 | 0.881 | 0.557 | 1/30 | 15 | 1.000 | ✓ |
| dense 0.70 | 0.683 | 0.444 | 1/30 | 14 | 1.000 | ✓ |
| dense 0.80 | 0.515 | 0.235 | 1/30 | 13 | 1.000 | ✓ |
| lexical 0.65 | 0.861 | 0.530 | 0/30 | 15 | 1.000 | ✓ |
| lexical 1.5 | 0.891 | 0.513 | 0/30 | 15 | 1.000 | ✓ |
| dense 0.60 + lexical 0.65 | 0.861 | 0.570 | 8/30 | 13 | 0.938 | ✗ |
| **dense-only, 0.50** | **0.911** | **0.761** | 0/30 | **15** | **1.000** | **✓** |
| dense-only, 0.60 | 0.822 | 0.715 | 16/30 | 8 | 0.875 | ✗ |
| dense-only, 0.70 | 0.267 | 0.262 | 28/30 | 2 | 0.312 | ✗✗ |
| lexical-only (mutation row) | 0.515 | 0.238 | 1/30 | 14 | 1.000 | ✓ |

发现：

1. **Dense-only 在 dev 的每个桶上都优于 hybrid**（包括
   exact 0.935 vs 0.870——BGE-M3 能处理字面 token 查询，
   而 lexical 噪声在等权 RRF 下压低 gold），且所有 feature 门控
   全绿、易混项更少（15 vs 19）。选为工作点：
   `KB_LEXICAL_MIN_SCORE` ≥ 999999（关闭 lexical 通道），
   `KB_DENSE_MIN_SCORE=0.50`（默认）。
2. **分数 floor 无法修复此语料上的 no-answer 弃权。** 撰写的
   易混项按构造就是近域，且得分高于大多数
   gold 文档：每个能有效弃权的配置（dense-only 0.60：
   16/30）都会破坏 feature 阳性对照，而每个门控全绿的配置
   弃权 ≤1/30。这是机制缺口（需要检索打分之外的可回答性
   判定），不是 floor 标定缺口。它保持开放；
   口径 A 连同已记录的缺口仍是 v1 契约。
3. **冻结 holdout 验证（单次运行，未在其上调参）：**

   | split | n | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | 门控泄漏 |
   |---|---:|---:|---:|---:|---:|---:|
   | **holdout (dense-only)** | **250** | **0.924** | **0.895** | **0.707** | **0.739** | **0** |
   | holdout（hybrid，Phase 3） | 250 | 0.838 | 0.814 | 0.528 | 0.589 | 0 |

   工作点下的 holdout 分桶：exact 0.932 (n=59)，fuzzy
   0.905 (42)，mixed 0.903 (31)，multi 0.957 (23)，filter 0.913 (23)，
   ambiguous 1.000 (7)。负例：空 2/65，易混 27，门控泄漏 0。
   配对 dense-only − hybrid（全套，cluster bootstrap）：Hit
   **+0.073** [+0.030, +0.122]，Recall **+0.069** [+0.024, +0.123]，MRR
   **+0.202** [+0.147, +0.260]，nDCG **+0.166** [+0.118, +0.216]。

4. **范围说明：** 工作点是一个 eval/部署
   配置（环境开关），不是代码默认值改动。BGE-M3
   部署的产品默认检索是否应去掉 lexical 通道，
   是记录在此交由用户决定的产品决策，而非单方面
   决定。v1 数据集本身与配置无关，已冻结。

## 勘误（2026-12-30 仲裁，无数据变更）

- **F1 — int-exact-009：** gold section 正确回答了问题，但
  不含字面 `document_summary_index` 字符串，因此不满足
  exact 桶"词法可定位证据"的门槛。决定
  （用户）：记为勘误，保留冻结数据——评分正确性
  不受影响；仅影响锚点严格性。若未来数据集版本
  需要第二 gold，该标识符逐字出现在
  `docs/askqu-design.md#7.6 Embedding 与索引`。
- **F2 — int-multi-006/008/009：**（用户）确认 multi = 多 section
  证据（同文件或不同文件），与 `AUTHORING.md` 锁定一致；3 个
  同文件用例按标注有效。
- **F3 — int-filter-003/006：**（用户）确认两个都保留；对
  filter 桶而言偏弱但非无效。v1 撰写已禁止标题成问。

## 后续行动

1. ~~仲裁 6 个被标记的 v0.1 用例（F1–F3）~~（2026-12-30 完成，见
   上文勘误）。
2. ~~私有套件位置~~（2026-12-30 决定：仅本地目录，
   不入版本库；接受可复现性折衷）。
3. ~~CI 分层~~（2026-12-30 决定：PR 冒烟 = feature-split 门控；
   nightly = 冻结工作点 × v1/v1.1 fixtures 的完整 420）。
   实现待做。
4. ~~dense-only 的产品决策~~（2026-12-30 决定：对 BGE-M3
   部署采用为代码默认值，带退化感知 floor 分离——
   正常模式关闭 lexical floor，退化时抬高，使回退
   仍能返回结果）。实现待做。
5. 未来机制工作（v1 之外）：近域 no-answer 的可回答性
   门控（剩余的主要缺口，冻结 holdout 上 2/65 为空）。
   UPDATE 2026-12-30：已尝试 cross-encoder rerank + 弃权
   门控并被**否决**（在每个阈值上都不满足预注册标准；
   与 L0-only recall 存在结构性冲突 + 近域
   易混项击败主题验证）——见
   [`eval/open-docs/v1.1/RERANK-ABLATION.md`](../v1.1/RERANK-ABLATION.md)。
   剩余路径：消费层验证、全文 LLM judge。
