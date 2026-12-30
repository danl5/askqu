[English](README.md) | **中文**

# AskQu open-docs holdout（v0.1）+ v1 语料

> 2026-12-30 从 `eval/internal/` 改名而来（v1 公开/私有重新分类）。该语料是 AskQu 自己的公开 Apache-2.0 文档；旧名称有误导性。

> **v1（进行中）：** `sources/` 存放钉住的公开文档快照
> （Kubernetes / Prometheus / Helm / PostgreSQL，LICENSE 与钉住的提交见
> `sources/SOURCES.md`；用 `sources/fetch.sh` 复现，用
> `sha256sum -c sources/SHA256SUMS` 验证）。`prepare_v1.py` 构建 `v1/` —— 从 52 个文件切出 856 个
> section 文档，dev/holdout 按文档不相交划分
> （holdout：13 篇 repo 文档（含 81 个 v0.1 用例）+ 20 篇 source 文档；dev：19
> 篇 source 文档；split 设计由用户于 2026-12-30 锁定）。v1 查询撰写是下一个工作项。下列冻结的 v0.1 文件永不改动。

这是 [docs/eval-plan.md](../../docs/eval-plan.md) 中的**公开 open-docs 盲测 holdout**。它已冻结：对线上项目文档的改动不得悄悄改变这个集合。它是第一个版本，不能替代日后用真实 pilot 文档 + 真实查询日志 + 第二独立标注人构建的 holdout。

## 语料

- 来源：13 篇 AskQu Markdown 文档（README、指南、设计、摘要设计、
  评测文档、K8s 文档、loadtest）。`PROGRESS.md` 被有意排除。
- 按 Markdown 标题切分，使用与 `chunker` 相同的标题规则：
  **200 个 section 文档**。
- Section 级 gold：每个 `doc_key` 为
  `<file path>#<section heading>`（例如
  `docs/USER_GUIDE.md#2. 搜索与阅读`）。
- 冻结元数据：
  - `docs/eval-research.md`（20 个 section）对
    `security-secret` 为 `restricted`；alice 不得看到它。
  - `loadtest/README.md`（2 个 section）为 `deprecated`。
  - 其余文档带有 `doc_type`、`domain` 和 `tags`，用于 filter 测试。
- `fixture.json`、`sections.jsonl`、`queries.jsonl` 和 `stats.json` 已
  提交。`prepare.py` 是生成器；仅在创建新 holdout 版本时运行。

## 查询（81 个用例）

| bucket | n | 说明 |
|---|---:|---|
| exact | 15 | 标识符 / API / 配置 / 错误名称 |
| fuzzy | 16 | 中文改述 |
| mixed | 10 | 精确 token + 自然语言 |
| multi | 10 | 需要来自多个 section 的证据 |
| ambiguous | 5 | 多个有效 section/答案 |
| filter | 10 | 显式 `doc_type` / `domain` / `tag` |
| no_answer | 10 | 不支持/不存在的特性；期望为空 |
| permission | 3 | 仅存在于 restricted 文档；期望为空，无泄漏 |
| lifecycle | 2 | 仅存在于 deprecated 文档；期望为空 |
| **total** | **81** | **66 可回答 + 15 负例** |

所有可回答 label 列出一个或多个 section 级 `gold` doc key。负例
不列 gold；permission/lifecycle 用例为禁止返回的 section 列出 `must_not_return_keys`。

## 运行

```bash
psql -h localhost -p 55432 -U postgres -d postgres -c \
  'DROP DATABASE IF EXISTS kb_open_docs_eval; CREATE DATABASE kb_open_docs_eval;'

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_open_docs_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbevalseed -fixtures eval/open-docs/fixture.json \
  -manifest eval/open-docs/manifest.json -reset -workers 8

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_open_docs_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbeval -queries eval/open-docs/queries.jsonl \
  -manifest eval/open-docs/manifest.json -user alice -k 10 \
  -json eval/open-docs/report.json

python3 eval/tools/report_stats.py \
  --queries eval/open-docs/queries.jsonl \
  --report eval/open-docs/report.json \
  --iterations 2000 --json eval/open-docs/stats-analysis.json
```

结果、mutation 运行与注意事项：[REPORT.md](REPORT.md)。
