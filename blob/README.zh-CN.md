[English](README.md) | **中文**

# blob/ — AskQu 决策日志

博客式的决策记录（"blob"）：每个决策一个文件，趁上下文还热的时候写。
比 ADR 松散——欢迎叙述体，也允许事后追记"我们当时哪里错了"。
被记录下来的错误转弯，比没被记录的正确转弯更有价值。

## 约定

- 每决策一个文件，日期前缀：`YYYY-MM-DD-slug.md`。
- 双语：英文 canonical `X.md`，中文 `X.zh-CN.md`，顶部互链。
- 建议栏目（非强制）：上下文 / 决策 / 数据支持 / 取舍 / 效果 / 哲学 / 复检条件。
- 脱敏：本仓库公开。私有 pilot 数据只能以 "private pilot corpus" 引用
  数字——永不点名 repo、工单、集群、公司或内部域名。
- 只记已落定的事：blob 记录发现、体悟和决策。开放问题、未验证的假设、
  计划中的实验属于 plan/roadmap 文档（`docs/eval-dataset-v1-plan.md`、
  HANDOFF 后续步骤），不进 blob。
- 记录是暂停键不是墓碑：每个"否决"或"暂缓"的条目都要写明重新开启的
  触发条件。"复检条件"是决策的一部分，不算开放尾巴。

## 条目

### 2026-12-31 — pilot 第二轮后续

- [两套语料，两个答案](2026-12-31-two-corpus-evaluation.zh-CN.md) — 公开集
  与真实 repo 对 dense-only 结论相反；两者都对，只是关于不同语料。
- [给技术决策的论据分级](2026-12-31-evidence-grades-for-technical-decisions.zh-CN.md)
  — hybrid：确切；调阈值：确切否决；summary：未证；rerank：零数据。
- [摘要的两个职能](2026-12-31-summary-two-roles.zh-CN.md) — 检索职能已测
  （54 篇零增益）；token 经济职能仍是未验证的假设。
- [直接读 repo 的 agent vs 检索服务](2026-12-31-direct-read-vs-retrieval-service.zh-CN.md)
  — 整个产品的零假设，实测：29/31 vs 31/31。

### 2026-12-30 — 回填的早期决策

- [代码默认值不是部署推荐](2026-12-30-defaults-are-not-recommendations.zh-CN.md)
  — hybrid 保持为 env 开关，不进代码默认。
- [双通道 RRF，不用 LLM 路由](2026-12-30-two-channels-rrf-no-llm-router.zh-CN.md)
  — 确定性冗余优于学习型路由。
- [no_answer 的口径是空结果](2026-12-30-no-answer-means-empty.zh-CN.md) —
  最严格的拒答定义，是故意选的。
- [机制优先于调阈值](2026-12-30-mechanism-over-threshold-tuning.zh-CN.md) —
  被证明的天花板关闭搜索树的一整根分支。
- [relevance hint：拒答是消费层的职责](2026-12-30-relevance-hint-consumer-side-abstention.zh-CN.md)
  — 服务提供信号，不提供判决。
