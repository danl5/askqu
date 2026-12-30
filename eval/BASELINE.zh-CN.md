[English](BASELINE.md) | **中文**

# 1.0 检索 baseline（2026-12-29）

这是 1.0 核心固定的、可重复的检索质量 baseline。它刻意与真实 pilot 内容分离：
同一套 16 篇文档语料和 51 条查询可以重新 seed 进一次性数据库，几秒内跑完。

## 复现

使用 URL 路径包含 `eval` 的一次性数据库——`kbevalseed -reset` 会拒绝 drop 任何
其他数据库。先启动本地 BGE-M3 embedding 服务
（见 [README](../README.md#本地语义检索bge-m3--pgvector)）。

```bash
KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
KB_EMBEDDING_MODEL="BAAI/bge-m3" KB_EMBEDDING_DIM=1024 \
go run ./cmd/kbevalseed \
  -fixtures eval/fixtures/corpus.1.0.json \
  -manifest eval/baseline-manifest.json -reset

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
KB_EMBEDDING_MODEL="BAAI/bge-m3" KB_EMBEDDING_DIM=1024 \
go run ./cmd/kbeval \
  -queries eval/queries.1.0.jsonl \
  -manifest eval/baseline-manifest.json \
  -user alice -k 10 -json eval/baseline-report.json
```

`kbevalseed` 会在 `all-employees` 中创建 `alice`、一个 `security-secret` 组、
16 篇 active/deprecated/restricted 文档、chunks、embeddings，以及一份
doc-key -> UUID manifest。查询引用 `doc_key`（而非临时 UUID），并通过
manifest 解析。

## 文件

- [fixtures/corpus.1.0.json](fixtures/corpus.1.0.json) — 16 docs、45 chunks、
  6 domains、7 doc types、tags；1 篇 restricted 文档和 1 篇 deprecated 文档
- [queries.1.0.jsonl](queries.1.0.jsonl) — 51 条金标用例
- [baseline-manifest.json](baseline-manifest.json) — 本次运行的 doc-key -> UUID + anchor 映射
- [baseline-report.json](baseline-report.json) — 完整的逐用例报告
- [ablation-lexical-only-report.json](ablation-lexical-only-report.json) — 相同查询、关闭 dense 的运行

## 覆盖（51 例）

| bucket | n | 覆盖内容 |
|---|---:|---|
| exact | 11 | 错误码、符号、路径、命令、指标；section anchor |
| fuzzy | 11 | paraphrase；2 条中文查询（dense-only） |
| mixed | 8 | 标识符 + 上下文 |
| ambiguous | 5 | 两篇均有效的文档；两篇 gold 文档都带 anchor |
| filter | 6 | domain / doc_type / tag / applies_to；filter 排除 must-not-return 文档 |
| no_answer | 5 | 语料中不存在的词；期望返回空 |
| permission | 3 | restricted 文档绝不能返回给 alice（must_not_return） |
| lifecycle | 2 | deprecated 文档不得返回 |

每条 answerable 用例至少有一个 anchor（41 个受检 section）。所有 filter 用例
都带 `must_not_return` 干扰项。`channels` / `degraded` 字段由 `kbeval` 按用例
记录。

## 结果 — hybrid（默认）

`51 cases; 41 answerable; 10 expected-empty`：

| 指标 | 值 |
|---|---:|
| Hit@10 (answerable) | 1.000 |
| Mean recall@10 | 1.000 |
| MRR | 0.984 |
| nDCG@10 | 0.982 |
| section hit | 41/41 = 1.000 |
| leak count | 0 |
| no-answer correct | 10/10 = 1.000 (5 no_answer + 3 permission + 2 lifecycle) |

| bucket | Hit@10 | Recall@10 | MRR | nDCG@10 | section hit | expected-empty correct | leaks |
|---|---:|---:|---:|---:|---:|---:|---:|
| exact | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | — | 0 |
| fuzzy | 1.000 | 1.000 | 0.939 | 0.955 | 1.000 | — | 0 |
| mixed | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | — | 0 |
| ambiguous | 1.000 | 1.000 | 1.000 | 0.950 | 1.000 | — | 0 |
| filter | 1.000 | 1.000 | 1.000 | 1.000 | 1.000 | — | 0 |
| no_answer | — | — | — | — | — | 5/5 | 0 |
| permission | — | — | — | — | — | 3/3 | 0 |
| lifecycle | — | — | — | — | — | 2/2 | 0 |

仍保留少量排序瑕疵，并刻意留在 baseline 中：
`q-ambig-004` 的第二篇 gold 文档排在第 6 位（nDCG 0.832）；
`q-ambig-005` 的第二篇 gold 文档排在第 3 位（nDCG 0.920）；
`q-fuzzy-002` 把 refund reference 排在第 3 位，位于 payment retry
runbook 和 gateway FAQ 之后（MRR 0.333）。Hit 和 recall 仍为 1.0，且这些
信号不会被总体平均掩盖。

本次 hybrid 运行包含文档级 L0 summary channel：`channels` 包含 `summary`。
authored/frontmatter 摘要保留在 chunk 上下文中；LLM 生成的摘要从 chunk 的
`SearchText` 中排除，仅存在于 L0 索引
（见 [docs/summary-design.md](../docs/summary-design.md)）。

## Dense-score floor

没有 score floor 时，dense 通道对**每个**查询都返回其 top-40 邻居；首个
baseline 的 no_answer 正确率为 0/5，非泄漏的 negative bucket 返回了任意公开
文档。校准后的 floor `KB_DENSE_MIN_SCORE=0.50`（默认值，见
`internal/retrieval/config.go`）使该 fixture 达到 10/10 expected-empty 用例
正确、0 泄漏，同时 answerable recall 保持 1.0。该阈值是在本 fixture 上选定的；
更换 embedding 模型时需重新检查，并且在把绝对数字当作通用质量结论之前，应使用
独立的 holdout 集。

## Lexical-only ablation（KB_EMBEDDING_MODE=off）

Hit@10 0.927、recall 0.915、MRR 0.869、nDCG@10 0.879、section hit 0.927；
no-answer 10/10、leak 0。dense 改善了 fuzzy/符号覆盖（例如
`RefundService.createRefund`、两条中文查询）。该 ablation 还确认降级是安全的
且不会泄漏。

## 稳定性

baseline 在同一 seeded 数据库上跑了两次；两份 JSON 报告字节级一致
（sha256 `1c223c5fc54f64cd3a4bdc723ad8e78eb980d454e97598c6c659395b1051a912`）。
`kbevalseed` 从 `doc_key` 派生稳定 UUID，因此重新 seed 可复现相同的 ID、
tie-breaking 和报告。`baseline-report.json` 仍是快照；修改 fixture 后请用新的
manifest 重跑。

## 此处不覆盖

- 真实用户查询 / 真实语料质量；这是一个固定的回归 fixture
- Glean fallback（由其自己的 mock 测试覆盖）
- 发布门控的精确指标阈值；建议的首个门控：
  `-min-hit 1.0 -min-recall 0.95` 加上默认的 fail-on-leak
- 长期漂移/holdout 数据集与多人标注
