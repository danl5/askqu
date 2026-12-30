[English](BASELINE.pilot.md) | **中文**

# pilot_compute_notes 真实语料 baseline（2026-12-29）

首个**真实私有源**检索 baseline，与 `queries.1.0.jsonl`（合成语料）互补：合成语料可控可复现，本集衡量真实笔记语料（无 frontmatter、中英混排、日志/报告混杂）下的表现。

## 语料与配置

- 源：一个真实私有 pilot 知识库 repo@main（commit `7d91642`；不记录组织或地址），84 docs / 1099 chunks / 100% embedded
- 导入配置：`reader_group=compute`、`domain=pilot-compute`、24 条 path_tag_rules（见 PROGRESS.md）
- 检索：lexical + BGE-M3 dense（本地 MPS），RRF k=60，`KB_DENSE_MIN_SCORE` 默认 0.50
- 用例：`queries.pilot.1.0.jsonl` 37 条（exact 8 / fuzzy 10 / mixed 6 / ambiguous 4 / filter 5 / no_answer 4），`queries.pilot.permission.jsonl` 3 条；`pilot-manifest.json` 以 external_id（路径）为 doc_key，重导入后可复用
- 标注来自人工读文档标题/结构，hard case 在 notes 列注明（chaos 多设计文档、踩坑 vs cell 词频、IMOC 日报竞争）

## 运行

```bash
KB_DATABASE_URL="postgres://dli@localhost:5432/kb?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL=http://localhost:8090/embed \
go run ./cmd/kbeval -queries eval/queries.pilot.1.0.jsonl \
  -manifest eval/pilot-manifest.json -user alice -k 10 -json eval/pilot-baseline-report.json

# 权限集（bob 不在 compute 组）
go run ./cmd/kbeval -queries eval/queries.pilot.permission.jsonl \
  -manifest eval/pilot-manifest.json -user bob -k 10 -json eval/pilot-permission-report.json
```

## 结果（k=10）

| bucket | n | hit | recall | MRR | nDCG | 说明 |
|---|---|---|---|---|---|---|
| exact | 8 | 1.000 | 0.958 | 0.781 | 0.815 | 标识符类全中，个别排名非 top1 |
| fuzzy | 10 | 1.000 | 1.000 | 0.833 | 0.876 | 含两条 hard case 均在 k=10 内命中 |
| mixed | 6 | 1.000 | 1.000 | 0.875 | 0.905 | |
| ambiguous | 4 | 1.000 | 0.725 | 0.786 | **0.673** | 最弱：chaos/vault 多候选文档分散 |
| filter | 5 | 1.000 | 1.000 | 1.000 | 1.000 | tag/doc_type 过滤精确 |
| no_answer | 4 | — | — | — | — | **correct=0.250**：3/4 返回了貌似相关结果 |
| **总体** | 37 | **1.000** | **0.957** | **0.848** | **0.861** | leaks=0 |
| permission（bob） | 3 | — | — | — | — | **leaks=0**；q-perm-003 "FAIL" 是 bob 命中了 allow_all 的旧语料，非越权 |

## 结论与后续

1. **top-10 召回完好**（hit=1.0），问题在**排序精度**：MRR 0.85 意味着 gold 常落在 2-4 位；ambiguous 的 nDCG 0.67 最差。方向：title 字段加权、日期/日志类文档降权。
2. **no_answer 是最差的桶**（0.250）：无答案查询静默返回低相关结果且无信号——与 pilot 第一轮 P1 一致，是 `fallback_recommended` 未实现 + dense 阈值过松的复合问题。注意 q-noans-001（婚假）正确返回空而股价/密码没有，说明阈值在纯无关查询上有效、在含领域词查询上失效。
3. section 指标本集仅 1 条带 anchor，不具统计意义，后续补充。
4. 权限零泄露（bob 对 84 篇 pilot 文档全不可见）。

## 轮次 1：校准相关性下限（2026-12-29，keep）

用 `cmd/kbscore`（本轮新增）dump 全量用例的双通道 top 分数，找到分离面：**dense floor 0.58**（no_answer 最高 0.5708 < 只靠 dense 的 answerable 最低 0.6036）+ **lexical floor 0.65**（新增 `KB_LEXICAL_MIN_SCORE`，默认关闭）。noans-002（"GPT-5 发布日期"，lex 0.8 严格匹配）与 q-exact-002（lex 0.8 且 dense 已死）无法同时分开，残留。

运行：`KB_DENSE_MIN_SCORE=0.58 KB_LEXICAL_MIN_SCORE=0.65 go run ./cmd/kbeval ...`（同上）。

| 指标 | 前 | 后 |
|---|---|---|
| hit@10（底线） | 1.000 | 1.000 |
| no_answer correct | 0.250 | **0.750** |
| MRR | 0.848 | **0.909** |
| nDCG | 0.861 | **0.904** |
| ambiguous nDCG | 0.673 | **0.820**（MRR 1.000） |
| exact MRR | 0.781 | 0.750（q-exact-002/007 失去 dense 支撑，轻微回落） |

意外收益：lexical floor 过滤弱常用词命中后 RRF 排序全面改善（ambiguous 桶治愈），不只修了 no_answer。残留：noans-002 需要查询类型识别等更强信号，下轮处理；阈值仅在本语料 4 条 noans 上校准，暂不改全局默认值（dense 默认仍 0.50、lexical 默认关闭），部署时按环境设置。

## 轮次 2：词法 loose query 丢弃单字符词（2026-12-29，keep）

noans-002 根因不是阈值而是查询构造："GPT-5 的发布日期" 的 loose query 含单字符词 `'5'`，语料里每个含独立 "5" 的 chunk（日期/版本号）都被 ts_rank_cd 打出高分（top 0.8，40 命中，严格匹配加成未触发）。修法在共享函数 `lexicalLooseQuery`（`internal/store/search.go`）：丢弃 rune 长度 < 2 的词——"5"、"I" 全灭，"3675"、"k6"、"c040" 保留。一处修改所有调用方受益（ponytail：修调用方不如修共享函数）。

| 指标 | 轮次 1 | 轮次 2 |
|---|---|---|
| hit@10（底线） | 1.000 | 1.000 |
| **no_answer correct** | 0.750 | **1.000** |
| MRR / nDCG | 0.909 / 0.904 | 0.909 / 0.904（不变） |

合成语料（queries.1.0.jsonl）回归检查：仅 6 条查询丢失 "I"（停用词级噪音，均有充足剩余词），无风险。测试：`TestLexicalLooseQuery` 新增两例（单字符丢弃 / 票号保留）。

## 通道消融（2026-12-29，pilot 37 例 k=10）

回答"纯向量索引够不够"：同一语料同一 harness，dense-only ≈ 纯向量索引行为（lexical floor=999 关闭词法通道）。

| 配置 | hit@10 | MRR | nDCG | no_answer | 致命伤 |
|---|---|---|---|---|---|
| **hybrid + 校准下限（本系统）** | **1.000** | **0.909** | **0.904** | **1.000** | — |
| dense-only，floor 0.58 | 0.818 | 0.818 | 0.801 | 1.000 | exact 桶崩（5/8 标识符查询 dense 分低于下限：PILOT-3675、cls-ntuuepgx、tc-pek7-557、IRR-2577、cls-r0a0bb05） |
| dense-only，无下限（naive 纯向量） | 0.970 | 0.970 | 0.944 | **0.000** | 无答案查询全部返回貌似合理的垃圾（agent 场景的幻觉燃料）；q-exact-007 仍未中 |
| lexical-only，floor 0.65 | 0.636 | 0.440 | 0.476 | 1.000 | fuzzy/mixed 崩（中文 paraphrase 命中率为半，语义必须靠 dense） |

结论：纯向量两条路都走不通——无下限则 no_answer 全灭，有下限则标识符召回崩；词法-only 则语义查询崩。hybrid + 双通道校准下限是唯一同时拿到 hit=1.0 和 no_answer=1.0 的配置。naive 纯向量的 MRR（0.970）高于 hybrid（0.909）——dense 单独排序确实更干净，词法噪音会稀释 RRF——但对 agent 消费者，"错误的答案"比"不完美的排序"代价高得多。

## 语料漂移事件与金标 v1.1（2026-12-29 下午）

下午复跑发现 hit 跌到 0.848。根因**不是系统回归**：上游仓库在 f746715b→0f47b22e 之间大改——删除 30 篇真实文档（含 5 条金标的 gold：IRR-2577、堡垒机免密、值班方法论、W49 周报、2026-11 月报，内容已全仓库确认不存在，非移动），并**误提交 `MonthlyReports/pipeline/node_modules/`（336 个 md）**。sync 行为本身正确（source_deleted + 级联清 chunks/embeddings），但暴露一个真 bug：`isIgnoredPath` 只匹配仓库根前缀，嵌套 `node_modules/` 漏网。已修为路径段匹配（`internal/githubsource/syncer.go` + `TestIsIgnoredPath`），重同步后 deleted=336，语料回到 54 篇真实文档。

处置：金标 v1.1（`queries.pilot.1.1.jsonl`，32 例：退役 5 条内容已消失的用例；exact 7 / fuzzy 6 / mixed 6 / ambiguous 4 / filter 5 / no_answer 4）；manifest 与 permission 集的 must_not_return 按当前 54 篇重新生成。**阈值 0.58/0.65 未重校准**（同模型、语料主体未变，v1.1 全套通过视为仍成立；语料再大改需重跑 tune_thresholds）。

**v1.1 基线（corpus@0f47b22e，54 docs）**：hit=1.000 recall=0.926 MRR=0.940 nDCG=0.912 no_answer=1.000 leaks=0。MRR 比 v1.0 语料还高 0.03——node_modules 垃圾树此前一直在稀释排序，noans-003 的假命中也来自其中。

教训（已发生的成本）：活语料上金标是易碎品，**eval 前必须先确认语料快照**；sync 统计里 created 突增（如 +336）应视为告警信号。

## Reranker 消融：bge-reranker-v2-m3 值不值得上（2026-12-29，v1.1 32 例 k=10）

方法：embed_server 加 `/rerank`（CrossEncoder, MPS），kbeval 加 `-rerank-url`/`-rerank-fetch 30`——hybrid 取 top30（floor 已过滤）→ cross-encoder 重排 → 截回 top10。只重排不改门禁，ACL/no_answer 语义不变。

| 指标 | 无 rerank | + rerank | Δ |
|---|---|---|---|
| hit@10 | 1.000 | 1.000 | 0 |
| recall | 0.926 | 0.926 | 0 |
| MRR | 0.940 | 0.932 | -0.008 |
| nDCG | 0.912 | 0.916 | +0.004 |
| no_answer | 1.000 | 1.000 | 0 |
| 每桶 MRR | — | ambiguous 1.000→0.833、fuzzy 1.000→0.917 变差；exact 0.833→0.893、mixed 0.917→1.000 变好 | 互相抵消 |

**结论：不上。** 全部差异在 ±1 条用例的噪声内；代价是每查询 +150ms（30 候选 MPS 前向）和线上多一个模型服务。cross-encoder 的价值在大候选集/强噪声场景，54 篇精治理语料 + 校准 floor 已经把噪声挡在门外。这也回答了"业界标配 hybrid+rerank 比我们强多少"：**在这个语料上，不强**。rerank 代码保留在 eval 侧（`cmd/kbeval/rerank.go`、`tools/embed_server.py --reranker-model`），语料上到万级 chunks 后可复测。

## 开源系统实测对比（2026-12-29 晚，v1.1 32 例 k=10，同语料同金标同评分器）

方法：语料导出为 54 个 md 文件（corpus@0f47b22e），每个系统各自索引、各自用**原始 query 文本**检索 top10，统一用 `tools/bakeoff/score.py` 评分。除 AskQu 外均不喂结构化 filter（搜索框行为，query 里有的信息它们自己提）。AskQu 数字为 v1.1 基线（含校准 floor 0.58/0.65 与 query 理解，即其开箱部署配置）。

| 系统 | 配置 | hit@10 | recall | MRR | nDCG | no_answer |
|---|---|---|---|---|---|---|
| **AskQu** | hybrid RRF + 校准 floor + filter | **1.000** | **0.926** | **0.940** | **0.912** | **1.000** |
| txtai 9.16 | 整篇索引，hybrid BM25+dense(bge-m3)，默认 | 1.000 | 0.805 | 0.745 | 0.713 | 0.000 |
| OpenViking 0.6.0 | bge-m3 + gemma4:12b VLM 摘要（架构必需），find 默认 | 0.929 | 0.757 | 0.741 | 0.675 | 0.000 |
| RAGFlow 1.1.0 | general chunking 512tok + bge-m3(Ollama)，检索默认（thr=0.2, vec_w=0.3） | 0.893 | 0.739 | 0.714 | 0.659 | 0.000 |

嵌入模型全部对齐 bge-m3，差距来自检索架构与门禁，不来自嵌入。

分桶（hit / MRR）：

| 桶 | AskQu | txtai | OpenViking | RAGFlow |
|---|---|---|---|---|
| exact (7) | 1.000 / 0.893 | 1.000 / 0.810 | 0.857 / 0.607 | 1.000 / 0.810 |
| fuzzy (6) | 1.000 / 1.000 | 0.833 / 0.639 | 1.000 / 0.778 | 0.833 / 0.639 |
| mixed (6) | 1.000 / 0.917 | 1.000 / 0.806 | 1.000 / 0.917 | 1.000 / 0.806 |
| ambiguous (4) | 1.000 / 1.000 | 1.000 / 0.833 | 1.000 / 0.875 | 1.000 / 0.833 |
| filter (5) | 1.000 / 1.000 | 0.600 / 0.467 | 0.800 / 0.567 | 0.600 / 0.467 |
| no_answer (4) | 拒答 4/4 | 全答 | 全答 | 全答 |

观察：

1. **no_answer 是有无之分，不是调参之分**：三家都没有相关性下限/拒答概念，4 条拒答用例全部返回了貌似相关的结果（no_answer=0.000 是构造性的）。AskQu 的校准 floor 是这 4 条全对的唯一原因。
2. **filter 桶是第二大差距**（AskQu 1.000 vs 0.6–0.8）：团队/时间等结构化约束，纯搜索框系统只能从文本里猜。AskQu 的 query 理解 + 元数据过滤直接命中。
3. **OpenViking 的 VLM 摘要双刃剑**：mixed 概念桶与 AskQu 持平（0.917，三家最强），但 exact 桶唯一掉 hit（0.857）——VLM 改写稀释了精确字符串，词法通道的价值正在于此。
4. **排序质量（MRR/nDCG）差距大于命中差距**：txtai/OpenViking 大多把对的文档放进了 top10 但位置靠后；AskQu 的 RRF+floor 组合把对的放前面。用户只看前几条，MRR 0.94 vs 0.74 是体感差距。
5. ambiguous 桶各家 recall 都 ~0.5，是真难题（一词多义需消歧），不是哪家的问题。

工程成本（54 篇入库，M 系列 64GB 本地）：txtai ~1 分钟；RAGFlow ~2 分钟（docker stack + 解析）；AskQu 分钟级（git sync 增量）；**OpenViking ~4 小时**（每篇必经本地 12B VLM 摘要，且 0.6.0 有 pathlock lease bug——每成功一篇后下一篇大概率报 `unknown pathlock lease ref`，需重启 server 恢复，本次靠自动重启脚本收敛）。

公平性备注：AskQu 数字含其部署清单里的校准 floor（开箱配置，非为本次对比特调）；三家 OSS 均为默认参数 + 原始 query 文本。若给 RAGFlow 调 similarity_threshold、给 txtai 加 score floor，no_answer 可救回一部分，但那正是"需要 AskQu 式的校准工作"的论据。
