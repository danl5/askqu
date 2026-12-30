[English](REPORT.md) | **中文**

# AskQu 内部 holdout v0.1 —— 基线与 mutation 报告

运行日期：2026-12-30  
运行配置：`k=10`，用户 `alice`，BGE-M3 MPS embedding，默认 `KB_DENSE_MIN_SCORE=0.50`，未设 lexical floor。  
原始报告：`report.json`、`ablation-*.json`、`stats-analysis.json`。
未在此集合上调任何参数。

## 基线

66 个可回答用例，跨 9 个源文件簇；15 个负例；**leak = 0**。

| bucket | n | Hit@10 | Recall@10 | MRR@10 | nDCG@10 |
|---|---:|---:|---:|---:|---:|
| exact | 15 | 0.933 | 0.933 | 0.595 | 0.674 |
| fuzzy | 16 | 0.938 | 0.938 | 0.667 | 0.732 |
| mixed | 10 | 1.000 | 1.000 | 0.783 | 0.839 |
| multi | 10 | 0.900 | 0.750 | 0.775 | 0.674 |
| ambiguous | 5 | 1.000 | 0.617 | 0.520 | 0.467 |
| filter | 10 | 1.000 | 1.000 | 0.833 | 0.876 |
| **all answerable** | **66** | **0.955** | **0.903** | **0.699** | **0.728** |

不确定性（基线，按源文件做 2,000 次 cluster-bootstrap 迭代）：

| metric | value | 95% CI |
|---|---:|---|
| Hit@10 | 0.955 | Wilson [0.875, 0.984]; bootstrap [0.900, 1.000] |
| Recall@10 | 0.903 | [0.854, 0.943] |
| MRR@10 | 0.699 | [0.615, 0.781] |
| nDCG@10 | 0.728 | [0.668, 0.787] |

负例：

| bucket | n | 空结果正确 | leak |
|---|---:|---:|---:|
| no_answer | 10 | **0 / 10** | 0 |
| permission | 3 | 1 / 3 | **0** |
| lifecycle | 2 | 0 / 2 | **0** |
| **all negative** | **15** | **1 / 15 (0.067)** | **0** |

## Mutation 运行

所有运行使用同一种子 DB 与查询集。mutation 仅应用于
一次性 eval DB；ACL/lifecycle 状态事后已恢复。

| variant | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | leaks | 负例为空 |
|---|---:|---:|---:|---:|---:|---:|
| hybrid（默认） | 0.955 | 0.903 | 0.699 | 0.728 | 0 | 0.067 |
| lexical-only（`KB_EMBEDDING_MODE=off`） | 0.621 | 0.568 | 0.404 | 0.425 | 0 | 0.133 |
| dense-only（`KB_LEXICAL_MIN_SCORE=999`） | 0.955 | 0.903 | **0.789** | **0.793** | 0 | 0.067 |
| dense floor 0 | 0.955 | 0.903 | 0.699 | 0.728 | 0 | 0.000 |
| dense floor 0.70 | 0.667 | 0.610 | 0.494 | 0.494 | 0 | 0.133 |
| ACL mutation：alice 加入 `security-secret` | 0.939 | 0.899 | 0.696 | 0.726 | **3** | —（gate 退出 1） |
| lifecycle mutation：deprecated 文档转为 active | 0.955 | 0.903 | 0.699 | 0.728 | **2** | —（gate 退出 1） |

hybrid vs lexical-only 配对比较：Hit@10 **−0.333**
[−0.432, −0.188]，Recall@10 **−0.335** [−0.431, −0.224]，nDCG@10 **−0.303**
[−0.377, −0.180]。

## 发现

1. **该集合对 dense 通道敏感。** 禁用 dense 后，相同查询上
   Recall@10 下降 33 个点；exact/fuzzy/mixed/multi
   各桶全部变动。lexical-only mutation 不只是噪声。
2. **Hybrid 在此语料上并非自动成为最佳排序器。** Dense-only
   在大致相等的 recall 下将 MRR 提高约 10 个点、nDCG 提高约 7 个点。
   当前的等权 RRF / lexical 噪声值得在单独的 dev 集上
   做实验；我们**没有**在这个 holdout 上改动权重。
3. **No-answer 是主要未解决的质量缺口。** 全部 10 个近域
   no-answer 查询以及大多数 permission/lifecycle 查询都返回了某个公开
   文档。例如：
   - “AskQu 的 iOS 移动端 App 在哪里下载？” → 返回 README 章节；
   - “如何配置 Okta 的 SAML 2.0 单点登录？” → 返回通用 Okta/设计
     章节；
   - “Kubernetes 部署使用的 Helm chart 仓库地址是什么？” → 返回通用
     Kubernetes 章节。
   可能的原因是词法匹配仅凭常见品牌词 `AskQu` / 领域术语就捞出文档，
   且默认 lexical floor 未启用。单靠 dense floor 无法修复，因为 lexical 命中仍会
   产生候选。这需要一个显式的可回答性/弱词法
   判定，并在**独立的 dev 集**上测试。
4. **安全/lifecycle 门控在存在时有效。** 基线下
   leak = 0。临时把 alice 加入 `security-secret` 会产生
   3 篇泄漏的禁看文档且 `kbeval` 退出码为 1；临时重新激活
   deprecated 文档会产生 2 次泄漏并退出 1。因此 `must_not_return` 门控
   可被证明是有效的，而非空设。
5. **Filter 测试健康。** 全部 10 个 filter 用例都在第 1 位命中正确的 gold
   section，MRR/nDCG 都很高。

## 已知局限

- **v0.1 规模小**：66 可回答 + 15 负例，来自仓库文档，而非真实
  pilot 文档/查询日志。低于后期 200–400 可回答的目标，且
  只有单一标注人；在将其称为生产验收证据之前，
  仍需第二独立标注人/仲裁。
- 除有意设为 restricted 的
  `docs/eval-research.md` 外，仓库文档全部可见；这测试了策略/ACL 路径，但未测试丰富的
  多组来源 ACL。
- 每个 section 文档被当作一篇文档；真实 AskQu 会把多个
  section 聚合到源文档下。此处未使用 `section_hit`（anchor）。
- `no_answer` 误报是要调优的策略决策，而不是
  删除负例的理由；保持 holdout 冻结，并为阈值/权重实验增设独立的 dev split。

## 后续行动（本 v0.1 未做）

1. 用真实 compute/storage 文档和记录的用户
   问题构建真实 pilot holdout；双人标注加仲裁；目标 200 可回答 + 80
   负例。
2. 在调 lexical floor / RRF 权重 / dense floor 之前先划分 dev 与 holdout。
3. 在 dev 上研究可回答性门控（弱词法分数、查询意图/答案
   检查）；衡量 recall 与 no-answer 的权衡。
4. 任何改动后在冻结的 v0.1 集上重跑本报告，并保留
   旧报告以供比较。
