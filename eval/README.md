# 检索评测集

评测使用 JSONL：每行一个 JSON 对象表示一个查询。它和 `docs/team-knowledge-base-design.md` §11 的评测规范对应。

## 字段

| 字段 | 必填 | 含义 |
|---|---|---|
| `id` | 是 | 稳定的用例 ID，如 `q-exact-001` |
| `query` | 是 | 用户真实问法；不要把文档标题直接当问题 |
| `bucket` | 是 | `exact` / `fuzzy` / `mixed` / `ambiguous` / `no_answer` / `permission` |
| `gold` | 非 `no_answer` 时必填 | 数组：`{"doc_id":"…","anchor":"…","facts":["…"]}`；`anchor` 可选，但强烈建议填 |
| `acceptable_docs` | 否 | 其他可接受文档的 doc_id |
| `must_not_return` | 否 | 该 principal 无权看到、或会构成越权的文档 ID；任何出现都算泄漏 |
| `notes` | 否 | 标注说明/歧义原因 |

`doc_id` 是 `/api/docs` 或 `/api/docs/{id}` 返回的内部 ID。`anchor` 是 `kb_outline` / 搜索结果中的 section anchor。

## 运行

```bash
KB_DATABASE_URL="postgres://postgres@localhost:5432/kb?sslmode=disable" \
go run ./cmd/kbeval -queries eval/queries.jsonl -user alice -k 10 -json eval/report.json
```

可用阈值（示例）：

```bash
go run ./cmd/kbeval ... -min-hit 0.9 -min-recall 0.8
```

默认任何 `must_not_return` 命中都会以非零状态退出（权限门禁）。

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
