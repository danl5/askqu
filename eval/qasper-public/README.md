**English** | [中文](README.zh-CN.md)

# Qasper public evidence-retrieval anchor

This directory is the **public anchor** for AskQu's retrieval evaluation. It is
not an AskQu-internal corpus and does not test ACLs, filters or no-answer
behavior. Its purpose is to give an external, reproducible signal that AskQu
retrieves evidence from a corpus it did not author.

## Source and scope

- Dataset: **QASPER v0.3 validation**, 281 NLP papers / 1,005 questions.
- License: **CC BY 4.0**; attribution and provenance are in
  [DATASET_NOTICE.md](DATASET_NOTICE.md).
- Corpus conversion: one AskQu native document per paper section, plus one
  Abstract document and one Figures/Tables caption document per paper
  (4,352 documents). The pinned parquet + generator are committed; the large
  generated `fixture.json` is written to `.cache/` and need not be committed.
- Query format: `In the paper "<paper title>", <question>`.
  This is deliberately **evidence retrieval with known paper context**; it is
  not a cross-paper document-selection benchmark. QASPER questions use
  “they/this paper”, so removing the title makes many questions ambiguous.
- Labels: each annotated evidence paragraph is mapped to the smallest paper
  section containing it. All 2,085 evidence paragraphs mapped in validation.
- Gate set: **895 questions** whose gold set has at most 3 section docs.
  - 32 questions with >3 gold sections are in
    `queries.excluded-multi-gold.jsonl` for manual review.
  - 60 all-annotators-unanswerable questions are in `unanswerable.jsonl` for
    future answer-sufficiency evaluation; they are not part of the retrieval
    gate because the corpus still contains the referenced paper.

## Prepare

```bash
# once, if pyarrow is not installed in your Python environment:
# PYTHONPATH=.cache/py python3 -m pip install pyarrow==18.1.0
PYTHONPATH=$PWD/.cache/py python3 eval/qasper-public/prepare.py
```

`prepare.py` verifies the parquet SHA-256 and writes `fixture.json`,
`queries.jsonl`, `queries.excluded-multi-gold.jsonl`, `unanswerable.jsonl`
and `stats.json` under `.cache/eval/qasper-public/`. The committed query files
here are copies of the deterministic output.

## Run

Use a disposable database whose name contains `eval` (the seeder refuses to
reset anything else), and a running BGE-M3 embedding endpoint:

```bash
psql -h localhost -p 55432 -U postgres -d postgres -c \
  'DROP DATABASE IF EXISTS kb_qasper_eval; CREATE DATABASE kb_qasper_eval;'

# start embedding server separately, e.g.:
# HF_HOME=$PWD/.cache/hf HF_HUB_OFFLINE=1 PYTHONPATH=$PWD/.cache/py \
#   python3 tools/embed_server.py --port 18095 --device mps

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_qasper_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbevalseed -fixtures .cache/eval/qasper-public/fixture.json \
  -manifest eval/qasper-public/manifest.json -reset -workers 8

KB_DATABASE_URL="postgres://postgres@localhost:55432/kb_qasper_eval?sslmode=disable" \
KB_EMBEDDING_MODE=http KB_EMBEDDING_URL="http://127.0.0.1:18095/embed" \
go run ./cmd/kbeval -queries eval/qasper-public/queries.jsonl \
  -manifest eval/qasper-public/manifest.json -user alice -k 10 \
  -json eval/qasper-public/report.json

python3 eval/tools/report_stats.py \
  --queries eval/qasper-public/queries.jsonl \
  --report eval/qasper-public/report.json \
  --iterations 2000 --json eval/qasper-public/stats-analysis.json
```

`section_hit` is not used here: each section is already a separate document, so
document-level `Hit@10` / `Recall@10` / `MRR` / `nDCG@10` are the section-level
evidence metrics. All 895 questions are answerable; this set does not measure
no-answer behavior or permission leakage.

Results and mutation runs: [REPORT.md](REPORT.md).
