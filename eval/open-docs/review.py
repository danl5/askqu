#!/usr/bin/env python3
"""Second-annotator deterministic checks for the open-docs v0.1 query set.

Runs the mechanical half of the annotation hard rules in
docs/eval-dataset-v1-plan.md §5 against the frozen fixture:

  - gold / must_not_return keys resolve in the frozen fixture
  - no duplicate queries; query does not copy a gold section title verbatim
  - negative buckets carry a written rationale; ACL/lifecycle carry must_not_return
  - filter-case metadata matches the gold sections' fixture metadata
  - exact-bucket backtick identifiers appear in the gold section content
  - multi/ambiguous bucket shape (distinct multi-doc gold, explicit sets)

Findings are printed as REVIEW-FINDING lines. Exit 0 always: this is a review
aid, not a gate — flagged cases go to human adjudication, frozen v0.1 files
are never edited here.
"""
import json
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent


def norm(s):
    return re.sub(r'\s+', ' ', s.strip().lower())


def main():
    fixture = {d['key']: d for d in json.load(open(HERE / 'fixture.json'))}
    cases = [json.loads(l) for l in open(HERE / 'queries.jsonl')]
    findings = []

    def flag(cid, rule, msg):
        findings.append((cid, rule, msg))

    seen_queries = {}
    for c in cases:
        cid = c['id']
        bucket = c['bucket']
        gold = c.get('gold', [])
        mnr = c.get('must_not_return_keys', [])

        # 1. key resolution
        for g in gold:
            if g['doc_key'] not in fixture:
                flag(cid, 'gold-resolves', f"gold key missing from fixture: {g['doc_key']}")
        for k in mnr:
            if k not in fixture:
                flag(cid, 'mnr-resolves', f"must_not_return key missing: {k}")

        # 2. duplicates
        nq = norm(c['query'])
        if nq in seen_queries:
            flag(cid, 'no-dup', f"duplicate of {seen_queries[nq]}")
        seen_queries[nq] = cid

        # 3. query must not copy gold title/heading verbatim
        for g in gold:
            doc = fixture.get(g['doc_key'])
            if not doc:
                continue
            heading = g['doc_key'].split('#', 1)[1]
            if norm(heading) in nq or (doc.get('title') and norm(doc['title']) in nq and len(norm(doc['title'])) > 6):
                flag(cid, 'query-not-title', f"query contains gold heading/title verbatim: {heading!r}")

        # 4. bucket-shape rules
        if bucket in ('no_answer', 'permission', 'lifecycle'):
            if not c.get('notes'):
                flag(cid, 'negative-has-notes', 'negative case without written rationale')
        if bucket in ('permission', 'lifecycle') and not mnr:
            flag(cid, 'acl-has-mnr', f"{bucket} case without must_not_return_keys")
        if bucket == 'no_answer' and gold:
            flag(cid, 'noanswer-no-gold', 'no_answer case lists gold')
        if bucket == 'multi':
            paths = {g['doc_key'].split('#', 1)[0] for g in gold}
            if len(paths) < 2:
                flag(cid, 'multi-shape', f"multi bucket but gold spans {len(paths)} file(s)")
        if bucket == 'ambiguous' and len(gold) < 2 and not c.get('notes'):
            flag(cid, 'ambiguous-shape', 'ambiguous case with single gold and no note')

        # 5. filter metadata consistency
        for field, meta_key in (('doc_type', 'doc_type'), ('domain', 'domain'), ('tag', 'tags')):
            want = c.get(field)
            if not want:
                continue
            for g in gold:
                doc = fixture.get(g['doc_key'])
                if not doc:
                    continue
                have = doc.get(meta_key) or []
                have = [have] if isinstance(have, str) else have
                if want not in have:
                    flag(cid, 'filter-meta', f"filter {field}={want!r} not in gold {g['doc_key']} metadata {have}")

        # 6. exact-bucket identifiers present in gold content
        if bucket == 'exact':
            idents = re.findall(r'`([^`]+)`', c['query'])
            for g in gold:
                doc = fixture.get(g['doc_key'])
                if not doc:
                    continue
                content = doc.get('content_markdown', '')
                for ident in idents:
                    if ident not in content:
                        flag(cid, 'exact-evidence', f"identifier {ident!r} not found in {g['doc_key']} content")

        # 7. gold content substantive
        for g in gold:
            doc = fixture.get(g['doc_key'])
            if doc and len(doc.get('content_markdown', '')) < 40:
                flag(cid, 'gold-substantive', f"gold section very short ({len(doc.get('content_markdown',''))} chars): {g['doc_key']}")

    print(f"cases={len(cases)} sections={len(fixture)} findings={len(findings)}")
    for cid, rule, msg in findings:
        print(f"REVIEW-FINDING {cid} [{rule}] {msg}")
    return 0


if __name__ == '__main__':
    sys.exit(main())
