#!/usr/bin/env python3
"""System-agnostic bake-off scorer.

Each system under test produces a results JSONL:
    {"id": "q-exact-001", "returned": ["CellBringup/x.md", ...]}
`returned` is the ranked top-K (K=10) list of repo-relative doc paths the
system gave for that query (empty for no results).

Scoring matches kbeval: hit@10 / recall / MRR / nDCG over answerable cases,
no_answer correct rate (empty returned = correct), per-bucket breakdown.

    python3 tools/bakeoff/score.py -queries eval/queries.pilot.1.1.jsonl \
        -results /tmp/bakeoff/results.openviking.jsonl
"""

from __future__ import annotations

import argparse
import json
import math
import sys
from collections import defaultdict


def load_cases(path):
    cases = []
    with open(path) as f:
        for line in f:
            line = line.strip()
            if line:
                cases.append(json.loads(line))
    return cases


def gold_keys(case):
    keys = {g["doc_key"] for g in case.get("gold", []) if g.get("doc_key")}
    keys.update(case.get("acceptable_docs", []) or [])
    return keys


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("-queries", required=True)
    ap.add_argument("-results", required=True)
    ap.add_argument("-k", type=int, default=10)
    args = ap.parse_args()

    cases = load_cases(args.queries)
    results = {}
    with open(args.results) as f:
        for line in f:
            line = line.strip()
            if line:
                r = json.loads(line)
                results[r["id"]] = [p for p in r.get("returned", [])][: args.k]

    buckets = defaultdict(list)
    for c in cases:
        buckets[c["bucket"]].append(c)

    def score(case_list):
        n_ans = hits = 0
        recall_sum = mrr_sum = ndcg_sum = 0.0
        n_noans = noans_ok = 0
        for c in case_list:
            rel = gold_keys(c)
            got = results.get(c["id"], [])
            if not rel:
                n_noans += 1
                if len(got) == 0:
                    noans_ok += 1
                continue
            n_ans += 1
            hit_docs = [p for p in dict.fromkeys(got) if p in rel]
            if hit_docs:
                hits += 1
            recall_sum += len({p for p in got if p in rel}) / len(rel)
            for i, p in enumerate(got):
                if p in rel:
                    mrr_sum += 1.0 / (i + 1)
                    break
            dcg = sum((1.0 / math.log2(i + 2)) for i, p in enumerate(got) if p in rel)
            ideal = sum(1.0 / math.log2(i + 2) for i in range(min(len(rel), args.k)))
            ndcg_sum += dcg / ideal if ideal else 0.0
        row = {
            "n": len(case_list),
            "hit": hits / n_ans if n_ans else None,
            "recall": recall_sum / n_ans if n_ans else None,
            "mrr": mrr_sum / n_ans if n_ans else None,
            "ndcg": ndcg_sum / n_ans if n_ans else None,
            "no_answer": (noans_ok / n_noans) if n_noans else None,
        }
        return row

    def fmt(row):
        def f(v):
            return "  —  " if v is None else f"{v:.3f}"
        return (f"n={row['n']:<3} hit={f(row['hit'])} recall={f(row['recall'])} "
                f"mrr={f(row['mrr'])} ndcg={f(row['ndcg'])} no_answer={f(row['no_answer'])}")

    overall = score(cases)
    print(f"OVERALL  {fmt(overall)}")
    for name in sorted(buckets):
        print(f"  {name:<10} {fmt(score(buckets[name]))}")

    missing = [c["id"] for c in cases if c["id"] not in results]
    if missing:
        print(f"WARNING: {len(missing)} cases have no results row: {missing[:5]}", file=sys.stderr)


if __name__ == "__main__":
    main()
