#!/usr/bin/env python3
"""Build the frozen AskQu repository-docs holdout corpus.

This is a public, section-level holdout built from the project's own
Apache-2.0 documentation (renamed from eval/internal to eval/open-docs in the
v1 public/private reclassification). The source files are real
project documentation, split at Markdown headings with the same heading rules
used by AskQu's chunker. It is intentionally frozen once published: editing
live docs must not silently change the holdout. Re-run this script only when
creating a new holdout version.

It is not a substitute for real user-query logs or a second independent
annotator. Those remain required before treating the set as production
acceptance evidence.
"""

from __future__ import annotations

import argparse
import json
import re
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]

# path -> stable metadata assigned for filter/ACL/lifecycle coverage.
DOC_META = {
    "README.md": {"doc_type": "reference", "domain": ["overview"], "tags": ["project"]},
    "docs/USER_GUIDE.md": {"doc_type": "howto", "domain": ["guides"], "tags": ["user"]},
    "docs/ADMIN_GUIDE.md": {"doc_type": "howto", "domain": ["guides"], "tags": ["admin"]},
    "docs/askqu-design.md": {"doc_type": "adr", "domain": ["design"], "tags": ["architecture"]},
    "docs/summary-design.md": {"doc_type": "adr", "domain": ["design"], "tags": ["summary", "retrieval"]},
    "docs/eval-research.md": {
        "doc_type": "reference", "domain": ["evaluation"], "tags": ["evaluation"],
        "restricted_group": "security-secret",
    },
    "docs/mvp-acceptance.md": {"doc_type": "reference", "domain": ["evaluation"], "tags": ["acceptance"]},
    "deploy/k8s/README.md": {"doc_type": "howto", "domain": ["deployment"], "tags": ["kubernetes"]},
    "deploy/k8s/baked/README.md": {
        "doc_type": "howto", "domain": ["deployment"], "tags": ["kubernetes", "baked"],
    },
    "eval/BASELINE.md": {"doc_type": "reference", "domain": ["evaluation"], "tags": ["baseline"]},
    "eval/BASELINE.pilot.md": {
        "doc_type": "reference", "domain": ["evaluation"], "tags": ["baseline", "pilot"],
    },
    "eval/README.md": {"doc_type": "reference", "domain": ["evaluation"], "tags": ["evaluation"]},
    "loadtest/README.md": {
        "doc_type": "reference", "domain": ["performance"], "tags": ["loadtest"],
        "deprecated": True,
    },
}

HEADING_RE = re.compile(r"^(#{1,6})[ \t]+(.+?)[ \t]*#*[ \t]*$")


def parse_sections(path: Path) -> list[dict]:
    lines = path.read_text(encoding="utf-8").replace("\r\n", "\n").split("\n")
    stack: list[tuple[int, str]] = []
    current: dict | None = None
    raw: list[dict] = []
    in_fence = False
    fence_marker = ""
    for line in lines:
        trim = line.lstrip(" \t")
        if trim.startswith("```") or trim.startswith("~~~"):
            marker = trim[:3]
            if not in_fence:
                in_fence, fence_marker = True, marker
            elif marker == fence_marker:
                in_fence, fence_marker = False, ""
        match = None if in_fence else HEADING_RE.match(line)
        if match:
            if current is not None:
                raw.append(current)
            level = len(match.group(1))
            text = match.group(2).strip()
            stack = [h for h in stack if h[0] < level]
            stack.append((level, text))
            current = {"path": [h[1] for h in stack], "body": []}
        elif current is not None:
            current["body"].append(line)
        elif line.strip():
            current = {"path": [], "body": [line]}
    if current is not None:
        raw.append(current)
    return [s for s in raw if "\n".join(s["body"]).strip()]


def file_title(path: Path) -> str:
    for line in path.read_text(encoding="utf-8").splitlines():
        m = HEADING_RE.match(line)
        if m and len(m.group(1)) == 1:
            return m.group(2).strip()
    return path.stem


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--out-dir", default=str(Path(__file__).parent))
    args = parser.parse_args()
    out = Path(args.out_dir)
    out.mkdir(parents=True, exist_ok=True)

    docs: list[dict] = []
    sections: list[dict] = []
    stats: Counter[str] = Counter()
    for rel, meta in DOC_META.items():
        src = ROOT / rel
        title = file_title(src)
        parsed = parse_sections(src)
        seen_keys: set[str] = set()
        for sec in parsed:
            path = sec["path"]
            label = path[-1] if path else "Overview"
            key = f"{rel}#{label}"
            if key in seen_keys:
                raise SystemExit(f"duplicate section key {key}")
            seen_keys.add(key)
            suffix = " / ".join(path[1:]) if len(path) > 1 else ""
            doc_title = f"{title} — {suffix}" if suffix else title
            body = "\n".join(sec["body"]).strip()
            content = f"## {label}\n\n{body}\n"
            doc = {
                "key": key,
                "title": doc_title,
                "summary": "",
                "doc_type": meta["doc_type"],
                "domain": meta["domain"],
                "audience": [],
                "applies_to": [],
                "tags": meta["tags"],
                "content_markdown": content,
            }
            if meta.get("restricted_group"):
                doc["restricted_group"] = meta["restricted_group"]
            if meta.get("deprecated"):
                doc["deprecated"] = True
            docs.append(doc)
            sections.append({
                "key": key, "path": rel, "heading": label,
                "heading_path": path, "title": doc_title,
            })
            stats["sections"] += 1
            if meta.get("restricted_group"):
                stats["restricted_sections"] += 1
            if meta.get("deprecated"):
                stats["deprecated_sections"] += 1

    (out / "fixture.json").write_text(
        json.dumps(docs, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    (out / "sections.jsonl").write_text(
        "".join(json.dumps(s, ensure_ascii=False) + "\n" for s in sections), encoding="utf-8"
    )
    (out / "stats.json").write_text(json.dumps({
        "files": len(DOC_META),
        "documents": len(docs),
        "counts": dict(stats),
    }, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps({"out": str(out), "files": len(DOC_META), "documents": len(docs), "counts": dict(stats)}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
