#!/usr/bin/env python3
"""Regenerate SOURCES.md and SHA256SUMS for the pinned source snapshots.

Reads the pinned refs from fetch.sh (single source of truth), hashes every
fetched file, and rewrites both manifests. Run after fetch.sh.
"""

from __future__ import annotations

import hashlib
import re
from pathlib import Path

HERE = Path(__file__).resolve().parent

SOURCE_INFO = {
    "kubernetes": {
        "upstream": "https://github.com/kubernetes/website",
        "pin_var": "K8S_SHA",
        "license": "CC BY 4.0 (documentation content, see LICENSE); repo code Apache-2.0 (LICENSE.repo)",
    },
    "prometheus": {
        "upstream": "https://github.com/prometheus/docs + https://github.com/prometheus/prometheus",
        "pin_var": ("PROM_DOCS_SHA", "PROM_SHA"),
        "license": "Apache-2.0 (LICENSE)",
    },
    "helm": {
        "upstream": "https://github.com/helm/helm-www",
        "pin_var": "HELM_SHA",
        "license": "Apache-2.0 (LICENSE)",
    },
    "postgresql": {
        "upstream": "https://www.postgresql.org/docs/18/ (HTML, converted to GFM with pandoc)",
        "pin_var": ("PG_VERSION", "PG_COPYRIGHT_TAG"),
        "license": "PostgreSQL License (LICENSE = upstream COPYRIGHT)",
    },
}


def sha256(p: Path) -> str:
    return hashlib.sha256(p.read_bytes()).hexdigest()


def pins() -> dict[str, str]:
    text = (HERE / "fetch.sh").read_text(encoding="utf-8")
    return dict(re.findall(r"^([A-Z0-9_]+(?:_SHA|_TAG|_VERSION))=(\S+)", text, re.M))


def main() -> None:
    pin = pins()
    lines = [
        "# Sources",
        "",
        "Public documentation snapshots for the open-docs v1 corpus.",
        "Reproduce with `./fetch.sh`; verify integrity with `sha256sum -c SHA256SUMS`.",
        "Content files are the only corpus inputs; LICENSE files are provenance, not corpus.",
        "",
    ]
    sums: list[str] = []
    for source in sorted(SOURCE_INFO):
        info = SOURCE_INFO[source]
        pin_var = info["pin_var"]
        pin_val = ", ".join(f"{v}={pin[v]}" for v in (pin_var if isinstance(pin_var, tuple) else (pin_var,)))
        files = sorted(p for p in (HERE / source).iterdir() if p.suffix == ".md")
        lines += [
            f"## {source}/",
            "",
            f"- Upstream: {info['upstream']}",
            f"- Pinned: {pin_val}",
            f"- License: {info['license']}",
            "",
            "| file | bytes | sha256 |",
            "|---|---|---|",
        ]
        for p in files:
            digest = sha256(p)
            lines.append(f"| {p.name} | {p.stat().st_size} | `{digest}` |")
            sums.append(f"{digest}  {source}/{p.name}")
        lines.append("")
    (HERE / "SOURCES.md").write_text("\n".join(lines), encoding="utf-8")
    (HERE / "SHA256SUMS").write_text("\n".join(sums) + "\n", encoding="utf-8")
    print(f"wrote SOURCES.md and SHA256SUMS ({len(sums)} files)")


if __name__ == "__main__":
    main()
