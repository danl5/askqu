#!/usr/bin/env python3
"""Merge v1/queries.d/*.jsonl into v1/queries.jsonl and validate.

Hard checks (exit 1): schema, id uniqueness/pattern, gold + must_not_return
key resolution against v1/fixture.json, split self-leak, evidence anchors,
bucket shapes, duplicate queries, filter metadata + title avoidance,
no_answer rationale + failure_mode.
Soft report: bucket/domain counts vs AUTHORING.md targets.

Read-only on inputs other than the merged output. Run after editing
anything under queries.d/.
"""

from __future__ import annotations

import json
import re
import sys
from collections import Counter
from pathlib import Path

HERE = Path(__file__).resolve().parent

ANSWERABLE = {"exact", "fuzzy", "mixed", "multi", "ambiguous", "filter", "summary"}
NEGATIVE = {"no_answer", "permission", "lifecycle", "stale", "filter_exclude"}
BUCKETS = ANSWERABLE | NEGATIVE
# Scenario buckets mix positive controls (answerable, gold) with deny cases
# (not answerable, must_not_return_keys) in one metrics row.
MIXED_EXPECTATION = {"permission", "lifecycle", "stale"}
FAILURE_MODES = {
    "near_wrong_entity", "wrong_version", "removed_or_nonexistent_feature",
    "cross_doc_misattribution", "out_of_scope",
}
ID_RE = re.compile(r"^(int-[a-z]+-\d+|od-[hdf]-[a-z]+-\d+)$")
SPLITS = ("holdout", "dev", "feature")
TARGETS = {  # AUTHORING.md; soft report only
    "holdout": {"answerable": 200, "negative": 80},
    "dev": {"answerable": 100, "negative": 30},
}


def norm(s: str) -> str:
    return re.sub(r"[\s\W_]+", "", s.lower())


def main() -> int:
    fixture = {d["key"]: d for d in json.loads((HERE / "fixture.json").read_text(encoding="utf-8"))}
    cases: list[dict] = []
    for f in sorted((HERE / "queries.d").glob("*.jsonl")):
        for i, line in enumerate(f.read_text(encoding="utf-8").splitlines(), 1):
            c = json.loads(line)
            c["_src"] = f"{f.name}:{i}"
            cases.append(c)

    errors: list[str] = []
    warns: list[str] = []

    def err(c: dict, msg: str) -> None:
        errors.append(f"{c.get('id', '?')} ({c['_src']}): {msg}")

    ids: Counter[str] = Counter(c["id"] for c in cases)
    queries: dict[str, str] = {}
    for c in cases:
        cid, bucket = c["id"], c.get("bucket")
        for field in ("split", "query", "query_origin", "bucket", "expected", "notes"):
            if field not in c:
                err(c, f"missing field {field}")
        if not ID_RE.match(cid):
            err(c, f"id does not match {ID_RE.pattern}")
        elif cid.startswith("od-") and cid.split("-")[2] != bucket.replace("_", ""):
            err(c, f"id bucket prefix != bucket {bucket}")
        if ids[cid] > 1:
            err(c, "duplicate id")
        if c.get("split") not in SPLITS:
            err(c, f"split must be {'|'.join(SPLITS)}")
        if bucket not in BUCKETS:
            err(c, f"unknown bucket {bucket}")
            continue
        if c.get("query_origin") not in ("public_authored", "llm_draft", "llm_draft_reviewed"):
            err(c, "bad query_origin")
        exp = c.get("expected", {})
        if bucket in MIXED_EXPECTATION:
            if "answerable" not in exp:
                err(c, f"{bucket} case must declare expected.answerable (control vs deny)")
        elif exp.get("answerable") != (bucket in ANSWERABLE):
            err(c, f"expected.answerable inconsistent with bucket {bucket}")
        if bucket in NEGATIVE and exp.get("answerable") is False and exp.get("no_answer_mode") != "empty":
            err(c, "negative case must record no_answer_mode=empty")

        nq = norm(c.get("query", ""))
        if nq in queries:
            err(c, f"duplicate query of {queries[nq]}")
        queries[nq] = cid

        gold = c.get("gold", [])
        mnr = c.get("must_not_return_keys", [])
        # key resolution + split self-leak (gold and MNR alike).
        # Leak is directional: a dev case referencing a holdout key lets tuning
        # optimize for holdout content. A holdout case referencing a dev key is
        # harmless (dev never sees holdout cases), so only dev->holdout errors.
        # Feature docs are behavior fixtures: dev/holdout retrieval-quality
        # cases must not reference them at all, and feature gold must point at
        # feature docs (feature MNR may name any confusable doc).
        for key in [g.get("doc_key", "") for g in gold] + mnr:
            if key not in fixture:
                err(c, f"key not in v1 fixture: {key}")
                continue
            key_split = fixture[key]["split"]
            if c["split"] == "dev" and key_split == "holdout":
                err(c, f"split self-leak: {key} is holdout, case is dev")
            if c["split"] in ("dev", "holdout") and key_split == "feature":
                err(c, f"retrieval-quality case must not reference feature doc {key}")
        if c["split"] == "feature":
            for g in gold:
                key = g.get("doc_key", "")
                if key in fixture and fixture[key]["split"] != "feature":
                    err(c, f"feature case gold must be a feature doc, got {key}")

        # evidence anchors (F1): verbatim substring of the section content
        for g in gold:
            ev = g.get("evidence")
            key = g.get("doc_key", "")
            if ev and key in fixture and ev not in fixture[key]["content_markdown"]:
                err(c, f"evidence not found in {key}: {ev[:60]!r}")
        if cid.startswith("od-") and bucket in ("exact", "mixed"):
            if not all(g.get("evidence") for g in gold):
                err(c, f"{bucket} case requires evidence on every gold")

        # bucket shapes
        if bucket in ("multi", "ambiguous") and len(gold) < 2:
            err(c, f"{bucket} requires >=2 gold")
        if bucket == "no_answer":
            if gold:
                err(c, "no_answer must have no gold")
            if c.get("failure_mode") not in FAILURE_MODES:
                err(c, f"no_answer requires failure_mode in {sorted(FAILURE_MODES)}")
            if len(c.get("notes", "")) < 20:
                err(c, "no_answer notes must state why the corpus cannot answer")
        if bucket in MIXED_EXPECTATION:
            if exp.get("answerable") and not gold:
                err(c, f"{bucket} control case requires gold")
            if exp.get("answerable") is False and not mnr:
                err(c, f"{bucket} deny case requires must_not_return_keys")
        if bucket == "stale" and len(c.get("notes", "")) < 20:
            err(c, "stale notes must state the expected stale behavior")
        if bucket == "summary":
            if "summary" not in c.get("expect_channels", []):
                err(c, "summary case requires expect_channels containing 'summary'")
        if bucket == "filter_exclude":
            if gold:
                err(c, "filter_exclude must have no gold")
            if not mnr:
                err(c, "filter_exclude requires must_not_return_keys (the doc the filter must exclude)")
            if not (c.get("doc_type") or c.get("domain") or c.get("audience") or c.get("applies_to") or c.get("tag") or c.get("tags")):
                err(c, "filter_exclude requires a filter field")
        if bucket == "filter":
            if not (c.get("doc_type") or c.get("domain") or c.get("tag") or c.get("tags") or c.get("audience") or c.get("applies_to")):
                err(c, "filter requires doc_type/domain/tags/audience/applies_to")
            if c["id"].startswith("od-"):  # F3 rule for new cases; int-* grandfathered
                for g in gold:
                    heading = g.get("doc_key", "").split("#")[-1]
                    if len(heading) >= 4 and norm(heading) in nq:
                        err(c, f"filter query contains gold heading {heading!r} (F3)")

    # soft counts
    def kind_of(c: dict) -> str:
        if c["bucket"] in MIXED_EXPECTATION:
            return "answerable" if c.get("expected", {}).get("answerable") else "negative"
        return "answerable" if c["bucket"] in ANSWERABLE else "negative"

    counts = Counter((c["split"], kind_of(c)) for c in cases)
    lines = []
    for split in ("holdout", "dev"):
        for kind in ("answerable", "negative"):
            n = counts[(split, kind)]
            t = TARGETS[split][kind]
            mark = "OK " if n >= t else "LOW"
            lines.append(f"  {split:8} {kind:10} {n:4} / {t}  {mark}")
            if n < t:
                warns.append(f"{split} {kind}: {n} < target {t}")
    lines.append(f"  feature  answerable {counts[('feature', 'answerable')]:4}  negative {counts[('feature', 'negative')]:4}  (no target; hard-gate slices)")
    bucket_counts = Counter(f"{c['split']}:{c['bucket']}" for c in cases)

    merged = HERE / "queries.jsonl"
    merged.write_text(
        "".join(json.dumps({k: v for k, v in c.items() if k != "_src"}, ensure_ascii=False) + "\n" for c in cases),
        encoding="utf-8",
    )
    print(f"merged {len(cases)} cases -> {merged.name}")
    print("\n".join(lines))
    print("buckets:", json.dumps(dict(sorted(bucket_counts.items()))))
    for w in warns:
        print("WARN:", w)
    for e in errors:
        print("ERROR:", e)
    print(f"\n{len(errors)} errors, {len(warns)} warnings")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
