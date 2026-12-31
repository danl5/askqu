[English](eval-dataset-v1-plan.md) | **中文**

# 公开测试集与私有验证集：AskQu v1 评测方法与计划

日期：2026-12-30  
状态：Phase 0 决策已锁定（2026-12-30，见 §10 Phase 0）；Phase 1 进行中  
相关文档：[评测调研](eval-research.md)、[v0.1 执行计划](eval-plan.md)、[Qasper 公共锚点](../eval/qasper-public/README.md)、[open-docs 场景集](../eval/open-docs/README.md)

## 0. 结论

AskQu 是开源项目，公开测试集必须满足两个条件：

1. **可公开分享**：只使用公开许可语料、公开基准和项目自写 fixture，不包含任何内部团队/真实 pilot 资料；
2. **可科学验收**：与 AskQu 产品行为同构、覆盖全部核心 feature、标注可信、可按文档/时间切分、可复现、能通过变异测试证明有辨别力。

因此评测分为两层：

| 层 | 数据 | 是否公开 | 用途 |
|---|---|---|---|
| **Public suite** | 公开许可技术文档、公开检索基准、项目自写 feature fixture | 是，进入 GitHub | 外部用户复现、CI、开源项目自证、feature 回归 |
| **Private suite** | 真实 pilot 文档、真实查询日志、真实源 ACL/摘要 | 否，永不提交 | 内部团队确认真实业务效果 |

原 `eval/internal/` 实际由 AskQu 公开仓库文档（Apache-2.0）生成，不含内部团队资料；Phase 0 已决策并执行直接改名为公开 `eval/open-docs/`（`git mv` + 旧路径留指向 README）。真实内部资料另建私有路径/私有仓库，使用同一 schema 与 runner，但绝不提交到公开仓库。

## 1. 公开测试集原则

1. **Feature-first**：按系统能力切片，不用单一总分代替功能覆盖。
2. **真实行为同构**：query + principal + filters → 文档级结果 + 章节证据；权限在召回前求值。
3. **公开许可合规**：每个 corpus 有来源、版本、LICENSE/NOTICE；不引入内部域名、路径、账号、团队资料。
4. **Gold 准确优先**：证据必须可定位到冻结语料中的 span/anchor；双人标注、仲裁；不以系统输出反推 gold。
5. **dev / holdout 分离**：按文档或时间切分；holdout 冻结后不参与调参。
6. **随机采样可用，随机生成题只能辅佐**：固定 seed 的公开文档/干扰文档采样可以；随机/LLM 生成的 query 必须人工逐条审核并标记来源，不能自动成为 gold。
7. **验证测试集本身**：变异测试 + 负控制 + 置信区间；功能关闭后指标不降，说明测试集没覆盖到。

## 2. 公开测试集的组成

```text
eval/
  queries.1.0.jsonl / fixtures/corpus.1.0.json   # public smoke (51 cases)
  open-docs/                                      # 已改名落地；v1 目标：二次复核 + 扩充
  feature-slices/                                 # v1 目标：ACL/lifecycle/summary/filter/no-answer 公开 fixture
  qasper-public/                                  # 已存在：外部证据检索锚点
  tools/                                          # 指标与统计工具
```

### 2.1 已有可复用资产

| 资产 | 现状 | v1 处理 |
|---|---|---|
| 51-case synthetic | 16 docs / 45 chunks / 51 cases，PR smoke | 保留为 L1；不承担效果验收 |
| Qasper public anchor | 281 papers → 4,352 sections / 895 门禁题 | 保留为外部证据检索锚点；已知论文上下文，不是跨文档选源 |
| 当前 `eval/open-docs`（原 `eval/internal`，已改名） | AskQu 公开仓库 13 docs → 200 sections / 81 cases | 全部二次复核；按混合方向扩源（云原生 + 数据库）后建 dev/holdout 切分 |
| 真实 pilot 资料 | 内部团队文档与查询日志 | 只进私有 suite；不进公开仓库 |

### 2.2 Feature 切片

| 切片 | 公开数据来源 | 必须覆盖的行为 | 主要指标 |
|---|---|---|---|
| 核心证据检索 | open-docs / public docs | 正确文档和章节，按文档分组 | Hit@K、Recall@K、MRR、nDCG、top-1 |
| exact / 标识符 | 公开文档中的错误码、配置名、路径、命令 | 词法精确匹配 | exact Recall / MRR |
| 改述 / 跨语言 | 公开文档改述、中文/英文/混合 | 语义召回 | fuzzy Recall / MRR |
| mixed | 精确定位 + 自然语言 | 双通道协作 | 命中与排序 |
| 多文档 / ambiguous | 公开文档中多视角、多合法答案 | 证据覆盖、多 gold | Evidence Recall；不误合并视角 |
| filter / scope | 公开文档 metadata | doc_type/domain/tag/audience/applies_to | 过滤遵守率 100% + 命中 |
| 文档聚合 / anchor | 单文档多章节 | 同文档多 section 聚合、anchor/snippet 稳定 | section evidence recall |
| L0 summary | 公开文档 + 公开摘要 fixture | summary-only 召回、stale 不误用、人工摘要保护 | SummaryHit / stale 行为 |
| no_answer / 证据不足 | 公开 corpus 中的近域负例 | 无证据时不强推/或明确提示证据不足 | false positive、证据不足识别 |
| ACL | 公开合成角色/组/限制文档 | source ACL ∩ KB policy、fail-closed | forbidden leak = **0** 硬门禁 |
| lifecycle | 公开 fixture：draft/deprecated/superseded/source_deleted | 默认不返回禁止状态 | forbidden return = **0** 硬门禁 |
| 外部锚点 | Qasper；可选公开跨文档检索集（如许可允许的 BEIR/SciFact 子集） | 外部效度 | 外部 Recall / nDCG |

## 3. 语料来源与许可

### 3.1 Public suite

允许：

- AskQu 仓库公开文档（Apache-2.0）；
- 其他许可证允许再分发的公开技术文档（每个来源单独记录 LICENSE/NOTICE、commit/日期）；
- Qasper validation（CC BY 4.0，已固定并记录 SHA-256）；
- 项目自写的公开 feature fixture（Apache-2.0；用于 ACL/lifecycle/summary/filter 等真实公开文档中难以自然出现的切片）。

禁止：

- 内部团队文档、内部路径/域名、内部账号、真实用户查询日志；
- 任何真实 secret/token；
- 与许可证不兼容的数据；
- 复制 OpenViking benchmark 代码（AGPL-3.0）进 Apache-2.0 仓库。

发布前检查：账号/域名/私有路径扫描、LICENSE/NOTICE 齐全、corpus snapshot hash 固定。

### 3.2 Private suite

- 真实 pilot 文档、真实查询日志、真实源 ACL/摘要。
- 存在内部受限位置，不通过公共 repo 分发。
- 同一 `kbeval` schema 与指标口径；只输出内部聚合报告。
- 公开测试集的任何 query/gold 不复制内部材料；避免记忆或语义泄露。

## 4. Query 来源与随机/合成策略

优先级：

1. 真实查询（搜索日志、MCP 调用、工单/访谈）——私有 suite 主要使用；
2. 公开文档上的作者构造题，人工独立验证；
3. LLM 起草的候选问题——只能作为草稿，必须人工验证、标记 `llm_draft_reviewed`，不能自动进入 gold。

三类“随机”要分清：

- **随机采样公开文档/干扰文档**：允许且推荐；固定 seed，按来源/长度/领域分层；
- **随机生成 query**：不作为主数据；容易照抄关键词、分布不真实；
- **随机按 query 切分**：禁止；必须按文档或时间切分，避免同一文档同时落入 dev/holdout。

Query 分层维度：来源类型、领域、语言、长度、精确 vs 改述、单/多文档、唯一/多答案、answerable/no_answer、是否使用 filter、是否依赖 summary、角色/权限、生命周期。每层设最小样本数；不足时补 authoring，不靠随机凑数。

## 5. 数据结构与标注规范

建议 case schema（最终实现可映射到现有 `eval.Case` 并扩展）：

```json
{
  "id": "public-v1-0001",
  "split": "dev | holdout",
  "query": "用户真实或公开构造的问法",
  "query_origin": "public_authored | llm_draft_reviewed | public_log",
  "principal": {"user": "alice", "groups": ["all-employees"]},
  "filters": {"doc_type": "howto", "domain": "guides", "tag": "user"},
  "slices": ["mixed", "filter", "acl"],
  "corpus_snapshot": "public-v1-2026-xx-xx",
  "gold": [
    {"doc_key": "docs/USER_GUIDE.md", "required_evidence": ["anchor-or-span"], "required": true}
  ],
  "acceptable_docs": [],
  "must_not_return": [],
  "expected": {"answerable": true, "no_answer_mode": "empty | insufficient_signal"},
  "annotation": {"author": "A", "reviewers": ["B"], "adjudicated": true, "guideline_version": "1.0"},
  "notes": "证据充分性说明 / 负例理由"
}
```

标注硬规则：

- 先标注冻结 corpus，再运行系统；**不根据检索结果确定 gold**；
- answerable 必须给出可用证据 section/anchor/span；
- `required` 与 `acceptable_docs` 分开；
- ambiguous 题允许多个合法答案，但需明确集合；
- no_answer 题必须写明为什么确实没有答案；
- ACL/lifecycle 题必须写 `must_not_return`；
- 两人独立标注 + 第三人仲裁；记录一致性与争议；
- 自动校验：gold evidence 必须存在于冻结 corpus；query 不能复制标题/答案原句；无重复题。

## 6. 期望行为与指标

### 6.1 正常检索

- 文档级 `Hit@K`、`Recall@K`、`MRR@10`、`nDCG@10`；
- top-1 命中率（用户体验关键）；
- 章节证据 `EvidenceRecall@K`（必需证据覆盖比例）；
- 多 gold 题的 required 覆盖与 optional acceptable 分开；
- 每条题按 bucket/slice 报告，不只看均值。

### 6.2 ACL / lifecycle

- `forbidden_leaks == 0` 为硬门禁，出现即退出非零；
- 不泄漏受限文档的标题/摘要/章节（不仅是 doc id）；
- 生命周期默认检索不返回 draft/deprecated/superseded/source_deleted；
- 与 no_answer 的“返回空/低相关”分开统计，不能混成一个比率。

### 6.3 no_answer / 证据不足

需要产品先确定口径：

- 方案 A：无足够证据时返回空结果；
- 方案 B：返回低相关结果但必须明确标记“证据不足/不可回答”。

测试集按选定口径记录 `expected.no_answer_mode`，对应指标分别测 no-answer 正确率/误召回率。不要把“返回了其他公开文档”当成 ACL 泄漏。

### 6.4 L0 summary

- summary-only query：答案只在摘要中，chunk 正文不含答案；
- summary_source 各来源（existing/frontmatter/human/llm）；
- stale summary 不冒充当前事实；
- 人工摘要不被默认任务覆盖。

## 7. 测试集本身的科学验证

1. **变异测试**：关闭 dense、关闭 lexical、关闭 summary、去掉 ACL、去掉 lifecycle、损坏 chunk、随机排序；对应切片应显著变化。
2. **负控制**：随机标签/随机排序的指标应接近随机；不能全桶 1.0 饱和。
3. **标注质量**：双人标注、仲裁、证据 span 自动校验、抽样人工审计。
4. **统计**：至少总样本目标 200 answerable + 80 negative；每桶尽量 20–30；Wilson CI + 按文档/来源聚类 bootstrap + paired 比较；预先确定主指标与门槛。
5. **冻结与防泄漏**：dev/holdout 文档/时间不重叠；holdout 不参与调参；commit/hash 固定；发布报告不选择性删失败题。
6. **不做主裁判**：LLM judge/答案准确率只作为后续 L4 辅助指标，不作为检索主指标。

## 8. 公开与私有套件的版本目标

| 套件 | 初始目标 | 说明 |
|---|---|---|
| Public smoke | 51 cases | 保留，PR 快速回归 |
| Public open-docs holdout | **200 answerable + 80 negative** | 现有 81 题复核后扩充；文档/时间与 public dev 不重叠 |
| Public dev | 100–150 answerable + 30–50 negative | 调 lexical/dense floor、RRF、reranker；可与 open-docs 同一大语料但文档不重叠 |
| Feature slices | 每 slice 至少 20–30 | ACL/lifecycle/summary/filter/no_answer 等；不足时公开 authored fixture 补齐 |
| Qasper anchor | 895 answerable | 已存在；外部证据锚点 |
| Private real suite | 内部自定，目标同 order | 真实 pilot 文档/日志；不入库，只内部报告 |

## 9. 评测器需要补齐的能力

1. **文档级 fixture + evidence span/anchor**：当前内部集把 section 当文档；v1 应按真实文档导入，验证文档聚合与 chapter anchor。
2. **per-case principal**：当前 `kbeval` 整轮固定 `-user`；ACL 集需要每个 case 不同 user/groups，或按角色切片运行。
3. **seed 支持**：summary_source/stale、多组 ACL、source ACL、draft/superseded/source_deleted 生命周期、space 等。
4. **指标拆分**：permission/lifecycle leak 与 no_answer 分开；增加 evidence recall/top-1。
5. **public/private profile**：同一 runner，public 数据入库；private 数据走不进仓库的路径/环境变量配置。
6. 保持 `kbeval -min-hit/-min-recall/-min-no-answer/-fail-on-leak` 等门禁；CI 区分 PR smoke 与 nightly/release full suite。
7. **摘要消费端（token 经济）评测**：pilot A/B（2026-12-31，私有语料）只测量了摘要的检索
   通道——54 篇规模上门禁指标零差异。渐进式披露职能（每答对一题的总 token，摘要优先
   vs chunk 堆叠返回）目前没有评测框架也没有数据；在任何声明之前需要先建立消费循环
   指标。背景见 `blob/2026-12-31-summary-two-roles.zh-CN.md`。

## 10. 执行阶段

### Phase 0：定规范与边界（先做）

- 确认 no_answer 的产品期望（空结果 or 证据不足提示）；
- 确认公开/私有边界、许可策略、schema、feature slice 名单；
- 将本文件与 `HANDOFF.md` 作为交接基线；
- 现有 v0.1 报告不改。

### Phase 1：整理公开 open-docs 集

- ~~将 `eval/internal/` 重分类/改名为公开 `eval/open-docs/`~~（已完成 2026-12-30，保留历史版本/报告引用）；
- 对现有 81 题做第二标注人复核，修正无效题；
- 用公开许可技术文档扩充 corpus（记录 LICENSE/NOTICE、来源 commit、大小）；
- 建 public dev 与 holdout 的文档/时间切分；
- 扩展 query 至目标 200+80；每 slice 设最小数量。

### Phase 2：Feature fixture 补齐

- ACL：多角色/多组/source ACL ∩ KB policy；
- lifecycle：draft/deprecated/superseded/source_deleted；
- L0 summary：摘要-only、stale、human summary 保护；
- filter：doc_type/domain/tag/audience/applies_to/space；
- no_answer 近域负例与 multi-doc/ambiguous 切片。

### Phase 3：扩展评测器

- 文档级 evidence span/anchor；
- per-case principal、ACL 与 lifecycle seed 支持；
- summary/stale fixture seed；
- 指标拆分与 CI gates；
- 报告格式包含 corpus snapshot、annotation agreement、CI、mutation。

### Phase 4：冻结公开 v1

- 双人标注、仲裁、证据自动检查；
- 跑 baseline、lexical-only/dense-only/summary-off/ACL-off/lifecycle-off 变异；
- 生成公开报告、LICENSE/NOTICE、复现命令；
- 冻结后 holdout 不参与后续调参；按版本发布。

### Phase 5：私有真实数据验证

- 真实 pilot 文档/查询用同一 schema 建私有集；
- 只在内部环境运行，记录汇总结论，不提交原始资料；
- 与公开集分别报告，避免把真实业务数据混入开源 benchmark。

## 11. Public v1 完成标准（Definition of Done）

- [ ] Public corpus 有许可证/来源/corpus snapshot hash；
- [ ] 不含任何内部团队资料；发布前内部信息扫描通过；
- [ ] 200 answerable + 80 negative（或评审确认的阶段目标），每 slice 达到最小 n；
- [ ] 至少两人独立标注/复核，分歧已仲裁，agreement 记录在案；
- [ ] 每条 answerable 的证据 span 在冻结 corpus 中自动验证通过；
- [ ] dev / holdout 按文档或时间不重叠；holdout 未参与调参；
- [ ] ACL/lifecycle 泄漏门禁为 0；
- [ ] 变异测试证明 lexical/dense/summary/ACL/lifecycle/filter 功能修改会产生预期差异；
- [ ] 报告含每个切片的 n、指标、置信区间、失败类别与局限；
- [ ] 公开套件与私有套件路径/流程分离；
- [ ] 复现命令、版本与文档已提交，CI/发布门禁明确。
