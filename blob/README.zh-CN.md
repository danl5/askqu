[English](README.md) | **中文**

# blob/ — AskQu 决策日志

> 在线阅读：**<https://danl5.github.io/askqu/>**

散文，不是表格。这里每篇都从一个真实的问题或意外开头，走过我们实际
做的事，落在我们现在相信什么、为什么。有的短，有的绕；形态跟着故事
走，不跟模板走。共同点只有：每个论断背后都有数据或可复现的路径，
走错的路也留着，不编辑掉。

屋规：

- 只记已落定的事。发现、体悟、决策。开放问题和未验证的实验归 plan
  文档（`docs/eval-dataset-v1-plan.md`、HANDOFF 后续步骤）。
- 没有固定段落。需要表格就放表格，只需要三段话就只有三段话。
- 每个"暂缓"或"否决"都要说清什么会改变我们的想法——织在行文里，
  不是钉上去的表单字段。
- 脱敏：本仓库公开。私有 pilot 数据只能以 "private pilot corpus"
  引用数字——永不点名 repo、工单、集群、公司或内部域名。
- 双语：英文 canonical `X.md`，中文 `X.zh-CN.md`。两边都是人写的，
  成语习惯略有差异没关系。
- 文件名：`YYYY-MM-DD-slug.md`，日期是结论形成的日子。

## 条目

### 2026-12-31 — pilot 第二轮后续

- [两套语料，两个答案](2026-12-31-two-corpus-evaluation.zh-CN.md) —
  公开集与真实 repo 对 dense-only 结论相反；两者都对，只是关于不同语料。
- [第二轮到底定下来了什么](2026-12-31-evidence-grades-for-technical-decisions.zh-CN.md)
  — 一个被证明，一个被否证，一个未证，一个连错都谈不上。
- [摘要的两个职能](2026-12-31-summary-two-roles.zh-CN.md) — 我们测了其中
  一个。数字是零，而这个零需要小心地读。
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
