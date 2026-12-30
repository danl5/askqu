**English** | [中文](eval-research.zh-CN.md)

# Retrieval Evaluation Research and Recommendations

Date: 2026-12-30  
Status: research conclusions, pending implementation  
Goal: answer "Are OpenViking's tests suitable for AskQu; how should existing public datasets be used; what makes a self-built test set credible".

Execution: see [eval-plan.md](eval-plan.md) and [eval/qasper-public/REPORT.md](../eval/qasper-public/REPORT.md), [eval/open-docs/REPORT.md](../eval/open-docs/REPORT.md).

## 0. Conclusions

**No existing public test set can directly prove AskQu's retrieval quality. We recommend doing three things in parallel rather than picking one:**

1. Keep the current 51-case synthetic baseline as a **PR-level fast regression smoke**, not as quality certification;
2. Adopt the **Qasper validation split** as the first public evidence retrieval anchor — run a small pilot first, then decide whether to add it to the regular gates;
3. Build an **internal blind holdout** as the real primary acceptance set, covering real corpora, Chinese/English, multi-document, filters, no-answer, and ACL;
4. Use "deliberately broken retrievers" to verify the test set is truly discriminative, and write sample sizes/confidence intervals into the report.

OpenViking's value lies mainly in evaluation engineering and public data sourcing, not in scores or a framework that transfers directly to AskQu. Its `benchmark/RAG` is an end-to-end RAG framework (retrieve → generate answer → LLM scoring), not a retrieval-quality evaluation for chunk/summary indexes. **Do not copy its code**: OpenViking is AGPL-3.0 while AskQu is Apache-2.0; we may borrow evaluation methods and use upstream public datasets, but adapters/evaluators must be implemented by AskQu itself.

## 1. What the current 51-case baseline can tell us

Current state (`eval/BASELINE.md`, `eval/baseline-report.json`):

- 16 docs / 45 chunks / 51 cases; 41 answerable, 10 expected-empty (5 no_answer + 3 permission + 2 lifecycle).
- Buckets: exact 11, fuzzy 11, mixed 8, ambiguous 5, filter 6.
- Hybrid: Hit@10=1.0, Recall=1.0, MRR=0.9837, nDCG=0.9817, section 41/41, leak 0, expected-empty 10/10.
- All queries are fixed in-project fixtures; `KB_DENSE_MIN_SCORE=0.50` was also chosen on these fixtures; `eval/BASELINE.md` already warns to "use a separate holdout set before treating absolute numbers as general quality".

What it does well: deterministic seed/UUIDs, per-bucket reporting, `must_not_return` permission gates, no-answer and lifecycle coverage, per-case JSON reports. These should be kept.

But it is not enough to build confidence in "good real-world retrieval":

- **Too small, skewed coverage**: the 41 answerable queries actually cover only 14 documents, with up to 8 queries on a single document; multiple queries on the same document and same-author design are not independent samples.
- **Large statistical uncertainty**: 41/41 Hit@10 has a Wilson 95% interval of about **[0.914, 1.0]** — the sample size cannot distinguish 90% from 100%. Even with ~400 queries at ~90%, the interval is still about ±3 percentage points; with multiple queries per document requiring document-clustered bootstrap, the effective precision is lower.
- **Ceiling effect**: Hit/Recall are both 1.0, leaving only ranking questions in MRR/nDCG; it is hard to detect improvements from new capabilities (e.g. a summary index), and nothing shows generalization to unseen queries.
- **Single label type**: section hit is currently a boolean "was an anchor hit within top-K"; evidence goes only to anchors; there are no multi-evidence span recall, evidence support, or cross-document multi-evidence coverage metrics.
- **Same-source risk**: corpus, queries, and buckets are all designed by the project itself, and thresholds were chosen on the same data; it is easy for "questions to happen to fit the current chunker/RRF". Not cheating, but in-sample validation.
- **No evidence the test set itself is valid**: it must be shown to distinguish lexical-only, dense-only, no summary channel, no ACL, broken chunking, and other implementations.

**Positioning**: it works as a unit/regression test that blocks merges on failure; it is not suitable as "external quality proof".

## 2. What OpenViking's tests actually are

Version studied: volcengine/OpenViking `main` (read on 2026-12-30). The official [benchmark overview](https://github.com/volcengine/OpenViking/blob/main/benchmark/README_zh.md) clearly distinguishes three paths:

| Sub-suite | What it measures | Applicable to AskQu? |
|---|---|---|
| `benchmark/RAG` | Ingestion → retrieve top-k → LLM generates answer → LLM judge; supports Qasper, SyllabusQA, FinanceBench, Locomo, plus a BrowseComp-Plus adaptation | **Partially applicable**: its data adapters and metric fields are worth borrowing, but it cannot directly serve as chunk/summary retrieval acceptance |
| `benchmark/locomo` | Multi-session user memory (memory extraction / recall) | **Not applicable**; the official docs themselves warn "testing Memory and testing RAG are two different things; do not test memory with RAG" |
| `benchmark/document_understanding` | OmniDocBench/PureDocBench image/PDF→Markdown layout, tables, formulas | **Not applicable**: that is document parsing, not retrieval |

### 2.1 What makes up the RAG score

The core of OpenViking's RAG evaluation:

- retrieve top-k for each question (`retrieval_topk=5` in its public examples) and assemble a context;
- have an LLM generate answers from dataset templates;
- compute Answer F1, an LLM-judge 0–4 score, average evidence Recall, plus token/latency/ingestion costs.

This means the score is simultaneously affected by retrieval, chunk assembly order, answer prompt, generation model, and judge model. **The same retriever with a different answer prompt or judge produces a different score**, so its overall Accuracy cannot be treated as an AskQu retriever metric.

The `check_recall` in its [`metrics.py`](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/src/core/metrics.py) is also not standard IR `Recall@k`: it concatenates multiple retrieved texts into one string, checks each evidence span for strict substring match or token coverage ≥0.8 "presence in the context", then takes the hit ratio. **There is no rank-weighted nDCG or MRR, and no position of evidence occurrence.** Its RAG README itself states clearly that "the Recall here is not standard document Recall@k".

### 2.2 Three adaptation details that directly affect conclusions

1. **The Qasper adapter prepends the paper title to the question**: `Based on the paper "{paper_title}", {question}` ([qasper_adapter.py](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/src/adapters/qasper_adapter.py)). This turns retrieval into "find in-paper evidence given the paper name", not "find the right document across all documents". Copied directly, it would be overly optimistic for our full-corpus document-level recall; conversely, removing the title makes many questions unanswerable for lack of referent for "this paper".
2. **The Qasper adapter drops all questions whose annotations are all unanswerable** (same source). So its RAG benchmark has essentially no no-answer metric and cannot prove "does not return garbage when there is no answer".
3. **FinanceBench source documents are PDFs**, requiring its document-understanding pipeline to convert to Markdown first; SyllabusQA is also teaching material with a non-commercial license; Locomo is a memory evaluation. Using them to compare against AskQu would mix PDF/OCR/parsing errors into retrieval conclusions.

> Conclusion: **OpenViking's RAG harness can serve as a reference or smoke test for "end-to-end answering ability"; it is not suitable as the primary judge of AskQu retrieval quality.** Its data sources (especially Qasper) are worth reusing, but through AskQu's own adapters.

### 2.3 Licensing

The OpenViking repository is **AGPL-3.0** (see [LICENSE](https://github.com/volcengine/OpenViking/blob/main/LICENSE)); AskQu is Apache-2.0. Do not vendor/copy its benchmark code or adapter code into this repository (including substantially adapted fragments). Datasets must be checked individually:

- Qasper: CC BY 4.0;
- RAGBench: CC BY 4.0;
- FinanceBench open sample: CC BY-NC 4.0 (cannot be treated as unconstrained commercial testing);
- SyllabusQA: CC BY-NC-SA 4.0;
- T2Retrieval: Apache-2.0.

## 3. Public datasets worth choosing

| Dataset | Actual size / what it measures | Evidence annotation | Use for AskQu | Verdict |
|---|---|---|---|---|
| **Qasper** [dataset card](https://huggingface.co/datasets/allenai/qasper) | 1,585 NLP papers, 5,049 questions; official validation 281 papers / 1,005 questions; full-paper QA | paragraph evidence (plus highlighted evidence), extractive/free-form/yes-no/unanswerable | **Public evidence retrieval anchor**: convert paper JSON to Markdown, test "chunk/evidence retrieval given the paper"; pin a subset from the validation split | **First choice, pilot first**; not full-corpus document retrieval, nor ACL validation |
| **FinanceBench** [repo](https://github.com/patronus-ai/financebench) | open sample 150 QA / ~84 financial report PDFs (full official set 10,231 Q); numeric computation/financial QA | evidence_text, page, justification | Long-document numeric evidence, finance domain; needs PDF→Markdown, and CC BY-NC 4.0 | Optional second phase, not a base gate |
| **SyllabusQA** [paper](https://arxiv.org/abs/2403.14666) | 39 course syllabi / 5,078 questions | answer evidence in course material | Education domain, single-document QA; NC-SA license | Not selected for now |
| **RAGBench** [paper](https://arxiv.org/abs/2407.11005) / [data card](https://huggingface.co/datasets/galileo-ai/ragbench) | ~100k RAG examples, 12 subsets, 5 industries; answer-sentence support/relevance annotation, samples ship with candidate documents | sentence-level supporting/relevant sentences | Good for **answer faithfulness/attribution** and annotation schema reference; bundled candidate documents are not full-corpus retrieval | Optional later, not for primary retrieval acceptance |
| **BEIR** [paper](https://arxiv.org/abs/2104.08663) | zero-shot benchmark of 18 retrieval datasets; nDCG@10 etc. | qrels | Only for **embedding model / retrieval model selection**; cannot validate AskQu's ACL, chunking, or summary index | Optional for model selection |
| **MTEB C/T2Retrieval** [task page](https://leaderboard.mteb.org/tasks/T2Retrieval) | large-scale Chinese passage retrieval, Apache-2.0 | qrels | Supplementary check of Chinese recall / embedding models; corpus is not team Markdown | Optional when Chinese coverage is needed, not in every PR |
| **CRAG** [paper](https://arxiv.org/abs/2406.04744) | 4,409 QA, 5 domains, 8 categories; web search/KG mock API | factual answers, retriever scoring | End-to-end RAG evaluation; not a closed-set internal corpus | Not primary AskQu acceptance for now |
| **BrowseComp-Plus** [repo](https://github.com/texttron/BrowseComp-Plus) | complex retrieval set with corpus + qrels; OpenViking has an adapter | qrels, evidence, gold docs | Future large-scale agentic/hard-retrieval stress testing; high ingestion cost | Later |
| Locomo | multi-turn conversational user memory | dialogue evidence | does not test document retrieval | **Do not use** |

**If choosing only one public set, choose Qasper**: it has real non-author questions, evidence spans, unanswerable labels, and CC BY 4.0, and paper structure converts naturally to Markdown. But it can only prove "evidence retrieval has signal", not "AskQu works well on a team knowledge base".

## 4. Recommended evaluation system (3+1 tiers)

| Tier | Content | Frequency | Role |
|---|---|---|---|
| L0 | Unit/integration tests: ACL evaluation, RRF, chunk anchors, source protection, provider contracts | every commit | fast, deterministic guarantees |
| L1 | current 51-case synthetic baseline | every PR / retrieval change | fast regression; fails on threshold breach or leakage |
| L2 | public anchor: fixed sample of Qasper validation (100–200 questions first), optional BEIR/T2Retrieval for embedding models | releases / model changes | provides external validity, avoids overfitting to our own fixtures |
| L3 | **internal blind holdout** (primary acceptance) | every release candidate, rolling periodically | the real gate over real corpora, queries, Chinese/English, multi-hop, filters, no-answer, ACL |
| L4 (optional) | end-to-end answer scoring: citation support, groundedness, token efficiency | reported separately | checks whether retrieval results suffice to answer; not part of primary retrieval metrics |

Recommended primary retrieval metrics:

- `DocRecall@k`, `MRR@10`, `nDCG@10` (report binary relevance and graded relevance separately);
- **EvidenceRecall@k** = proportion of required evidence anchors/spans covered by the returned top-k sections; also report `AnyEvidence@k` and `AllEvidence@k`;
- **NoAnswerFP**: proportion of no-answer questions returning any document (lower is better); ACL/`must_not_return` leakage must be 0;
- for queries with filters, report "filter compliance rate" and keep bucket breakdowns in the metrics;
- record P50/P95 latency, query embedding upstream error rate, and summary/embedding token cost per provider; do not average latency away.

**Why not just LLM judge/Accuracy**: this is the confusion OpenViking's own RAG README warns about; judges are also unstable, expensive, and irreproducible. A judge may serve as an L4 auxiliary signal and must first be aligned with human spot checks; it is not a primary gate.

## 5. How to build an internal holdout that is not self-deception

### 5.1 Freeze the corpus first, then write questions

- Build the evaluation corpus from a real, representative document snapshot: multiple sources/domains, mixed Chinese/English, long and short documents, duplicates/multiple perspectives, deprecated/stale, restricted groups. Keep original ACLs, permission groups, and statuses.
- Reserve at least one batch of "documents never seen during development" as the final holdout; if splitting by query is the only realistic option, still hold out grouped by document — questions from the same document must not span dev/test.
- Record the corpus commit/version/hash; reports expire when documents change — do not silently re-annotate.

### 5.2 Query sources and annotation

- **Real sources first**: user support questions, real asks in Slack/tickets/incident reviews, "I remember there was a doc..." remarks from standups/interviews. Collect verbatim first, then calibrate into evaluable queries.
- **Constructed supplements** (LLM drafting is allowed, but human acceptance is mandatory): each query must include at least:
  - `query` (how a user would ask; must not copy a title);
  - `bucket` (exact / paraphrase / mixed / multi-doc / ambiguous / filter / lifecycle / no_answer / permission);
  - `gold`: required doc_id + required anchor/evidence span; do not write only a document name;
  - `acceptable` (optional: genuinely reasonable alternative documents, distinguished from required);
  - `must_not_return` (document ids forbidden by ACL/lifecycle);
  - `notes` (why the answer is these evidence spans).
- **At least two independent annotators**: first align on 20 pilot cases, then 100% double annotation or at least 20% double annotation + dispute adjudication; report agreement (cohen's kappa / disagreement counts). Every answerable case must have locatable evidence spans sufficient to support the answer; delete questions with insufficient or ambiguous evidence rather than forcing them in.
- **Make no_answer hard**: not just obviously irrelevant terms like "marriage leave"; build near-domain negatives: an adjacent version of the same product, a feature that does not exist, a similar name without the attribute, only outdated documents. Record "why there is no answer" for each no_answer.
- **Permission/lifecycle is not a side test**: separate buckets; cover both positive and denied cases for each role/group; `must_not_return` must be precise to document ids.
- **No leakage**: queries must not contain full titles or anchor text; do not use retrieval output or current summaries as question material. LLM questions generated from chunks may only be drafts; a human must verify "this question could be asked without seeing the context" and the surface-form answer must not be copied.

### 5.3 Recommended quotas (first formal version)

Start with **200 answerable + 80 negative**, then expand to **300–400 answerable + 100 negative** once the process is proven:

| Category | First target | Notes |
|---|---:|---|
| exact identifiers/paths/error codes | 50 | tests lexical and character preservation |
| natural paraphrase/cross-lingual | 50 | tests semantics and Chinese |
| mixed (identifier + context) | 30 | closest to real incident queries |
| multi-document/multi-hop | 25 | must return multiple pieces of evidence; nearly absent from the current baseline |
| ambiguous (multiple legitimate answers) | 20 | annotate gold sets; do not force a single answer |
| filter/scope/lifecycle | 25 | explicit domain/doc_type/tag/status |
| summary-answerable (clues only in summaries) | 0 for now, observe | start with a 10–20 case diagnostic slice to confirm L0 contribution |
| **no_answer near-domain negatives** | 50 | as important as answerable |
| **permission** | 20 | 0-leak hard gate |
| **lifecycle** | 10 | deprecated/superseded/source_deleted must not be returned |

Numbers are a starting point, not dogma; what matters is a minimum n per bucket, confidence intervals in reports, and not treating 1.0 on 5 ambiguous cases as "stable".

### 5.4 Splitting and blind testing

- One `dev` (viewable; for tuning thresholds/RRF/prompts) and one `holdout` (kept out of the development loop).
- Holdout file ownership/directory permissions separated from development, version-locked (hash/signature); run only at releases; reports provide only aggregate metrics and failure categories — per-case details are not used for tuning until the next rotation.
- If LLMs must generate questions: have them draft from documents, then have an independent person/model review "answerable, evidence, no leakage"; only human-confirmed questions enter the holdout.
- Rotation: replace 10–20% of the holdout each quarter/major change, keeping old sets to detect drift; pin the version in every report.

### 5.5 Validate the test set with "mutation testing"

This is the key to answering "can it detect problems once built". Every deliberate breakage must visibly worsen the corresponding bucket:

| Deliberate breakage | Metric expected to drop |
|---|---|
| Disable the lexical channel / zero the BM25 weight | exact/mixed/identifier buckets |
| Disable dense / swap vectors for random or a wrong model | paraphrase/Chinese/cross-lingual buckets |
| Disable the summary channel or clear the summary index | summary-sensitive slice; if nothing drops, questions do not depend on summaries |
| Remove ACL/`must_not_return` checks | leak > 0, must fail |
| No chunk segmentation / wrong anchors / truncated bodies | EvidenceRecall/SectionHit |
| Replace RRF with random or doc-ID ordering | MRR/nDCG should drop significantly |
| Remove status filtering | lifecycle bucket shows forbidden docs |
| Raise the dense floor (e.g. 0.8) | answerable recall drops; no_answer FP also drops, showing the trade-off |

If every deliberate breakage still scores high, the test set is too easy or the metrics miss the capability; add hard negatives, paraphrases, and cross-document questions. Also test **idle/random retrieval**: high scores must not happen by chance.

### 5.6 Sample size and statistics

- The current 41 answerable cases give a 95% CI of about [0.914,1.0]; detecting a 2–3 point improvement needs paired comparisons and larger paired samples. The first formal holdout uses 200–400 answerable plus 50–100 negatives;
- report n and Wilson 95% CI per bucket; use **document-clustered bootstrap** for MRR/nDCG (multiple questions per document are not independent);
- compare two versions with paired bootstrap / permutation over the same query set, reporting the difference and CI — do not look only at overall averages;
- fix 3–5 key gates first (e.g. leak=0, no_answer no worse than baseline, exact recall not decreasing), then look at average gains. Targets should be pre-registered on the first holdout round, not changed after the fact.

## 6. Recommended rollout order

### Step 1 (first, 1–2 days)

- Download **Qasper validation** (281 papers / 1,005 questions, CC BY 4.0) and write our own lightweight adapter — do not copy OpenViking AGPL code.
- Pin a small sample of 100–200 questions first: raw question + necessary paper reference; **do not prepend the paper title to the query and then call it "full-corpus document retrieval"**. Make clear it measures "chunk evidence retrieval given the paper / known context".
- Pick questions labeled `unanswerable` from the raw questions as negatives (the OpenViking adapter drops them by default).

### Step 2 (primary acceptance, 1–2 weeks)

- Build an internal blind set of 200 answerable + 80 negative (pilot-annotate 20 first to align the rubric).
- First extend `kbeval` with evidence/span-level metrics and per-document CIs; the semantics of `AcceptableDocs` vs `Gold` must be distinguished (the current implementation counts acceptable in the recall denominator — decide before scaling).
- Run the §5.5 mutation checklist once and confirm each item shows the expected drop.

### Step 3 (once stable)

- Every PR runs L0+L1 (seconds).
- Every release candidate / model / threshold change runs L2+L3; L4 is a report appendix only.
- Model selection (BGE-M3 vs other local/external embeddings) is checked on both separate BEIR/T2Retrieval subsets and the internal holdout; thresholds are tuned only on dev — the holdout never participates in tuning.

## 7. Things not recommended now

- Do not import OpenViking's whole `benchmark/RAG` scoring as an AskQu metric; its scores are affected by the generation/judge models and depend on the OpenViking service and AGPL code;
- Do not use Locomo / OmniDocBench as retrieval quality proof;
- Do not directly adopt FinanceBench/SyllabusQA as the main set (neither the PDF/OCR pipeline nor the licenses fit);
- Do not keep relying only on 51 same-source fixtures and treat 1.0 as quality proof;
- Do not auto-generate thousands of questions with an LLM without human review — that just scales up "writing and grading your own exam".

## 8. Sources (accessed 2026-12-30)

- [OpenViking benchmark overview (Chinese)](https://github.com/volcengine/OpenViking/blob/main/benchmark/README_zh.md)
- [OpenViking RAG evaluation docs (Chinese)](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/README_zh.md)
- [OpenViking RAG metrics.py](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/src/core/metrics.py)
- [OpenViking Qasper adapter](https://github.com/volcengine/OpenViking/blob/main/benchmark/RAG/src/adapters/qasper_adapter.py)
- [OpenViking LICENSE (AGPL-3.0)](https://github.com/volcengine/OpenViking/blob/main/LICENSE)
- [Qasper dataset card (CC BY 4.0)](https://huggingface.co/datasets/allenai/qasper)
- [FinanceBench repo (CC BY-NC 4.0 data card)](https://github.com/patronus-ai/financebench)
- [SyllabusQA (CC BY-NC-SA 4.0)](https://arxiv.org/abs/2403.14666)
- [RAGBench (CC BY 4.0)](https://arxiv.org/abs/2407.11005) / [data card](https://huggingface.co/datasets/galileo-ai/ragbench)
- [BEIR](https://arxiv.org/abs/2104.08663)
- [T2Retrieval (MTEB)](https://leaderboard.mteb.org/tasks/T2Retrieval)
- [CRAG](https://arxiv.org/abs/2406.04744)
- [BrowseComp-Plus](https://github.com/texttron/BrowseComp-Plus)
