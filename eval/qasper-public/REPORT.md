**English** | [中文](REPORT.zh-CN.md)

# Qasper public anchor — baseline report

Run date: 2026-12-30  
Run config: `k=10`, user `alice`, BGE-M3 MPS embedding, default `KB_DENSE_MIN_SCORE=0.50`, lexical floor unset.  
Raw reports: `report.json`, `ablation-*.json`, `stats-analysis.json`.

## Baseline

895 answerable questions; 275 paper clusters; **leak = 0**.

| metric | hybrid (default) | 95% CI |
|---|---:|---|
| Hit@10 | **0.809** | [0.782, 0.833] Wilson |
| Recall@10 | **0.742** | [0.712, 0.773] cluster bootstrap |
| MRR@10 | **0.363** | [0.337, 0.390] cluster bootstrap |
| nDCG@10 | **0.438** | [0.416, 0.463] cluster bootstrap |

The CI treats queries from the same Qasper paper as one cluster.

## Mutations

| variant | Hit@10 | Recall@10 | MRR@10 | nDCG@10 | interpretation |
|---|---:|---:|---:|---:|---|
| hybrid (default) | 0.809 | 0.742 | 0.363 | 0.438 | current baseline |
| lexical-only (`KB_EMBEDDING_MODE=off`) | 0.555 | 0.472 | 0.271 | 0.296 | dense is the dominant channel on Qasper |
| dense-only (`KB_LEXICAL_MIN_SCORE=999`) | **0.901** | **0.851** | 0.354 | 0.464 | improves evidence recall; slightly lower MRR |
| dense floor disabled (`KB_DENSE_MIN_SCORE=0`) | 0.808 | 0.740 | 0.363 | 0.437 | no material effect here (all questions answerable) |

Paired comparison hybrid vs lexical-only (same 895 queries, paper-cluster
bootstrap): Hit@10 **−0.254** [−0.292, −0.220], Recall@10 **−0.270**
[−0.306, −0.238], nDCG@10 **−0.141** [−0.159, −0.123]. The test is sensitive to
the dense channel.

## Observations

- Hybrid retrieval substantially beats lexical-only on evidence recall. The
  public anchor is therefore not saturated by exact term matching.
- Dense-only raises Recall@10 by ~11 points over hybrid, while hybrid has
  slightly better MRR. This suggests equal-weight RRF / lexical noise is worth
  examining in a **separate dev** setting; we did **not** tune on this report.
- Lexical-only being as high as 0.555 is partly because the query supplies the
  paper title (title tokens match all sections of that paper). This confirms
  the set measures within-paper evidence retrieval, not cross-paper source
  selection.
- This anchor has no ACL/negative cases, so it cannot replace the internal
  holdout. It also does not test low-relevance thresholds or no-answer behavior.

## Known limitations

- QASPER questions are English NLP-paper questions; domain and language differ
  from AskQu's internal docs.
- Everything is section-document level; AskQu's real engine also groups
  sections per document and returns anchors. That equivalence is approximate.
- 32 >3-gold questions were excluded from the gate (kept for review), and 60
  unanswerable questions are kept outside the retrieval gate.
- We did not run an answer-generation/LLM-judge stage; this report is retrieval
  evidence only.
