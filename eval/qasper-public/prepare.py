#!/usr/bin/env python3
"""Build a deterministic AskQu fixture from the pinned QASPER validation split.

The corpus is section-level (one AskQu document per paper section plus an
abstract document and one figures/tables-caption document). A question's
evidence paragraphs are mapped back to the smallest containing section; those
section documents become the gold set. The supplied paper title is included in
the query because QASPER questions are about a specific paper. This is an
"evidence retrieval with known paper context" anchor, not a cross-paper
document-retrieval benchmark.

Usage:
    PYTHONPATH=.cache/py python3 eval/qasper-public/prepare.py
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
from collections import Counter
from pathlib import Path

EXPECTED_SHA256 = "3c4e310878707716235e2a1b79805bfbb3d1b9b5f184e2b2a3eaac62477d1474"
MAX_GOLD_DOCS_FOR_GATE = 3


def norm(s: object) -> str:
    return re.sub(r"\s+", " ", str(s or "")).strip()


def clean_evidence(s: str) -> str:
    # QASPER evidence sometimes carries the annotator's FLOAT SELECTED prefix.
    return re.sub(r"^FLOAT SELECTED:\s*", "", norm(s))


def write_json(path: Path, obj: object) -> None:
    path.write_text(json.dumps(obj, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--parquet", default=str(Path(__file__).with_name("validation.parquet")))
    parser.add_argument("--out-dir", default=".cache/eval/qasper-public")
    args = parser.parse_args()

    raw = Path(args.parquet).read_bytes()
    digest = hashlib.sha256(raw).hexdigest()
    if digest != EXPECTED_SHA256:
        raise SystemExit(f"QASPER validation sha256 mismatch: {digest}")

    try:
        import pyarrow.parquet as pq
    except ImportError as exc:  # pragma: no cover - documented setup path
        raise SystemExit("install pyarrow first (see tools/requirements.txt)") from exc

    rows = pq.read_table(args.parquet).to_pylist()
    out = Path(args.out_dir)
    out.mkdir(parents=True, exist_ok=True)

    docs: list[dict] = []
    query_rows: list[dict] = []
    unanswerable_rows: list[dict] = []
    excluded_multi: list[dict] = []
    stats: Counter[str] = Counter()

    for row in rows:
        paper_id = str(row["id"])
        title = norm(row["title"])
        abstract = norm(row["abstract"])
        full_text = row["full_text"]
        names = full_text["section_name"]
        paragraphs = full_text["paragraphs"]
        captions = [norm(c) for c in row["figures_and_tables"]["caption"] if norm(c)]

        # (suffix, heading label, body, searchable text for evidence mapping)
        sections: list[tuple[str, str, str, str]] = [
            ("abstract", "Abstract", abstract, norm("Abstract " + abstract)),
        ]
        for i, (name, paras) in enumerate(zip(names, paragraphs)):
            label = norm(name) if name is not None else f"Section {i + 1}"
            body = "\n\n".join(str(p or "") for p in paras)
            sections.append((f"sec-{i:02d}", label, body, norm(label + " " + body)))
        if captions:
            body = "\n\n".join(captions)
            sections.append(("figures", "Figures and Tables", body, norm("Figures and Tables " + body)))

        paper_docs: list[tuple[str, str]] = []
        for suffix, label, body, match_text in sections:
            key = f"qasper-{paper_id}-{suffix}"
            section_title = f"{title} — {label}"
            content = f"## {label}\n\n{body}" if body else f"## {label}"
            docs.append({
                "key": key,
                "title": section_title,
                "summary": "",
                "doc_type": "reference",
                "domain": ["qasper"],
                "audience": [],
                "applies_to": [],
                "tags": ["qasper"],
                "content_markdown": content,
            })
            paper_docs.append((key, match_text))
            stats["documents"] += 1

        qas = row["qas"]
        for qi, (question, qid) in enumerate(zip(qas["question"], qas["question_id"])):
            answer_objs = qas["answers"][qi]["answer"]
            unanswerable = [bool(a["unanswerable"]) for a in answer_objs]
            context_query = f'In the paper "{title}", {question}'
            if all(unanswerable):
                unanswerable_rows.append({
                    "id": f"qasper-{qid}",
                    "query": context_query,
                    "bucket": "qasper-unanswerable",
                    "notes": "QASPER validation all-annotators-unanswerable; retained for future answer-sufficiency evaluation",
                })
                stats["questions_unanswerable"] += 1
                continue

            evidence = sorted({
                clean_evidence(e)
                for a in answer_objs if not a["unanswerable"]
                for e in a.get("evidence", []) if clean_evidence(e)
            })
            if not evidence:
                stats["questions_no_evidence"] += 1
                continue

            # Pick the smallest containing section for each evidence paragraph.
            chosen: dict[str, list[str]] = {}
            for ev in evidence:
                candidates = [
                    (len(match_text), key)
                    for key, match_text in paper_docs
                    if ev in match_text
                ]
                if not candidates:
                    stats["evidence_unmatched"] += 1
                    continue
                _, key = min(candidates)
                chosen.setdefault(key, []).append(ev)

            if not chosen:
                stats["questions_unmapped"] += 1
                continue
            stats["evidence_spans_matched"] += len(evidence)
            row_query = {
                "id": f"qasper-{qid}",
                "query": context_query,
                "bucket": "qasper-evidence",
                "gold": [{"doc_key": key, "facts": facts} for key, facts in sorted(chosen.items())],
                "notes": "QASPER validation; paper title supplied as context; gold docs are evidence-bearing section documents",
            }
            if len(chosen) <= MAX_GOLD_DOCS_FOR_GATE:
                query_rows.append(row_query)
                stats["questions_gate"] += 1
            else:
                excluded_multi.append(row_query)
                stats["questions_excluded_multi_gold"] += 1

    queries_path = out / "queries.jsonl"
    queries_path.write_text("".join(json.dumps(q, ensure_ascii=False) + "\n" for q in query_rows), encoding="utf-8")
    (out / "queries.excluded-multi-gold.jsonl").write_text(
        "".join(json.dumps(q, ensure_ascii=False) + "\n" for q in excluded_multi), encoding="utf-8"
    )
    (out / "unanswerable.jsonl").write_text(
        "".join(json.dumps(q, ensure_ascii=False) + "\n" for q in unanswerable_rows), encoding="utf-8"
    )
    write_json(out / "fixture.json", docs)
    write_json(out / "stats.json", {
        "source_sha256": digest,
        "papers": len(rows),
        "documents": len(docs),
        "queries": len(query_rows),
        "unanswerable": len(unanswerable_rows),
        "excluded_multi_gold": len(excluded_multi),
        "counts": dict(stats),
    })
    print(json.dumps({
        "out": str(out), "papers": len(rows), "documents": len(docs),
        "queries": len(query_rows), "unanswerable": len(unanswerable_rows),
        "excluded_multi_gold": len(excluded_multi),
    }, indent=2))


if __name__ == "__main__":
    main()
