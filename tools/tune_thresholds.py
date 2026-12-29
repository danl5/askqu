#!/usr/bin/env python3
"""Pick (KB_LEXICAL_MIN_SCORE, KB_DENSE_MIN_SCORE) from kbscore output.

A case returns results iff lex_top >= L or dense_top >= D (top score is the
max, so emptiness is fully determined by the two tops). Grid-search the
floors that maximize no_answer correctness while keeping every answerable
case non-empty; prefer the least aggressive pair (lowest D, then lowest L)
to minimize ranking side effects.

Usage:
  go run ./cmd/kbscore -queries eval/queries.X.jsonl -user alice > scores.tsv
  python3 tools/tune_thresholds.py scores.tsv

Then confirm ranking metrics with a full kbeval run at the suggested floors.
"""
import sys


def main(path):
    rows = []
    with open(path) as f:
        header = f.readline()
        for line in f:
            p = line.rstrip("\n").split("\t")
            if len(p) < 7:
                continue
            rows.append({
                "id": p[0], "bucket": p[1], "answerable": p[2] == "yes",
                "lex": float(p[3]), "dense": float(p[5]),
            })
    if not rows:
        sys.exit("no rows in " + path)

    # Candidate floors: just above each no_answer top score (plus 0 = off).
    eps = 1e-4
    lex_cands = sorted({0.0} | {r["lex"] + eps for r in rows if not r["answerable"] and r["lex"] > 0})
    dense_cands = sorted({0.0} | {r["dense"] + eps for r in rows if not r["answerable"] and r["dense"] > 0})

    # Freeze line first: zero answerable casualties is a hard constraint.
    # Among surviving pairs, maximize no_answer correctness, then prefer the
    # least aggressive floors (lowest D, then lowest L).
    best = None
    na = [r for r in rows if not r["answerable"]]
    ans = [r for r in rows if r["answerable"]]
    for L in lex_cands:
        for D in dense_cands:
            def empty(r):
                return r["lex"] < L and r["dense"] < D
            casualties = [r["id"] for r in ans if empty(r)]
            if casualties:
                continue
            correct = sum(1 for r in na if empty(r))
            key = (correct, -D, -L)
            if best is None or key > best[0]:
                best = (key, L, D, correct)
    if best is None:
        sys.exit("no casualty-free threshold pair; thresholds alone cannot separate this set")
    _, L, D, correct = best
    print(f"KB_LEXICAL_MIN_SCORE={L:.4f} KB_DENSE_MIN_SCORE={D:.4f}")
    print(f"no_answer correct: {correct}/{len(na)}, answerable casualties: none (hard constraint)")
    if correct < len(na):
        residual = [r["id"] for r in na if not (r["lex"] < L and r["dense"] < D)]
        print(f"residual no_answer (need non-threshold signals): {residual}")


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "/tmp/scores.tsv")
