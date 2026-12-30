[English](README.md) | **中文**

# AskQu eval 数据集 v1.1 — summary-rich 变体

v1.1 = v1 语料 + **全覆盖**的 L0 摘要。其余一切——
420 条查询、gold labels、split、principal,以及 18 个 `feature/*`
机制文档——与 [v1](../v1/) 逐字节相同。基础方法论见 v1 的 `AUTHORING.md`
和 `REPORT.md`。

## 为什么

v1 的 874 篇文档中只有 5 篇带摘要,因此 Phase 3/4 的结论
("dense-only 优于 hybrid")严格来说只对 summary-poor
语料成立。生产环境的 AskQu 在设计上就是 summary-rich 的(每篇文档
一条 L0 摘要)。v1.1 弥补了这一缺口:当摘要通道真正有覆盖率时,
工作点是否依然成立?

## 与 v1 的差异

- 856 个章节文档(`sources/**`)各自增加了 `summary`,其
  `summary_source: "llm"`。
- 18 个 `feature/*` 文档未改动——它们的门控保持逐字节相同。

## 摘要来源

摘要由一个通用 LLM 助手于 2026 年 12 月生成,并**冻结进 fixture**。
生成提示词复刻了生产 summarizer 的系统提示词
(`internal/summarizer/prompt.go`):文档的主要语言、约 80–160 个
汉字 / 1–2 个英文句子、不重复标题、不用 Markdown、不超出文档内容的事实。

质量提醒:这些摘要是一个**上界**——生产中更小的摘要模型可能更弱。
请将 v1.1 的结果理解为"覆盖率良好的摘要通道",而不是对任何特定
summarizer 的预测。

## 运行

与 v1 相同的运行器和环境(`eval/README.md`),使用单独灌入的
数据库(`kb_v11_eval`)。全摘要覆盖下的通道消融:

| Run | Config |
| --- | --- |
| hybrid | v1 默认 |
| dense-only | `KB_LEXICAL_MIN_SCORE=999999 KB_DENSE_MIN_SCORE=0.50`(v1 工作点) |
| summary-off | 灌库后删除 `document_summary_index` |

结果:完成后见 `REPORT.md`(本目录)。
