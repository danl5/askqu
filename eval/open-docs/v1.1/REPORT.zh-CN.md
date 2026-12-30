[English](REPORT.md) | **中文**

# v1.1 报告 — summary-rich 变体(2026-12-30)

v1.1 回答了 v1 冻结时留下的悬而未决的问题:**v1 语料的 874 篇文档中
只有 5 篇带 L0 摘要,因此 "dense-only 优于 hybrid" 严格来说只对
summary-poor 语料成立。**生产环境的 AskQu 在设计上就是 summary-rich
的。v1.1 在全摘要覆盖下重新测试该工作点。

数据集:v1 fixture + 为全部 856 个章节文档生成的 LLM L0 摘要
(`summary_source: "llm"`);18 个 `feature/*` 机制文档逐字节相同;
与 v1 相同的 420 条查询、gold labels、split 和 principal。来源与
质量提醒(fixture 摘要是一个上界):见
[README.md](README.md)。Fixture diff 已验证仅含摘要变更;`validate.py`
0 错误。灌入的数据库 `kb_v11_eval`:874 篇文档、861 条摘要、摘要索引
860(1 个过期的 feature 文档被正确丢弃)、3 个已弃用。

## 2×2 通道消融(420 个用例,k=10,与 v1 相同的运行器/环境)

| Config | 摘要索引 | Hit@10 | Recall | MRR | nDCG | 门控泄漏 | Feature hit |
| --- | --- | --- | --- | --- | --- | --- | --- |
| hybrid(v1 默认) | 开 | 0.854 | 0.831 | 0.549 | 0.609 | 0 | 1.000 |
| hybrid | 关 | 0.854 | 0.831 | 0.543 | 0.605 | 0 | 0.938 |
| **dense-only(v1 工作点)** | 开 | **0.934** | **0.919** | **0.746** | **0.777** | 0 | **1.000** |
| dense-only | 关 | 0.921 | 0.901 | 0.738 | 0.767 | 0 | 0.938 |

"dense-only" = `KB_LEXICAL_MIN_SCORE=999999 KB_DENSE_MIN_SCORE=0.50`
(chunk-dense + summary-dense 通道)。"摘要关闭" = 灌库后截断
`document_summary_index`(之后已恢复;通过行数验证恢复)。

分 split 命中:hybrid holdout 0.849 / dev 0.842;dense-only holdout 0.930 /
dev 0.931;dense-only+summary-off holdout 0.924 / dev 0.911。原始报告:
`report-{hybrid,dense-only,summary-off,dense-only-summary-off}.json`;配对
bootstrap 置信区间:`stats-analysis.json`。

## 发现

1. **v1 工作点可泛化到 summary-rich 语料。** 在全摘要覆盖下,dense-only
   仍在每项指标上优于 hybrid;配对 cluster bootstrap 置信区间不含零
   (hybrid 的 hit −0.079 [−0.130, −0.036],MRR −0.197 [−0.256, −0.142])。
   用户对 v1 结论的质疑已得到解决:在该语料上,摘要覆盖率并不能挽救
   词法通道。

2. **摘要通道对通用检索的贡献很小。** 移除它使 dense-only 的 hit 变化
   −0.013 [−0.037, +0.008],hybrid 的 hit 变化 ±0.000 [−0.017, +0.016]
   ——置信区间均包含零。在该语料上,L0 索引并没有在 chunk-dense 已能
   找到的内容之外提供有意义的排序信号。

3. **摘要通道对其设计目的仍然是必需的。** 4 个 feature `summary` 用例
   召回的文档*只能*通过 L0 到达(内容中不携带任何查询表面特征)。
   没有该索引时:恰好 4 个通道未命中,feature hit 1.000 → 0.938,
   运行退出码为 1。有该索引时:两种配置下 feature hit 均为 1.000,
   各处 0 泄漏。

4. **fixture 等价性的交叉验证。** v1.1 的 dense-only+summary-off *精确*
   复现了 v1 的 dense-only holdout/dev 数字(holdout 0.924,dev 0.911)
   ——符合预期,因为 v1 几乎无摘要,这也确认了 v1.1 的查询/fixture 与
   v1 的差异仅在于摘要。

5. **no-answer 弃权不变**(no_answer 正确率 0.085 hybrid / 0.119
   dense-only;confusable 在各次运行中为 45–49)。这仍是 v1 报告中
   记录的已知机制缺口——摘要既不能修复它,也不会使其恶化。

## 结论

- 冻结的工作点(dense-only,dense 下限 0.50)现已在 summary-poor(v1)
  和 summary-rich(v1.1)两种语料上得到验证。产品决策(仅环境变量 vs
  代码默认值、区分降级场景的下限)仍由用户定夺——见 v1 REPORT 的
  next action 4。
- 生产中的摘要生成,其正当性来自 L0-only 召回和产品叙事
  (大纲/上下文),而非通用检索排序收益——至少在使用上界质量的摘要时
  如此。更弱的生产 summarizer 只会进一步减小(本已很小的)排序效应,
  因此该结论在这个方向上是保守的。
- v1.1 与 v1 组成一对冻结的回归对:未来任何检索变更都应在 feature
  门控下同时运行两个 fixture(相同查询)。

## 复现

```bash
# summaries were generated once via .tmp/gen_summaries.py (Glean batch,
# production-prompt style) and frozen into fixture.json; do not regenerate
# without bumping the dataset version.
createdb kb_v11_eval  # disposable PG, name must contain "eval"
go run ./cmd/kbevalseed -fixtures eval/open-docs/v1.1/fixture.json \
  -manifest eval/open-docs/v1.1/manifest.json \
  -principals eval/open-docs/v1.1/principals.json -reset -workers 4
go run ./cmd/kbeval -queries eval/open-docs/v1.1/queries.jsonl \
  -manifest eval/open-docs/v1.1/manifest.json -user alice -k 10 \
  -json report-hybrid.json            # + env per eval/README.md
```
