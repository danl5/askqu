[English](AUTHORING.md) | **中文**

# v1 查询撰写规约

v1 open-docs 数据集的方法学规则。这些规则锁定 REVIEW-v0.1 的
仲裁结果（F1–F3）以及计划的标注硬规则
（docs/eval-dataset-v1-plan.md §5）。`validate.py` 强制执行可机械化的部分；
其余由作者与人工复核人负责。

## 第一性原则

1. **Gold 来自阅读语料，绝不来自检索输出。**
2. **一个用例测一种失败模式**；slice 做隔离，mutation 测试做触发。
3. **负例测区分度**，而非 recall：每个 no_answer 用例都要说明
   *为什么*语料无法回答（近域用例还要说明最近的近邻在哪）。
4. **证据可机械验证**：exact/mixed 的 gold 带一个
   `evidence` 字符串，逐字出现在该 section 中（F1）。
5. **split 不自泄漏（有方向性）**：**dev** 用例绝不可引用
   holdout 文档（gold 或 `must_not_return_keys`）——否则在 dev 上调参会
   变成针对 holdout 内容优化。holdout 用例引用 dev 文档则
   无害：dev 永远看不到 holdout 用例，且评测时
   检索器搜索整个语料。
6. **诚实的出处**：agent 起草的用例在人工复核之前标记为
   `llm_draft`（复核后为 `llm_draft_reviewed`）；只有复核后才是验收证据。

## Schema（每行 JSONL）

```json
{
  "id": "od-h-exact-001",
  "split": "holdout | dev | feature",
  "query": "natural user question",
  "query_origin": "public_authored | llm_draft | llm_draft_reviewed",
  "bucket": "exact | fuzzy | mixed | multi | ambiguous | filter | no_answer | permission | lifecycle | summary | stale | filter_exclude",
  "slices": ["kubernetes", "cross-file"],
  "gold": [{"doc_key": "sources/kubernetes/pods.md#Overview", "evidence": "smallest deployable units"}],
  "must_not_return_keys": ["docs/eval-research.md#0. 结论"],
  "doc_type": "howto", "domain": "kubernetes", "tag": "probes",
  "audience": "operators", "applies_to": "v2",
  "principal": {"user": "eng-eval"},
  "expect_channels": ["summary"],
  "expected": {"answerable": true, "no_answer_mode": "empty"},
  "failure_mode": "near_wrong_entity",
  "notes": "why this case exists; negative rationale"
}
```

- `gold[].evidence`：新（`od-*`）用例的 `exact`/`mixed` 必填；
  其余可选。迁移的 `int-*` 用例豁免（F1 已记录）。
- `doc_type`/`domain`/`tag`/`audience`/`applies_to`：filter 字段，
  `filter`/`filter_exclude` 桶必填（至少一个）。
- `principal`：按用例指定用户（feature split）；缺省 → runner 默认 `-user`。
- `expect_channels`：必须触发的检索通道（如 `summary`）。
- `must_not_return_keys`：deny 型负例桶必填。
- `expected.answerable`：负例桶为 false；`permission`/`lifecycle`/
  `stale` 混合了对照（true）与 deny 用例（false），必须声明是哪种。
- `failure_mode`：`no_answer` 必填；取值之一：
  `near_wrong_entity`（名称相似，实为另一事物）、
  `wrong_version`（特性存在，但版本不是所问版本）、
  `removed_or_nonexistent_feature`、
  `cross_doc_misattribution`（把 A 的特性问成 B）、
  `out_of_scope`（主题不在语料中；仍需最近邻说明）。

## 桶语义（已锁定）

- **exact**：答案是 section 中逐字存在的标识符/值。
- **fuzzy**：改述；与标题*和*正文的关键词重叠都低。
- **mixed**：部分是字面标识符，部分是概念性。
- **multi**（F2）：需要来自 **≥2 个 section** 的证据（同文件或不同
  文件）。跨文件用例加 `cross-file` slice。
- **ambiguous**：有多个合法答案；gold 集合显式且完整。
- **filter**（F3）：测元数据过滤；query 必须**不**包含
  gold section 的标题文本。
- **no_answer**：整个语料都无法回答；`notes` 说明原因，
  并在存在近邻内容时指出最近邻。
- **permission** / **lifecycle**：答案仅存在于 restricted / deprecated
  文档。v0.1 holdout 有 3+2 个此类用例；完整矩阵在下面的
  feature split 中。
- **summary**：L0 摘要 slice（可回答）。`expect_channels: ["summary"]`
  必填——经由错误通道命中不能证明任何东西。
- **stale**：过期摘要行为。Deny 用例（`answerable: false` + MNR）：
  过期摘要不得被检索到。对照用例（`answerable: true` +
  gold）：文档本身仍可通过正文被检索到。
- **filter_exclude**：filter 合规性，排除方向。包含方向
  （`filter`）用例抓不到被悄悄忽略的 filter——gold 文档
  反正匹配 query——所以每个元数据字段还要有一个
  排除方向用例（filter 移除匹配文档 → 为空 + MNR）。

## Feature split（Phase 2，`split: "feature"`）

硬门控的行为夹具：ACL 矩阵、lifecycle 状态、L0
摘要、filter 合规。它们不参与阈值调参
（其结果由授权/lifecycle 代码决定，而非分数
floor），因此在 dev/holdout 之外构成第三个 split。

- 文档：`v1/feature-docs.json`（手工撰写，项目 Apache-2.0），由
  `prepare_v1.py` 合并进 `fixture.json`/`sections.jsonl`。每篇文档携带一个
  独特的虚构 token，使"门控禁用时会检索到"的
  mutation 属性在构造上成立。
- Principal：`v1/principals.json`（经 `kbevalseed -principals` 播种）。
  `alice` 是普通全员用户；`eng-eval`/`sec-eval`/
  `engsec-eval` 映射群组矩阵；`admin-eval` 钉住文档记载的 admin
  绕过（除 source_deleted 外的一切）；`outsider-eval` 无群组。
- 每个门控文档把 **deny 用例**（未授权 principal → 为空 +
  `must_not_return_keys`）与**阳性对照**（已授权 principal →
  命中 gold）配对。没有对照的 deny 用例是空设的：文档可能根本
  检索不到。
- `permission`/`lifecycle`/`stale` 桶混合对照与 deny 用例；
  `expected.answerable` 声明是哪种。feature 的 gold 必须引用 feature
  文档；feature 的 MNR 可指任何语料文档（易混项）。dev/holdout 用例
  绝不可引用 feature 文档（validator 强制）。
- 用例 ID：`od-f-<bucket>-NNN`（`filter_exclude` → `od-f-filterexclude-NNN`）。

## ID 与文件

- 迁移的 v0.1 用例保留 `int-*` ID（报告可比性）。
- 新用例：`od-h-<bucket>-NNN`（holdout）、`od-d-<bucket>-NNN`（dev），
  按桶按 split 编号。`<bucket>` 是去掉下划线的桶名
  （`no_answer` → `od-h-noanswer-NNN`）。
- 撰写文件放在 `v1/queries.d/*.jsonl`；`validate.py` 把它们
  合并为 `v1/queries.jsonl` 并运行全部检查。绝不手工编辑 `v1/queries.jsonl`。

## 目标（计划 §8）

| split | 可回答 | 负例 |
|---|---|---|
| holdout | 200（66 迁移 + ~134 新增） | 80（15 迁移 + 65 新增；permission/lifecycle 在 Phase 2 扩充） |
| dev | 100–150 | 30–50 |

Slice 下限：语料支持时 holdout 每桶 ≥20；
domain 分布与源文件成比例。Validator 报告缺口。
