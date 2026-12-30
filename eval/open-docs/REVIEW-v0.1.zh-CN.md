[English](REVIEW-v0.1.md) | **中文**

# Second-annotator review — open-docs v0.1 (81 cases)

日期：2026-12-30
复核人：agent（第二标注人角色；第一标注人为 v0.1 作者）
范围：`queries.jsonl` 全部 81 题，对照冻结 `fixture.json`（200 sections / 13 docs）
方法：确定性检查（`review.py`，10 条规则）+ 逐题判读（query 自然度、gold 证据是否答所问、负例理由、MNR 集合正确性）
原则：冻结 v0.1 文件零改动；发现记录在本报告，交第一标注人/用户仲裁。

## 结论

**81 题全部有效**：无失效 gold、无重复题、无证据缺失到无法回答的题。
75 题直接通过；6 题标记待仲裁（1 题证据锚点、3 题 bucket 归属、2 题 query 质量偏弱）。
另有 4 条面向 v1 的系统性建议（不改 v0.1）。

## 确定性检查结果（review.py，10 findings → 复核裁定）

| finding | 裁定 |
|---|---|
| int-exact-009 `exact-evidence` | **成立**，见 F1 |
| int-multi-006/008/009 `multi-shape` | **成立（定义问题）**，见 F2 |
| int-filter-003 / int-filter-006 `query-not-title` | 部分成立（偏弱但不无效），见 F3 |
| int-exact-002 `query-not-title` | 不成立：query 引用的是文档化特性名，属自然提问 |
| int-fuzzy-002 / 004、int-multi-005 `query-not-title` | 不成立：`GitHub`/`Confluence`/`运行` 是常用词误报 |

## 待仲裁（adjudication queue）

### F1. int-exact-009 — 证据锚点不含标识符（建议：补 gold）

- Q：`` `document_summary_index` 在两层索引中代表哪一层？ ``
- 现 gold：`docs/summary-design.md#5. 索引：v1 定为两层` —— 能回答问题（L0），但**该节通篇没有出现字面量 `document_summary_index`**；exact 桶的证据锚点应包含该标识符。
- 标识符实际出现在 `docs/askqu-design.md#7.6 Embedding 与索引`（DDL 形式）、`docs/askqu-design.md#写回、来源与手动保护`，以及同文件的 `docs/summary-design.md#7. 实现顺序`（已逐节验证）。
- 建议（v1 处理）：把 `#7.6`（或同文件 `#7. 实现顺序`）加为第二 gold，或本题移入 mixed 桶。v0.1 冻结不改；注意当前 gold 不影响检索评分正确性（答案确在该节），影响的是 exact 桶"词法证据可定位"的严格性。

### F2. int-multi-006 / 008 / 009 — multi 桶定义（建议：v1 schema 明确语义）

- 这三题 gold 是**同一文件的两个 section**（如 askqu-design #6.1 + #6.5）；其余 7 题 multi 的 gold 跨两个文件。
- 若 multi = 多文档（文件），这 3 题应改桶（更接近 mixed）；若 multi = 多段证据，则现状正确。
- 建议：v1 schema 把 slice 语义写死（推荐 multi = multi-section evidence，与"文档聚合/anchor"切片对齐），v0.1 维持现状并在 v1 报告中注明口径。

### F3. int-filter-003 / int-filter-006 — query 与节标题重合（建议：保留，v1 避免）

- `int-filter-006`「AskQu 的核心亮点有哪些？」≈ 节标题「核心亮点」直接成问，是全集最弱的一题；作为 filter 桶（考元数据过滤而非词法挑战）尚可接受。
- `int-filter-003`「Dense-score floor 不设时会有什么问题？」与节标题同名，但它是文档引入的概念名，属自然提问的边缘。
- 建议：两题保留（不无效）；v1 出题避免"标题成问"，filter 桶应让 query 不包含 gold 节标题。

## 系统性建议（面向 v1，不动 v0.1）

1. **no_answer 理由需逐题具体化**：10 题共用同一句模板（"out-of-scope / unsupported feature"），不满足 §5「写明为什么确实没有答案」。且其中 003（Helm）、004（Elasticsearch）、010（Snowflake）实为**近域负例**（语料有 K8s/OpenSearch/connector 近邻内容），正是计划要的难负例——应在 notes 里写明近邻在哪、为何不构成答案。noanswer-002（Okta SAML）语料明确说"Okta OIDC 未实现"，在 Phase 0 选定的 empty 口径下成立，但它是方案 B 会返回"未实现"证据的典型，建议 v1 保留并标注此区分。
2. **负例失败模式单一**：10/10 都是"特性不存在"。v1 应补：近错实体（相似名称的配置）、错误版本号、已移除特性、跨文档张冠李戴。
3. **multi 桶语义**见 F2。
4. **ID 前缀**：81 题 ID 均为 `int-*`（internal 时代遗留）。v0.1 冻结保持原 ID 以维持报告可比性；v1 新增题建议换 `od-`/`pub-` 前缀。

## 分桶复核结果

| bucket | n | 结果 |
|---|---:|---|
| exact | 15 | 14 通过；F1（009 锚点） |
| fuzzy | 16 | 全部通过（改述自然、证据对题） |
| mixed | 10 | 全部通过 |
| multi | 10 | 7 通过；F2 ×3（桶定义） |
| ambiguous | 5 | 全部通过（多 gold 集合显式，如 004 跨 3 文件 4 节） |
| filter | 10 | 8 通过；F3 ×2（query 偏弱）；元数据与 gold 全部一致 |
| no_answer | 10 | 全部成立；理由模板化，见建议 1 |
| permission | 3 | 全部通过：答案唯一存在于 restricted 的 eval-research.md（已验证 281/1005、T2Retrieval、RAGBench 不出现在其他 12 篇），MNR=该文全部 20 节正确 |
| lifecycle | 2 | 全部通过：答案内容唯一存在于 deprecated 的 loadtest/README.md（`kbload` 词本身也出现在 active 的 mvp-acceptance.md，但不含答案，返回它不算泄漏），MNR=其 2 节正确 |

## 复核人声明

- 逐题阅读了 query 与全部 gold/MNR 节内容（非抽样）。
- 确定性检查脚本：`eval/open-docs/review.py`（可重复运行，只读）。
- 一致性：与第一标注人分歧即上表 6 题 + 4 条建议；其余 75 题双方一致。
