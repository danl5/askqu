[English](README.md) | **中文**

# 检索评测集

评测使用 JSONL：每行一个 JSON 对象表示一个查询。它和 `docs/askqu-design.md` §11 的评测规范对应。

**1.0 官方 baseline 见 [BASELINE.md](BASELINE.md)**：固定 16 篇语料、51 条查询、可重复 seeding、全量报告与 lexical-only ablation。

现有 baseline 只作为 PR 级快速回归；外部公开集的评估结论与自建盲测方案见 [docs/eval-research.md](../docs/eval-research.md)。

## 分层评测（2026-12-30）

构建计划见 [docs/eval-plan.md](../docs/eval-plan.md)。当前已落地的三层：

> 2026-12-30 方案调整：项目是开源项目，公开测试集不能使用内部团队资料。原 `eval/internal/` 基于 AskQu 公开仓库文档（Apache-2.0），已在 v1 Phase 0 直接改名为公开 `eval/open-docs/`（旧路径留有指向 README）；真实 pilot 数据只进私有 suite，不入库。详见 [公开/私有评测方法论与 v1 计划](../docs/eval-dataset-v1-plan.md)。

| 层 | 数据/入口 | 定位 |
|---|---|---|
| L1 快速回归 | [queries.1.0.jsonl](queries.1.0.jsonl) / [fixtures/corpus.1.0.json](fixtures/corpus.1.0.json) | 16 docs / 51 cases；PR 级 smoke，不能当外部效果证明 |
| L2 公共锚点 | [qasper-public/README.md](qasper-public/README.md) / [REPORT.md](qasper-public/REPORT.md) | QASPER validation，4,352 section docs / 895 answerable；已知论文上下文下的证据检索 |
| L3 公开文档 holdout | [open-docs/README.md](open-docs/README.md) / [REPORT.md](open-docs/REPORT.md) | AskQu 公开文档冻结语料，200 section docs / 81 cases（66 answerable + 15 negative）；主验收 v0.1 |

置信区间和配对比较：

```bash
python3 eval/tools/report_stats.py \
  --queries eval/queries.1.0.jsonl --report eval/baseline-report.json
python3 eval/tools/report_stats.py \
  --queries eval/open-docs/queries.jsonl --report eval/open-docs/report.json \
  --compare eval/open-docs/ablation-lexical-only.json
```

## 字段

| 字段 | 必填 | 含义 |
|---|---|---|
| `id` | 是 | 稳定的用例 ID，如 `q-exact-001` |
| `query` | 是 | 用户真实问法；不要把文档标题直接当问题 |
| `bucket` | 是 | `exact` / `fuzzy` / `mixed` / `ambiguous` / `filter` / `no_answer` / `permission` / `lifecycle` |
| `gold` | 非空结果 bucket 必填 | 数组：`{"doc_key":"…","anchor":"…","facts":["…"]}`；固定 fixture 用 `doc_key`（经 manifest 解析为 doc_id），也可直接写 `doc_id`；`anchor` 可选，但强烈建议填 |
| `acceptable_docs` | 否 | 其他可接受文档的 doc_id |
| `must_not_return` | 否 | 该 principal 无权看到、或会构成越权的文档 ID；任何出现都算泄漏 |
| `must_not_return_keys` | 否 | 通过 manifest 解析的 must_not_return 文档 key（固定 fixture 用） |
| `doc_type` / `domain` / `audience` / `applies_to` / `tag` | 否 | 传给检索服务的过滤条件；过滤只能收窄已授权候选 |
| `notes` | 否 | 标注说明/歧义原因 |

`doc_id` 是 `/api/docs` 或 `/api/docs/{id}` 返回的内部 ID。`anchor` 是 `kb_outline` / 搜索结果中的 section anchor。

`doc_key` 用于固定语料：`kbevalseed` 写 manifest 保存 `doc_key -> doc_id` 映射，
`kbeval -manifest ...` 会在运行前解析。
未提供 manifest 时 `doc_key` 用例会被拒绝，不会默默算成 no-answer。

## 运行

```bash
KB_DATABASE_URL="postgres://postgres@localhost:5432/kb?sslmode=disable" \
go run ./cmd/kbeval -queries eval/queries.jsonl -user alice -k 10 -json eval/report.json
```

固定 baseline 的 seed + 运行：

```bash
KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbevalseed -fixtures eval/fixtures/corpus.1.0.json \
  -manifest eval/baseline-manifest.json -reset

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbeval -queries eval/queries.1.0.jsonl \
  -manifest eval/baseline-manifest.json -user alice -k 10 \
  -json eval/baseline-report.json
```

`kbevalseed -reset` 会 `drop schema public cascade`，仅接受 URL 路径包含
`eval` 的一次性数据库。`KB_DENSE_MIN_SCORE` 默认 0.50；设 0 可关闭 dense
相似度阈值，用于对比/校准（见 [BASELINE.md](BASELINE.md) 的 dense-score floor）。
检索通道默认与产品一致：hybrid（词法 + dense），词法无 floor——真实语料
pilot 的操作点。`KB_LEXICAL_MIN_SCORE=999999` 即 dense-only 运行，v1/v1.1
冻结的 dense-only 报告用它复现；`KB_LEXICAL_MIN_SCORE=0` 是默认 hybrid 的
显式写法。

可用阈值（示例）：

```bash
go run ./cmd/kbeval ... -min-hit 0.9 -min-recall 0.8 -min-no-answer 0.7
```

默认任何 `must_not_return` 命中都会以非零状态退出（权限/生命周期门禁）。

## 指标

- 文档级 `Hit@K`、`Recall@K`、`MRR`、二进制 `nDCG@K`；
- 指定 anchor 时的 section hit；
- `LeakCount` / `LeakedDocs`：`must_not_return` 被返回即泄漏；
- `no_answer`：返回空结果算正确，返回任意结果记 false positive；
- 全部按 `bucket` 分组输出，避免总体平均掩盖关键领域失败。

## 最低建议

- 对每个 bucket 至少 15–30 条；总共 60–120 条以上；
- 至少两个人标注/复核；分歧记录下来；
- 每次改切块、embedding、RRF、metadata filter、权限策略后重跑同一份；
- 新领域独立加 case，同时回归旧 case；
- 评测集与文档版本一起 version，不随实现调整答案。 

## 模板

`queries.example.jsonl` 只有两条占位样例；复制成 `queries.jsonl`，替换为真实 `doc_id` / anchor 后再用于门槛。
