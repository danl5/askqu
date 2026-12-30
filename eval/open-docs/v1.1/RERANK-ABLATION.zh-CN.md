[English](RERANK-ABLATION.md) | **中文**

# Rerank 弃权门控消融 — 阴性结果(2026-12-30)

**问题。** cross-encoder rerank 阶段(BGE-reranker-v2-m3)能否通过在
rerank 分数上设置弃权门控,修复已知的 no-answer 缺口(v1/v1.1:近域
难负例上约 12% 的弃权率)——并顺带改善排序(MRR)?

**答案:不能——在每个阈值下都被预注册标准否决。不要发布基于内容的
弃权门控。** 为消融构建的 eval 工具予以保留(`kbeval -rerank-url` /
`-rerank-min-score`,报告中逐用例的 `returned_rerank_scores`);该数据
**不能**为产品化 rerank 提供依据。

## 预注册标准(在任何 dev 运行之前确定)

仅在 dev+feature 上选择 τ(170 个用例;holdout 不动),在满足以下条件的
前提下最大化 dev no-answer 弃权:(a) dev 可回答 Hit@10 ≥ 基线−0.03;
(b) feature split 命中 = 1.000,泄漏 = 0,通道未命中 = 0;(c) dev
confusable ≤ 基线+3。并列时按 dev 可回答 MRR 决定。

## 设置

- 语料:v1.1(`kb_v11_eval`,874 篇文档,全摘要覆盖),dense-only
  工作点(自 `dfd7565` 起的代码默认值)。
- `tools/embed_server.py --reranker-model BAAI/bge-reranker-v2-m3`(已
  支持;模型在 HF 缓存中)。每篇文档的 rerank 输入 = 标题 + 章节片段
  (约 800 字符),取 30 篇,截断到 k=10。
- 一次门控关闭的 dev+feature 运行产生了逐用例 rerank 分数;完整的
  τ 曲线离线计算(精确:逐文档分数)。

## 结果

**纯重排(无门控)对比 dense-only 基线(dev):** hit 0.921 对 0.931,
MRR 0.742 对 0.771——基于片段的 rerank 使排序*略微回退*。
Feature split 保持 1.000 / 泄漏 0。

**τ 曲线(dev):** 无可用区分度——

| τ | no-answer 弃权 | 可回答 hit | feature hit |
| --- | --- | --- | --- |
| 0.9 | 0.80 | 0.376 | 0.562 |
| 0.5 | 0.60 | 0.644 | 0.750 |
| 0.1 | 0.37 | 0.762 | 0.750 |
| 0.01 | 0.13 | 0.891 | 0.750 |

分数重叠:no-answer 的 top 分数中位数 0.06,但 **p90 = 0.93,max =
0.996**;可回答的 gold 分数中位数 0.85,但 **p10 = 0.02,min = 0.0002**。
标准 (b) 在*每个* τ 下都不满足(feature hit 上限为 0.750);标准 (a)
对任何 τ ≥ 0.02 都不满足。

## 失败原因 — 两个结构性原因(均已逐用例验证)

1. **L0-only 召回与任何基于内容的门控不兼容。** 全部 4 个 feature 失败
   都在 `summary` 桶(od-f-summary-001..004,gold rerank 分数 ≈ 0.0002):
   这些文档*只能*通过 L0 摘要到达,因为查询表面特征(编造的词元)在
   正文中完全不出现。基于内容相似度的门控必定对它们弃权——这是构造
   决定的。任何未来的门控都需要通道感知的输入(对 L0 召回的文档做
   query-vs-summary 的 rerank)。
2. **人工构造的难负例击败了主题级验证。** 41 个负例中有 12 个分数
   > 0.5(最高 0.996):它们在设计上就是最近邻 confusable——错误版本
   (K8s 1.21 dnsPolicy)、不存在的参数(`--sort-by-restarts`)、跨文档
   张冠李戴(PostgreSQL 的 EndpointSlice)。cross-encoder 验证的是
   "这篇文档讨论了该主题"(确实如此),而不是"这篇文档回答了这个
   具体问题"(并没有)。事实级的可回答性超出了片段级 cross-encoding
   的能力。

## 对 no-answer 缺口的结论(更新后的理解)

- 分数下限:已排除(v1 Phase 4——confusable 的分数高于 gold)。
- 基于片段的 cross-encoder 门控:已排除(本报告)。
- 其余可行路径,按与产品契约("结果是证据章节;调用方在引用前自行
  验证")的一致程度排序:
  1. **消费层验证**——由人/Agent 阅读章节;AskQu 已在 UI/文档中声明
     该契约。可选地将 rerank 式分数作为 `evidence_strength` 提示暴露
     (不做门控)。
  2. **对完整章节文本的 LLM 可回答性判断**——更重、更不确定;需要
     自己的 dev 调参/holdout 验证消融,以及对 L0 文档的通道感知处理。
  3. 通道感知 rerank(对 L0 召回做 query-vs-summary,对 chunk 召回用
     完整章节文本)——可能修复原因 1,无法修复原因 2。
- no-answer 缺口作为记录在案的后续工作保留;它是机制问题,不是调参
  问题,现已两次确认。

## 复现

```bash
# embed server with reranker (HF cache has both models)
python3 tools/embed_server.py --port 18095 --device mps --max-batch 64 \
  --reranker-model BAAI/bge-reranker-v2-m3
# dev+feature subset, rerank, gate disabled (scores recorded per case)
go run ./cmd/kbeval -queries <dev+feature.jsonl> -manifest eval/open-docs/v1.1/manifest.json \
  -user alice -k 10 -rerank-url http://127.0.0.1:18095/rerank -rerank-fetch 30 \
  -json report.json   # + KB_DATABASE_URL / KB_EMBEDDING_* per eval/README.md
# gate active: -rerank-min-score <tau>
```

原始运行:`.tmp/v11-rerank-dev-feature.json`(未提交;用上述命令约
2 分钟即可重新生成)。
