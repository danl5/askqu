[English](README.md) | **中文**

# Qasper 公开证据检索锚点

本目录是 AskQu 检索评估的**公开锚点**。它不是 AskQu 内部语料,也不
测试 ACL、过滤器或 no-answer 行为。其目的是提供一个外部的、可复现的
信号,证明 AskQu 能从一个并非自己编写的语料中检索证据。

## 来源与范围

- 数据集:**QASPER v0.3 validation**,281 篇 NLP 论文 / 1,005 个问题。
- 许可证:**CC BY 4.0**;署名与来源信息见
  [DATASET_NOTICE.md](DATASET_NOTICE.md)。
- 语料转换:每个论文章节对应一篇 AskQu 原生文档,另加每篇论文一篇
  Abstract 文档和一篇 Figures/Tables 说明文字文档(共 4,352 篇文档)。
  固定的 parquet 和生成器已提交;生成的大文件 `fixture.json` 写入
  `.cache/`,无需提交。
- 查询格式:`In the paper "<paper title>", <question>`。
  这是刻意设计的**已知论文上下文下的证据检索**;它不是跨论文的
  文档选择基准。QASPER 的问题使用 "they/this paper",去掉标题会使
  许多问题产生歧义。
- 标签:每个标注的证据段落映射到包含它的最小论文章节。validation 中
  全部 2,085 个证据段落均已映射。
- 门控集:**895 个问题**,其 gold 集最多包含 3 个章节文档。
  - 32 个 gold 章节超过 3 个的问题在
    `queries.excluded-multi-gold.jsonl` 中,供人工审查。
  - 60 个全体标注者均认为无法回答的问题在 `unanswerable.jsonl` 中,
    供未来的答案充分性评估使用;它们不属于检索门控,因为语料仍然
    包含所引用的论文。

## 准备

```bash
# once, if pyarrow is not installed in your Python environment:
# PYTHONPATH=.cache/py python3 -m pip install pyarrow==18.1.0
PYTHONPATH=$PWD/.cache/py python3 eval/qasper-public/prepare.py
```

`prepare.py` 校验 parquet 的 SHA-256,并在 `.cache/eval/qasper-public/` 下
写出 `fixture.json`、`queries.jsonl`、`queries.excluded-multi-gold.jsonl`、
`unanswerable.jsonl` 和 `stats.json`。此处提交的查询文件是确定性输出的
副本。

## 运行

使用名称包含 `eval` 的一次性数据库(seeder 拒绝重置任何其他数据库),
以及一个运行中的 BGE-M3 embedding 端点:

```bash
psql -h localhost -p 55432 -U postgres -d postgres -c \
  'DROP DATABASE IF EXISTS kb_qasper_eval; CREATE DATABASE kb_qasper_eval;'

# start embedding server separately, e.g.:
# HF_HOME=$PWD/.cache/hf HF_HUB_OFFLINE=1 PYTHONPATH=$PWD/.cache/py \
#   python3 tools/embed_server.py --port 18095 --device mps

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_qasper_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbevalseed -fixtures .cache/eval/qasper-public/fixture.json \
  -manifest eval/qasper-public/manifest.json -reset -workers 8

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_qasper_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbeval -queries eval/qasper-public/queries.jsonl \
  -manifest eval/qasper-public/manifest.json -user alice -k 10 \
  -json eval/qasper-public/report.json

python3 eval/tools/report_stats.py \
  --queries eval/qasper-public/queries.jsonl \
  --report eval/qasper-public/report.json \
  --iterations 2000 --json eval/qasper-public/stats-analysis.json
```

此处不使用 `section_hit`:每个章节已经是一篇独立文档,因此文档级的
`Hit@10` / `Recall@10` / `MRR` / `nDCG@10` 就是章节级证据指标。全部
895 个问题都是可回答的;本集合不衡量 no-answer 行为或权限泄漏。

结果与变更运行:[REPORT.md](REPORT.md)。
