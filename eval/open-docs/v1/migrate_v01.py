#!/usr/bin/env python3
"""Migrate the 81 frozen v0.1 cases into the v1 schema (read-only on v0.1).

Output: queries.d/v01-migrated.jsonl. IDs stay `int-*` for report
comparability; provenance is public_authored (two-annotator reviewed).
"""

from __future__ import annotations

import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
V01 = HERE.parent

ANSWERABLE = {"exact", "fuzzy", "mixed", "multi", "ambiguous", "filter"}

# v1 upgrade for migrated no_answer cases (REVIEW-v0.1 recommendation 1):
# per-case failure_mode + nearest-neighbor rationale, replacing the shared
# v0.1 template note.
NO_ANSWER_UPGRADE = {
    "int-noanswer-001": ("out_of_scope",
        "no mobile app exists in corpus; nearest neighbor is the React web UI docs, which describe no mobile client"),
    "int-noanswer-002": ("removed_or_nonexistent_feature",
        "corpus explicitly states Okta/OIDC SSO is not implemented; under the empty no_answer_mode this must return empty, not the 'not implemented' doc"),
    "int-noanswer-003": ("near_wrong_entity",
        "near-domain: deploy/k8s docs describe raw manifests/kustomize, but no Helm chart repository exists in the corpus"),
    "int-noanswer-004": ("near_wrong_entity",
        "near-domain: retrieval backend docs cover pgvector/BGE-M3 only; Elasticsearch is never a supported backend"),
    "int-noanswer-005": ("out_of_scope",
        "no IaC content in corpus; nearest neighbor is deploy/k8s manifests, which are not Terraform/EKS"),
    "int-noanswer-006": ("out_of_scope",
        "no Java SDK in corpus; nearest neighbor is the REST/MCP API docs"),
    "int-noanswer-007": ("out_of_scope",
        "no Rust SDK in corpus; nearest neighbor is the REST/MCP API docs"),
    "int-noanswer-008": ("out_of_scope",
        "self-hosted product has no billing concept anywhere in corpus"),
    "int-noanswer-009": ("removed_or_nonexistent_feature",
        "no PDF export feature in corpus; nearest neighbor is the web UI reading views"),
    "int-noanswer-010": ("near_wrong_entity",
        "near-domain: GitHub/Confluence connectors exist, but Snowflake sync is never mentioned"),
}


def main() -> None:
    out = HERE / "queries.d"
    out.mkdir(exist_ok=True)
    n = 0
    with (out / "v01-migrated.jsonl").open("w", encoding="utf-8") as w:
        for line in (V01 / "queries.jsonl").read_text(encoding="utf-8").splitlines():
            q = json.loads(line)
            case = {
                "id": q["id"],
                "split": "holdout",
                "query": q["query"],
                "query_origin": "public_authored",
                "bucket": q["bucket"],
                "slices": ["askqu-repo"],
                "expected": {
                    "answerable": q["bucket"] in ANSWERABLE,
                    "no_answer_mode": "empty",
                },
                "notes": q.get("notes", ""),
            }
            if q["bucket"] == "multi":
                files = {g["doc_key"].split("#")[0] for g in q["gold"]}
                if len(files) > 1:
                    case["slices"].append("cross-file")
            if q["bucket"] == "no_answer" and q["id"] in NO_ANSWER_UPGRADE:
                case["failure_mode"], case["notes"] = NO_ANSWER_UPGRADE[q["id"]]
            if q.get("gold"):
                case["gold"] = [{"doc_key": g["doc_key"]} for g in q["gold"]]
            if q.get("must_not_return_keys"):
                case["must_not_return_keys"] = q["must_not_return_keys"]
            for f in ("doc_type", "domain", "tags"):
                if q.get(f):
                    case[f] = q[f]
            w.write(json.dumps(case, ensure_ascii=False) + "\n")
            n += 1
    print(f"migrated {n} cases -> queries.d/v01-migrated.jsonl")


if __name__ == "__main__":
    main()
