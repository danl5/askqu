#!/usr/bin/env python3
"""Create synthetic native documents for a local load pilot.

Not part of the product path. Uses the public HTTP API and the dev identity
header. Run a server with KB_DEV_AUTH=1 first:

    KB_BASE_URL=http://127.0.0.1:8080 python3 tools/seed_load_docs.py --count 200
"""
from __future__ import annotations

import argparse
import json
import urllib.request
from concurrent.futures import ThreadPoolExecutor

DOMAINS = ["payments", "compute", "storage", "security"]
TYPES = ["runbook", "howto", "reference", "faq", "note"]
TOPICS = [
    "retry and backoff", "access management", "failure troubleshooting",
    "onboarding steps", "capacity planning", "incident recovery",
    "configuration reference", "architecture decision",
]


def call(base: str, method: str, path: str, body=None) -> dict:
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header("X-KB-Dev-User", "alice")
    if body is not None:
        req.add_header("Content-Type", "application/json")
    with urllib.request.urlopen(req, timeout=120) as response:
        return json.loads(response.read().decode() or "{}")


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--base", default="http://127.0.0.1:8080")
    p.add_argument("--count", type=int, default=200)
    p.add_argument("--workers", type=int, default=6)
    args = p.parse_args()

    def one(i: int) -> str:
        domain = DOMAINS[i % len(DOMAINS)]
        topic = TOPICS[i % len(TOPICS)]
        dtype = TYPES[i % len(TYPES)]
        title = f"{domain} {topic} note {i:03d}"
        body = (
            f"# {title}\n\n"
            f"This {domain} document covers {topic} for the {domain} team in environment number {i}.\n\n"
            f"## Retry policy\n\n"
            f"Use retry_after and exponential backoff after ERR_RATE_LIMIT. "
            f"Apply a unique idempotency key for request {i}.\n\n"
            f"## Operations\n\n"
            f"The {domain} service owner should check the runbook, capacity, and access group before rollout. "
            f"Reference marker: {domain}-{i % 37}.\n\n"
            f"## Notes\n\n"
            f"Do not retry after ERR_FRAUD_BLOCK. Contact the on-call owner for incident {i}.\n"
        )
        doc = call(args.base, "POST", "/api/docs", {
            "title": title,
            "summary": f"{domain} {topic} guidance (synthetic load fixture {i})",
            "doc_type": dtype,
            "domain": [domain],
            "audience": ["sre" if i % 2 else "engineering"],
            "applies_to": ["v2"],
            "content_markdown": body,
        })["document"]
        call(args.base, "POST", f"/api/docs/{doc['id']}/publish")
        return doc["id"]

    with ThreadPoolExecutor(max_workers=args.workers) as pool:
        ids = list(pool.map(one, range(args.count)))
    print(json.dumps({"created_and_published": len(ids), "first": ids[:1]}))


if __name__ == "__main__":
    main()
