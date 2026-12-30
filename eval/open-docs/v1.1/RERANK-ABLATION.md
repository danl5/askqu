**English** | [中文](RERANK-ABLATION.zh-CN.md)

# Rerank abstention-gate ablation — NEGATIVE RESULT (2026-12-30)

**Question.** Can a cross-encoder rerank stage (BGE-reranker-v2-m3) fix the
known no-answer gap (v1/v1.1: ~12% abstention on near-domain negatives) via
an abstention gate on the rerank score — and improve ranking (MRR) as a side
benefit?

**Answer: No — rejected by pre-registered criteria at every threshold. Do not
ship a content-based abstention gate.** The eval tooling built for the
ablation stays (`kbeval -rerank-url` / `-rerank-min-score`, per-case
`returned_rerank_scores` in reports); product rerank is **not** justified by
this data.

## Pre-registered criteria (fixed before any dev run)

Choose τ on dev+feature ONLY (170 cases; holdout untouched) maximizing dev
no-answer abstention subject to: (a) dev answerable Hit@10 ≥ baseline−0.03;
(b) feature split hit = 1.000, leaks = 0, channel misses = 0; (c) dev
confusables ≤ baseline+3. Ties broken by dev answerable MRR.

## Setup

- Corpus: v1.1 (`kb_v11_eval`, 874 docs, full summary coverage), dense-only
  operating point (the code default since `dfd7565`).
- `tools/embed_server.py --reranker-model BAAI/bge-reranker-v2-m3` (already
  supported; model in HF cache). Rerank input per doc = title + section
  snippets (~800 chars), fetch 30, truncate to k=10.
- One dev+feature run with the gate disabled produced per-case rerank
  scores; the full τ curve was computed offline (exact: per-doc scores).

## Results

**Pure reorder (no gate) vs dense-only baseline (dev):** hit 0.921 vs 0.931,
MRR 0.742 vs 0.771 — snippet-based rerank *regresses* ranking slightly.
Feature split stays 1.000 / leaks 0.

**τ curve (dev):** no usable separation —

| τ | no-answer abstention | answerable hit | feature hit |
| --- | --- | --- | --- |
| 0.9 | 0.80 | 0.376 | 0.562 |
| 0.5 | 0.60 | 0.644 | 0.750 |
| 0.1 | 0.37 | 0.762 | 0.750 |
| 0.01 | 0.13 | 0.891 | 0.750 |

Score overlap: no-answer top scores median 0.06 but **p90 = 0.93, max =
0.996**; answerable gold scores median 0.85 but **p10 = 0.02, min = 0.0002**.
Criterion (b) fails at *every* τ (feature hit caps at 0.750); criterion (a)
fails for any τ ≥ 0.02.

## Why it fails — two structural causes (both verified per-case)

1. **L0-only recall is incompatible with any content-based gate.** All 4
   feature failures are the `summary` bucket (od-f-summary-001..004,
   gold rerank scores ≈ 0.0002): those docs are reachable *only* through the
   L0 summary because the query surface (invented tokens) appears nowhere in
   the content. A gate on content similarity must abstain on them — by
   construction. Any future gate would need channel-aware inputs (rerank
   query-vs-summary for L0-recalled docs).
2. **Authored hard negatives defeat topical verification.** 12/41 negative
   cases score > 0.5 (up to 0.996): they are nearest-neighbor confusables by
   design — wrong version (K8s 1.21 dnsPolicy), nonexistent parameter
   (`--sort-by-restarts`), cross-doc misattribution (PostgreSQL 的
   EndpointSlice). The cross-encoder verifies "this doc discusses the topic"
   (it does), not "this doc answers this exact question" (it doesn't).
   Fact-level answerability is beyond snippet-scale cross-encoding.

## Consequences for the no-answer gap (updated understanding)

- Score floors: ruled out (v1 Phase 4 — confusables outscore gold).
- Cross-encoder gate on snippets: ruled out (this report).
- Remaining viable paths, in order of alignment with the product contract
  ("results are evidence sections; the caller verifies before citing"):
  1. **Consumption-layer verification** — the human/Agent reads the section;
     AskQu already states this contract in the UI/docs. Optionally expose
     rerank-style scores as an `evidence_strength` hint (no gating).
  2. **LLM answerability judge on full section text** — heavier, less
     deterministic; would need its own dev-tuned/holdout-verified ablation
     and channel-aware treatment for L0 docs.
  3. Channel-aware rerank (query-vs-summary for L0 recalls, full section
     text for chunk recalls) — may fix cause 1, cannot fix cause 2.
- The no-answer gap stands as documented future work; it is a mechanism
  problem, not a tuning problem, and is now twice confirmed.

## Reproduce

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

Raw run: `.tmp/v11-rerank-dev-feature.json` (not committed; regenerable in
~2 min with the commands above).
