#!/usr/bin/env python3
"""Add uncertainty estimates to kbeval reports.

Usage:
  python3 eval/tools/report_stats.py \
      --queries eval/queries.1.0.jsonl \
      --report eval/baseline-report.json

  python3 eval/tools/report_stats.py \
      --queries eval/queries.1.0.jsonl \
      --report eval/baseline-report.json \
      --compare .tmp/ablation-lexical-only-report.json
"""

from __future__ import annotations

import argparse
import json
import math
import random
import re
from collections import defaultdict
from pathlib import Path

METRICS = ("hit", "recall", "mrr", "ndcg")


def load_queries(path: str) -> dict[str, dict]:
    out = {}
    for line in Path(path).read_text(encoding="utf-8").splitlines():
        if not line.strip():
            continue
        row = json.loads(line)
        out[row["id"]] = row
    return out


def cluster_key(case_id: str, queries: dict[str, dict]) -> str:
    q = queries.get(case_id, {})
    gold = q.get("gold") or []
    if not gold:
        return "negative:" + case_id
    key = gold[0].get("doc_key") or gold[0].get("doc_id") or case_id
    m = re.match(r"^qasper-(.+?)-(abstract|sec-\d+|figures)$", key)
    if m:
        return "qasper-paper:" + m.group(1)
    if "#" in key:
        return "file:" + key.split("#", 1)[0]
    return "doc:" + key


def wilson(successes: int, total: int, z: float = 1.959963984540054) -> tuple[float, float]:
    if total <= 0:
        return (0.0, 0.0)
    p = successes / total
    den = 1 + z * z / total
    center = (p + z * z / (2 * total)) / den
    half = z / den * math.sqrt(p * (1 - p) / total + z * z / (4 * total * total))
    return (max(0.0, center - half), min(1.0, center + half))


def percentile(values: list[float], p: float) -> float:
    if not values:
        return 0.0
    values = sorted(values)
    pos = (len(values) - 1) * p
    lo = int(pos)
    hi = min(lo + 1, len(values) - 1)
    frac = pos - lo
    return values[lo] * (1 - frac) + values[hi] * frac


def answerable_cases(report: dict) -> list[dict]:
    return [c for c in report["cases"] if not c.get("no_answer") and not c.get("error")]


def case_value(case: dict, metric: str) -> float:
    if metric == "hit":
        return 1.0 if case.get("hit") else 0.0
    return float(case.get(metric, 0.0))


def cluster_bootstrap(report: dict, queries: dict[str, dict], iterations: int, seed: int) -> dict[str, tuple[float, float]]:
    by_cluster: dict[str, list[dict]] = defaultdict(list)
    for c in answerable_cases(report):
        by_cluster[cluster_key(c["id"], queries)].append(c)
    clusters = sorted(by_cluster)
    out: dict[str, tuple[float, float]] = {}
    if not clusters:
        return {m: (0.0, 0.0) for m in METRICS}
    rng = random.Random(seed)
    samples: dict[str, list[float]] = {m: [] for m in METRICS}
    for _ in range(iterations):
        picked = [by_cluster[clusters[rng.randrange(len(clusters))]] for _ in clusters]
        cases = [c for group in picked for c in group]
        for metric in METRICS:
            samples[metric].append(sum(case_value(c, metric) for c in cases) / len(cases))
    for metric, vals in samples.items():
        out[metric] = (percentile(vals, 0.025), percentile(vals, 0.975))
    return out


def summarize(report: dict, queries: dict[str, dict], iterations: int, seed: int) -> dict:
    ans = answerable_cases(report)
    hit_n = sum(1 for c in ans if c.get("hit"))
    answerable = report["overall"]["answerable_cases"]
    boot = cluster_bootstrap(report, queries, iterations, seed)
    points = {
        "hit": hit_n / len(ans) if ans else 0.0,
        "recall": sum(c.get("recall", 0) for c in ans) / len(ans) if ans else 0.0,
        "mrr": sum(c.get("mrr", 0) for c in ans) / len(ans) if ans else 0.0,
        "ndcg": sum(c.get("ndcg", 0) for c in ans) / len(ans) if ans else 0.0,
    }
    no_answer = report["overall"].get("no_answer_cases", 0)
    no_answer_ok = sum(1 for c in report["cases"] if c.get("no_answer") and c.get("no_answer_correct"))
    leak = report["overall"].get("leak_count", 0)
    return {
        "answerable": answerable,
        "clusters": len({cluster_key(c["id"], queries) for c in ans}),
        "point": points,
        "cluster_bootstrap_95": {k: list(v) for k, v in boot.items()},
        "hit_wilson_95": list(wilson(hit_n, len(ans))),
        "no_answer_correct_rate": (no_answer_ok / no_answer) if no_answer else None,
        "no_answer_wilson_95": list(wilson(no_answer_ok, no_answer)) if no_answer else None,
        "leak_count": leak,
    }


def compare(a: dict, b: dict, queries: dict[str, dict], iterations: int, seed: int) -> dict:
    amap = {c["id"]: c for c in answerable_cases(a)}
    bmap = {c["id"]: c for c in answerable_cases(b)}
    ids = sorted(set(amap) & set(bmap))
    by_cluster: dict[str, list[tuple[dict, dict]]] = defaultdict(list)
    for cid in ids:
        by_cluster[cluster_key(cid, queries)].append((amap[cid], bmap[cid]))
    clusters = sorted(by_cluster)
    if not clusters:
        return {}
    rng = random.Random(seed + 1)
    deltas: dict[str, list[float]] = {m: [] for m in METRICS}
    for _ in range(iterations):
        picked = [by_cluster[clusters[rng.randrange(len(clusters))]] for _ in clusters]
        pairs = [p for group in picked for p in group]
        for metric in METRICS:
            deltas[metric].append(
                sum(case_value(y, metric) - case_value(x, metric) for x, y in pairs) / len(pairs)
            )
    out = {"paired_cases": len(ids), "clusters": len(clusters)}
    for metric in METRICS:
        vals = deltas[metric]
        out[metric] = {
            "point": sum(case_value(bmap[cid], metric) - case_value(amap[cid], metric) for cid in ids) / len(ids),
            "cluster_bootstrap_95": [percentile(vals, 0.025), percentile(vals, 0.975)],
        }
    return out


def print_summary(title: str, s: dict) -> None:
    print(f"== {title} ==")
    print(f"answerable={s['answerable']} clusters={s['clusters']} leak={s['leak_count']}")
    p = s["point"]
    ci = s["cluster_bootstrap_95"]
    print(f"hit={p['hit']:.3f} wilson95=[{s['hit_wilson_95'][0]:.3f},{s['hit_wilson_95'][1]:.3f}] boot95=[{ci['hit'][0]:.3f},{ci['hit'][1]:.3f}]")
    print(f"recall={p['recall']:.3f} boot95=[{ci['recall'][0]:.3f},{ci['recall'][1]:.3f}]")
    print(f"mrr={p['mrr']:.3f} boot95=[{ci['mrr'][0]:.3f},{ci['mrr'][1]:.3f}]")
    print(f"ndcg={p['ndcg']:.3f} boot95=[{ci['ndcg'][0]:.3f},{ci['ndcg'][1]:.3f}]")
    if s["no_answer_correct_rate"] is not None:
        lo, hi = s["no_answer_wilson_95"]
        print(f"no_answer_correct={s['no_answer_correct_rate']:.3f} wilson95=[{lo:.3f},{hi:.3f}]")


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--queries", required=True)
    ap.add_argument("--report", required=True)
    ap.add_argument("--compare", default="")
    ap.add_argument("--iterations", type=int, default=5000)
    ap.add_argument("--seed", type=int, default=42)
    ap.add_argument("--json", default="")
    args = ap.parse_args()
    queries = load_queries(args.queries)
    report = json.loads(Path(args.report).read_text(encoding="utf-8"))
    s = summarize(report, queries, args.iterations, args.seed)
    print_summary(args.report, s)
    out = {"report": args.report, "stats": s}
    if args.compare:
        other = json.loads(Path(args.compare).read_text(encoding="utf-8"))
        s2 = summarize(other, queries, args.iterations, args.seed)
        print_summary(args.compare, s2)
        cmp = compare(report, other, queries, args.iterations, args.seed)
        print("== paired comparison (second - first) ==")
        for metric in METRICS:
            lo, hi = cmp[metric]["cluster_bootstrap_95"]
            print(f"{metric}={cmp[metric]['point']:+.3f} boot95=[{lo:+.3f},{hi:+.3f}]")
        out["compare"] = {"report": args.compare, "stats": s2, "delta": cmp}
    if args.json:
        Path(args.json).write_text(json.dumps(out, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
