**English** | [中文](REPORT.zh-CN.md)

# AskQu internal holdout v0.1 — baseline and mutation report

Run date: 2026-12-30  
Run config: `k=10`, user `alice`, BGE-M3 MPS embedding, default `KB_DENSE_MIN_SCORE=0.50`, lexical floor unset.  
Raw reports: `report.json`, `ablation-*.json`, `stats-analysis.json`.
No parameter was tuned on this set.

## Baseline

66 answerable cases across 9 source-file clusters; 15 negative cases; **leak = 0**.

| bucket | n | Hit@10 | Recall@10 | MRR@10 | nDCG@10 |
|---|---:|---:|---:|---:|---:|
| exact | 15 | 0.933 | 0.933 | 0.595 | 0.674 |
| fuzzy | 16 | 0.938 | 0.938 | 0.667 | 0.732 |
| mixed | 10 | 1.000 | 1.000 | 0.783 | 0.839 |
| multi | 10 | 0.900 | 0.750 | 0.775 | 0.674 |
| ambiguous | 5 | 1.000 | 0.617 | 0.520 | 0.467 |
| filter | 10 | 1.000 | 1.000 | 0.833 | 0.876 |
| **all answerable** | **66** | **0.955** | **0.903** | **0.699** | **0.728** |

Uncertainty (baseline, 2,000 cluster-bootstrap iterations by source file):

| metric | value | 95% CI |
|---|---:|---|
| Hit@10 | 0.955 | Wilson [0.875, 0.984]; bootstrap [0.900, 1.000] |
| Recall@10 | 0.903 | [0.854, 0.943] |
| MRR@10 | 0.699 | [0.615, 0.781] |
| nDCG@10 | 0.728 | [0.668, 0.787] |

Negative cases:

| bucket | n | empty-result correct | leak |
|---|---:|---:|---:|
| no_answer | 10 | **0 / 10** | 0 |
| permission | 3 | 1 / 3 | **0** |
| lifecycle | 2 | 0 / 2 | **0** |
| **all negative** | **15** | **1 / 15 (0.067)** | **0** |

## Mutation runs

All runs use the same seeded DB and query set. Mutations are applied only to
the disposable eval DB; ACL/lifecycle state was restored afterward.

| variant | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | leaks | negative empty |
|---|---:|---:|---:|---:|---:|---:|
| hybrid (default) | 0.955 | 0.903 | 0.699 | 0.728 | 0 | 0.067 |
| lexical-only (`KB_EMBEDDING_MODE=off`) | 0.621 | 0.568 | 0.404 | 0.425 | 0 | 0.133 |
| dense-only (`KB_LEXICAL_MIN_SCORE=999`) | 0.955 | 0.903 | **0.789** | **0.793** | 0 | 0.067 |
| dense floor 0 | 0.955 | 0.903 | 0.699 | 0.728 | 0 | 0.000 |
| dense floor 0.70 | 0.667 | 0.610 | 0.494 | 0.494 | 0 | 0.133 |
| ACL mutation: alice joined `security-secret` | 0.939 | 0.899 | 0.696 | 0.726 | **3** | — (gate exit 1) |
| lifecycle mutation: deprecated docs made active | 0.955 | 0.903 | 0.699 | 0.728 | **2** | — (gate exit 1) |

Paired comparison hybrid vs lexical-only: Hit@10 **−0.333**
[−0.432, −0.188], Recall@10 **−0.335** [−0.431, −0.224], nDCG@10 **−0.303**
[−0.377, −0.180].

## Findings

1. **The set is sensitive to the dense channel.** Disabling dense drops
   Recall@10 by 33 points on the same queries; the exact/fuzzy/mixed/multi
   buckets all move. The lexical-only mutation is not just noise.
2. **Hybrid is not automatically the best ranker on this corpus.** Dense-only
   improves MRR by ~10 points and nDCG by ~7 points at roughly equal recall.
   The current equal-weight RRF / lexical noise deserves a separate dev-set
   experiment; we did **not** change weights on this holdout.
3. **No-answer is the main unresolved quality gap.** All 10 near-domain
   no-answer queries and most permission/lifecycle queries return some public
   document. Examples:
   - “AskQu 的 iOS 移动端 App 在哪里下载？” → returns README sections;
   - “如何配置 Okta 的 SAML 2.0 单点登录？” → returns general Okta/design
     sections;
   - “Kubernetes 部署使用的 Helm chart 仓库地址是什么？” → returns general
     Kubernetes sections.
   The likely cause is that lexical matching surfaces documents solely for the
   common brand token `AskQu` / domain terms, and the default lexical floor is
   disabled. A dense floor alone cannot fix this because lexical hits still
   produce candidates. This needs an explicit answerability/weak-lexical
   decision, tested on a **separate dev set**.
4. **Security/lifecycle gates work when they are present.** For baseline,
   leak = 0. Temporarily giving alice membership in `security-secret` yields
   3 leaked forbidden docs and `kbeval` exits 1; temporarily reactivating the
   deprecated docs yields 2 leaks and exits 1. The `must_not_return` gate is
   therefore demonstrably effective, not vacuous.
5. **Filter tests are healthy.** All 10 filter cases hit the correct gold
   section at rank 1, and MRR/nDCG are high.

## Known limitations

- **Small v0.1**: 66 answerable + 15 negative, from repository docs, not real
  pilot docs/query logs. It is below the later 200–400 answerable target and
  has a single annotator; a second independent annotator/adjudication is still
  required before calling this production acceptance evidence.
- The repository docs are all visible except the intentionally restricted
  `docs/eval-research.md`; this tests a policy/ACL path but not rich
  multi-group source ACLs.
- Section docs are each treated as a document; real AskQu groups multiple
  sections under a source document. `section_hit` (anchor) is not used here.
- `no_answer` false positives are policy decisions to tune, not a reason to
  drop the negative cases; keep the holdout frozen and add a separate dev split
  for threshold/weight experiments.

## Next actions (not done in this v0.1)

1. Build a real pilot holdout from actual compute/storage docs and logged user
   questions; double-annotate with arbitration; target 200 answerable + 80
   negative.
2. Split dev vs holdout before tuning lexical floor / RRF weights / dense floor.
3. Investigate answerability gating (weak lexical score, query-intent/answer
   check) on dev; measure the recall vs no-answer tradeoff.
4. Re-run this report on the frozen v0.1 set after any change and keep the
   old report for comparison.
