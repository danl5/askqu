#!/usr/bin/env bash
# Fetch pinned public documentation sources for the open-docs eval corpus.
# Re-runnable: overwrites fetched content files. LICENSE files are refetched too.
# After running, regenerate SOURCES.md with: python3 sources_manifest.py
set -euo pipefail
cd "$(dirname "$0")"

# Pinned commits (verified 2026-12-30). Bump deliberately, never float.
K8S_SHA=1269222d2d507cba197ea3873d0ad106123d7fcf
PROM_DOCS_SHA=2397028e2a89442aa38efd02d61b3c7cdff32b96
PROM_SHA=6aea7b8faf8afab2bc49c1466eb2978a8523ca48
HELM_SHA=25911ba879bbdc9f5329a2b185d5aa92127290a3
PG_VERSION=18
PG_COPYRIGHT_TAG=REL_18_1

fetch() { # <repo> <sha> <src-path> <dest-path>
  curl -fsSL "https://raw.githubusercontent.com/$1/$2/$3" -o "$4"
  echo "ok $4"
}

mkdir -p kubernetes prometheus helm postgresql

# --- Kubernetes (kubernetes/website; doc content CC BY 4.0) ---
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/workloads/pods/_index.md kubernetes/pods.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/workloads/controllers/deployment.md kubernetes/deployment.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/workloads/controllers/statefulset.md kubernetes/statefulset.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/workloads/controllers/job.md kubernetes/job.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/workloads/controllers/daemonset.md kubernetes/daemonset.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/services-networking/service.md kubernetes/service.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/services-networking/ingress.md kubernetes/ingress.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/services-networking/dns-pod-service.md kubernetes/dns-pod-service.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/configuration/configmap.md kubernetes/configmap.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/configuration/secret.md kubernetes/secret.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/reference/access-authn-authz/rbac.md kubernetes/rbac.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes.md kubernetes/probes.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/reference/kubectl/quick-reference.md kubernetes/kubectl-quick-reference.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/scheduling-eviction/kube-scheduler.md kubernetes/kube-scheduler.md
fetch kubernetes/website "$K8S_SHA" content/en/docs/concepts/storage/persistent-volumes.md kubernetes/persistent-volumes.md
fetch kubernetes/website "$K8S_SHA" LICENSE kubernetes/LICENSE.repo
curl -fsSL https://creativecommons.org/licenses/by/4.0/legalcode.txt -o kubernetes/LICENSE || true

# --- Prometheus (prometheus/docs + prometheus/prometheus; Apache-2.0) ---
fetch prometheus/docs "$PROM_DOCS_SHA" docs/introduction/overview.md prometheus/overview.md
fetch prometheus/docs "$PROM_DOCS_SHA" docs/concepts/data_model.md prometheus/data-model.md
fetch prometheus/docs "$PROM_DOCS_SHA" docs/concepts/metric_types.md prometheus/metric-types.md
fetch prometheus/docs "$PROM_DOCS_SHA" docs/concepts/jobs_instances.md prometheus/jobs-and-instances.md
fetch prometheus/docs "$PROM_DOCS_SHA" docs/practices/alerting.md prometheus/alerting-practices.md
fetch prometheus/prometheus "$PROM_SHA" docs/querying/basics.md prometheus/querying-basics.md
fetch prometheus/prometheus "$PROM_SHA" docs/querying/functions.md prometheus/querying-functions.md
fetch prometheus/prometheus "$PROM_SHA" docs/querying/operators.md prometheus/querying-operators.md
fetch prometheus/prometheus "$PROM_SHA" docs/configuration/alerting_rules.md prometheus/alerting-rules.md
fetch prometheus/prometheus "$PROM_SHA" docs/configuration/recording_rules.md prometheus/recording-rules.md
fetch prometheus/prometheus "$PROM_SHA" LICENSE prometheus/LICENSE

# --- Helm (helm/helm-www; Apache-2.0) ---
fetch helm/helm-www "$HELM_SHA" docs/intro/introduction.md helm/introduction.md
fetch helm/helm-www "$HELM_SHA" docs/intro/quickstart.md helm/quickstart.md
fetch helm/helm-www "$HELM_SHA" docs/topics/charts_hooks.md helm/charts-hooks.md
fetch helm/helm-www "$HELM_SHA" docs/topics/rbac.md helm/rbac.md
fetch helm/helm-www "$HELM_SHA" docs/chart_template_guide/getting_started.md helm/template-getting-started.md
fetch helm/helm-www "$HELM_SHA" docs/chart_best_practices/conventions.md helm/best-practices-conventions.md
fetch helm/helm-www "$HELM_SHA" LICENSE helm/LICENSE

# --- PostgreSQL (postgresql.org/docs/$PG_VERSION, HTML -> GFM via pandoc; PostgreSQL License) ---
# Extract <div id="docContent">..<div class="navfooter"> first so site chrome stays out.
TMPHTML="$(mktemp -d)"
trap 'rm -rf "$TMPHTML"' EXIT
for page in tutorial-start tutorial-select tutorial-join tutorial-update ddl-constraints indexes config-setting backup; do
  curl -fsSL "https://www.postgresql.org/docs/$PG_VERSION/$page.html" -o "$TMPHTML/$page.html"
  python3 - "$TMPHTML/$page.html" "$TMPHTML/$page.body.html" <<'PYEOF'
import re, sys
html = open(sys.argv[1], encoding="utf-8").read()
m = re.search(r'<div id="docContent">(.*?)<div class="navfooter">', html, re.S)
if not m:
    sys.exit("docContent not found in " + sys.argv[1])
body = re.sub(r'<div class="navheader">.*?</div>', '', m.group(1), flags=re.S)
open(sys.argv[2], "w", encoding="utf-8").write(body)
PYEOF
  pandoc -f html -t gfm-raw_html --wrap=none "$TMPHTML/$page.body.html" \
    | sed -E 's/ \[\\#\]\(#[A-Za-z0-9-]+\)$//' > "postgresql/$page.md"
  echo "ok postgresql/$page.md"
done
fetch postgres/postgres "$PG_COPYRIGHT_TAG" COPYRIGHT postgresql/LICENSE

echo "done. now run: python3 sources_manifest.py"
