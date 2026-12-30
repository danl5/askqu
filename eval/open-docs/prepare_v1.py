#!/usr/bin/env python3
"""Build the v1 open-docs corpus (dev/holdout, document-disjoint).

v1 = the 13 frozen v0.1 repo docs (holdout, keys identical to v0.1) plus the
pinned public snapshots under sources/ (split per source, alternating by
sorted filename: even -> holdout, odd -> dev; deterministic).

Split design (locked 2026-12-30, see docs/eval-dataset-v1-plan.md):
holdout = 13 repo docs (incl. the reviewed 81 v0.1 cases) + 20 source docs;
dev = 19 source docs. v0.1 was only ever inspected at aggregate level once;
no per-case tuning happened, and v1 freezes the holdout from here on.

Outputs (never touches the frozen v0.1 files):
  v1/fixture.json   section-level docs, same shape as v0.1 + "split"/"source_ref"
  v1/sections.jsonl key/path/heading index
  v1/stats.json     counts
"""

from __future__ import annotations

import json
import re
from collections import Counter
from pathlib import Path

from prepare import DOC_META as V01_DOC_META
from prepare import HEADING_RE

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
SOURCES = HERE / "sources"

# source dir -> (upstream repo, pinned ref) for provenance in fixture docs.
SOURCE_REF = {
    "kubernetes": "kubernetes/website@1269222d2d507cba197ea3873d0ad106123d7fcf",
    "prometheus": "prometheus/docs@2397028e2a89442aa38efd02d61b3c7cdff32b96 + prometheus/prometheus@6aea7b8faf8afab2bc49c1466eb2978a8523ca48",
    "helm": "helm/helm-www@25911ba879bbdc9f5329a2b185d5aa92127290a3",
    "postgresql": "postgresql.org/docs/18 (HTML snapshot, sha256-pinned)",
}

# rel path under sources/ -> filter metadata (doc_type, domain, tags).
NEW_DOC_META = {
    "kubernetes/configmap.md": ("reference", ["configmap", "configuration"]),
    "kubernetes/daemonset.md": ("reference", ["daemonset", "workload"]),
    "kubernetes/deployment.md": ("reference", ["deployment", "workload"]),
    "kubernetes/dns-pod-service.md": ("reference", ["dns", "networking"]),
    "kubernetes/ingress.md": ("reference", ["ingress", "networking"]),
    "kubernetes/job.md": ("reference", ["job", "workload"]),
    "kubernetes/kube-scheduler.md": ("reference", ["scheduler"]),
    "kubernetes/kubectl-quick-reference.md": ("reference", ["kubectl", "cli"]),
    "kubernetes/persistent-volumes.md": ("reference", ["storage"]),
    "kubernetes/pods.md": ("reference", ["pod", "workload"]),
    "kubernetes/probes.md": ("howto", ["probes", "health"]),
    "kubernetes/rbac.md": ("reference", ["rbac", "security"]),
    "kubernetes/secret.md": ("reference", ["secret", "configuration"]),
    "kubernetes/service.md": ("reference", ["service", "networking"]),
    "kubernetes/statefulset.md": ("reference", ["statefulset", "workload"]),
    "prometheus/alerting-practices.md": ("howto", ["alerting", "best-practices"]),
    "prometheus/alerting-rules.md": ("reference", ["alerting", "rules"]),
    "prometheus/data-model.md": ("reference", ["data-model"]),
    "prometheus/jobs-and-instances.md": ("reference", ["jobs"]),
    "prometheus/metric-types.md": ("reference", ["metrics"]),
    "prometheus/overview.md": ("reference", ["overview"]),
    "prometheus/querying-basics.md": ("reference", ["promql"]),
    "prometheus/querying-functions.md": ("reference", ["promql", "functions"]),
    "prometheus/querying-operators.md": ("reference", ["promql", "operators"]),
    "prometheus/recording-rules.md": ("reference", ["recording", "rules"]),
    "helm/best-practices-conventions.md": ("howto", ["best-practices"]),
    "helm/charts-hooks.md": ("reference", ["charts", "hooks"]),
    "helm/introduction.md": ("reference", ["overview"]),
    "helm/quickstart.md": ("howto", ["quickstart"]),
    "helm/rbac.md": ("reference", ["rbac", "security"]),
    "helm/template-getting-started.md": ("howto", ["templates"]),
    "postgresql/backup.md": ("reference", ["backup"]),
    "postgresql/config-setting.md": ("reference", ["configuration"]),
    "postgresql/ddl-constraints.md": ("reference", ["ddl", "constraints"]),
    "postgresql/indexes.md": ("reference", ["indexes"]),
    "postgresql/tutorial-join.md": ("howto", ["tutorial", "join"]),
    "postgresql/tutorial-select.md": ("howto", ["tutorial", "select"]),
    "postgresql/tutorial-start.md": ("howto", ["tutorial", "sql"]),
    "postgresql/tutorial-update.md": ("howto", ["tutorial", "update"]),
}

FRONTMATTER_RE = re.compile(r"\A---\n.*?\n---\n", re.S)
FM_TITLE_RE = re.compile(r"^title:\s*[\"']?(.+?)[\"']?\s*$", re.M)
SHORTCODE_RE = re.compile(r"\{\{[<%].*?[%>]\}\}")
GLOSSARY_RE = re.compile(r"\{\{<\s*(?:glossary_tooltip|glossary_definition)\s+([^>]*?)\s*>\}\}")
GLOSSARY_TEXT_RE = re.compile(r'(?:text|prepend)="([^"]*)"')
HTML_COMMENT_RE = re.compile(r"<!--.*?-->", re.S)
ANCHOR_ATTR_RE = re.compile(r"\s*\{#[A-Za-z0-9_-]+\}\s*$")


def clean_source(text: str) -> tuple[str, str | None]:
    """Strip YAML frontmatter / Hugo shortcodes / HTML comments.

    Returns (cleaned_text, frontmatter_title_or_None). No-op for repo docs.
    """
    fm_title = None
    m = FRONTMATTER_RE.match(text)
    if m:
        t = FM_TITLE_RE.search(m.group(0))
        fm_title = t.group(1) if t else None
        text = text[m.end():]
    # glossary shortcodes wrap the displayed word in text=/prepend=; keep it.
    text = GLOSSARY_RE.sub(
        lambda m: (t.group(1) if (t := GLOSSARY_TEXT_RE.search(m.group(1))) else ""),
        text,
    )
    text = SHORTCODE_RE.sub("", text)
    text = HTML_COMMENT_RE.sub("", text)
    return text, fm_title


def parse_sections_text(text: str) -> list[dict]:
    # ponytail: prepare.parse_sections re-implemented on text (not Path) so
    # cleaned source snapshots can be sectioned; repo docs bypass this and
    # are copied verbatim from the frozen v0.1 fixture instead.
    lines = text.replace("\r\n", "\n").split("\n")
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
            # Hugo heading attributes (`## Title {#anchor}`) are not title text.
            text_h = ANCHOR_ATTR_RE.sub("", match.group(2).strip())
            stack = [h for h in stack if h[0] < level]
            stack.append((level, text_h))
            current = {"path": [h[1] for h in stack], "body": []}
        elif current is not None:
            current["body"].append(line)
        elif line.strip():
            current = {"path": [], "body": [line]}
    if current is not None:
        raw.append(current)
    return [s for s in raw if "\n".join(s["body"]).strip()]


def source_title(text: str, fm_title: str | None, stem: str) -> str:
    if fm_title:
        return fm_title
    for line in text.splitlines():
        m = HEADING_RE.match(line)
        if m:
            return m.group(2).strip()
    return stem


def emit_section(rel: str, title: str, sec: dict, meta: dict) -> tuple[dict, dict]:
    path = sec["path"]
    label = path[-1] if path else "Overview"
    key = f"{rel}#{label}"
    suffix = " / ".join(path[1:]) if len(path) > 1 else ""
    doc_title = f"{title} — {suffix}" if suffix else title
    body = "\n".join(sec["body"]).strip()
    doc = {
        "key": key,
        "title": doc_title,
        "summary": "",
        "doc_type": meta["doc_type"],
        "domain": meta["domain"],
        "audience": [],
        "applies_to": [],
        "tags": meta["tags"],
        "content_markdown": f"## {label}\n\n{body}\n",
        "split": meta["split"],
    }
    for opt in ("restricted_group", "deprecated", "source_ref"):
        if meta.get(opt):
            doc[opt] = meta[opt]
    index = {"key": key, "path": rel, "heading": label, "heading_path": path,
             "title": doc_title, "split": meta["split"]}
    return doc, index


def main() -> None:
    out = HERE / "v1"
    out.mkdir(parents=True, exist_ok=True)
    docs: list[dict] = []
    sections: list[dict] = []
    stats: Counter[str] = Counter()
    seen_keys: set[str] = set()

    def add(rel: str, title: str, parsed: list[dict], meta: dict) -> None:
        label_seen: Counter[str] = Counter()
        for sec in parsed:
            # duplicate heading labels within one file get a deterministic
            # " (n)" suffix so keys stay unique and stable across re-runs.
            label = sec["path"][-1] if sec["path"] else "Overview"
            label_seen[label] += 1
            if label_seen[label] > 1:
                sec = {**sec, "path": [*sec["path"][:-1], f"{label} ({label_seen[label]})"]}
            doc, index = emit_section(rel, title, sec, meta)
            if doc["key"] in seen_keys:
                raise SystemExit(f"duplicate section key {doc['key']}")
            seen_keys.add(doc["key"])
            docs.append(doc)
            sections.append(index)
            stats[f"sections_{meta['split']}"] += 1
            if meta.get("restricted_group"):
                stats["restricted_sections"] += 1
            if meta.get("deprecated"):
                stats["deprecated_sections"] += 1

    # 13 frozen repo docs -> holdout. Live repo files have drifted since the
    # v0.1 freeze, so copy the frozen v0.1 fixture verbatim (identity by
    # construction; the 81 v0.1 cases were authored against that content).
    f01 = json.loads((HERE / "fixture.json").read_text(encoding="utf-8"))
    s01 = [json.loads(l) for l in (HERE / "sections.jsonl").read_text(encoding="utf-8").splitlines()]
    for doc in f01:
        d = {**doc, "split": "holdout"}
        docs.append(d)
        seen_keys.add(d["key"])
        stats["sections_holdout"] += 1
        if d.get("restricted_group"):
            stats["restricted_sections"] += 1
        if d.get("deprecated"):
            stats["deprecated_sections"] += 1
    for s in s01:
        sections.append({**s, "split": "holdout"})
    stats["files_holdout"] += len(V01_DOC_META)

    # New source docs, split per source by alternating sorted filenames.
    for source in sorted(SOURCE_REF):
        paths = sorted(p for p in (SOURCES / source).glob("*.md"))
        for i, p in enumerate(paths):
            split = "holdout" if i % 2 == 0 else "dev"
            rel = f"sources/{source}/{p.name}"
            doc_type, tags = NEW_DOC_META[rel.removeprefix("sources/")]
            text, fm_title = clean_source(p.read_text(encoding="utf-8"))
            title = source_title(text, fm_title, p.stem)
            m = {"doc_type": doc_type, "domain": [source], "tags": tags,
                 "split": split, "source_ref": SOURCE_REF[source]}
            add(rel, title, parse_sections_text(text), m)
            stats[f"files_{split}"] += 1

    # Hand-authored feature fixtures (ACL/lifecycle/summary/filter slices,
    # split="feature"). They seed with extended metadata (lifecycle, source
    # ACL, summary_source, stale) via kbevalseed and are never gold/MNR
    # targets for dev/holdout retrieval-quality cases (validate.py enforces).
    feature_docs = json.loads((out / "feature-docs.json").read_text(encoding="utf-8"))
    for d in feature_docs:
        if d.get("split") != "feature":
            raise SystemExit(f"feature doc {d.get('key')} must declare split=feature")
        if d["key"] in seen_keys:
            raise SystemExit(f"duplicate section key {d['key']}")
        seen_keys.add(d["key"])
        docs.append(d)
        sections.append({"key": d["key"], "path": d["key"], "heading": d["title"],
                         "heading_path": [d["title"]], "title": d["title"], "split": "feature"})
        stats["sections_feature"] += 1
    stats["files_feature"] += len(feature_docs)

    (out / "fixture.json").write_text(
        json.dumps(docs, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    (out / "sections.jsonl").write_text(
        "".join(json.dumps(s, ensure_ascii=False) + "\n" for s in sections), encoding="utf-8"
    )
    summary = {
        "documents": len(docs),
        "files": stats["files_holdout"] + stats["files_dev"] + stats["files_feature"],
        "counts": dict(sorted(stats.items())),
    }
    (out / "stats.json").write_text(
        json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
    )
    print(json.dumps(summary, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
