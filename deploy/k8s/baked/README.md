**English** | [中文](README.zh-CN.md)

# Baked-image deployment (AskQu + TEI/BGE-M3 + Qwen3.5-4B, single-replica MVP)

Topology: `askqu-api` (Go, 1 replica) → `askqu-tei` (TEI serving BGE-M3, CPU) +
`askqu-summary` (llama.cpp serving Qwen3.5-4B Q4_K_M, CPU) + PostgreSQL
(pgvector ≥ 0.8). The BGE-M3 weights are baked into the TEI image and the
Qwen GGUF is baked into the summary image, so no model download and no model
PVC are needed at runtime; the images can be pulled from Docker Hub, or
mirrored to your private registry first.

Recommended node: **16 vCPU / 32GiB RAM / 40GB+ disk**. `askqu-summary` requests
`8 CPU / 8Gi` with limits `12 CPU / 16Gi`; `askqu-tei` requests `4 CPU / 4Gi`
with limits `8 CPU / 8Gi`. Both model Pods are single-replica; `askqu-summary`
uses `Recreate` (model loading takes about 3GB of memory, so a rolling update
cannot run two copies at once).

## 1. Build and push images

The `askqu` namespace on Docker Hub is used by default; if your Docker Hub
username/organization differs, replace the prefix in the commands below and in
`deploy/k8s/baked/*.yaml` alike.

```bash
# AskQu 本体（repo 根目录的 Dockerfile）
docker build -t docker.io/askqu/askqu:0.1.0 .

# TEI + BGE-M3（在有 HF 访问的环境构建；或加 --build-arg HF_ENDPOINT=https://hf-mirror.com）
docker build -f deploy/k8s/baked/Dockerfile.tei-bge-m3 \
  -t docker.io/askqu/askqu-tei-bge-m3:cpu-1.10 deploy/k8s/baked

# Qwen3.5-4B Q4_K_M + llama.cpp server（有 HF 访问的环境构建；约 2.74GB 下载）
docker build -f Dockerfile.summary -t docker.io/askqu/askqu-summary:0.1.0 .

docker push docker.io/askqu/askqu:0.1.0
docker push docker.io/askqu/askqu-tei-bge-m3:cpu-1.10
docker push docker.io/askqu/askqu-summary:0.1.0
```

When building the summary image you may use `--build-arg
QWEN_GGUF_URL=<模型镜像>` or `--build-arg LLAMA_CPP_IMAGE=<llama.cpp 镜像>`;
the GGUF is downloaded from `unsloth/Qwen3.5-4B-GGUF` by default and its
sha256 is verified. The build stage needs external network access; runtime
does not.

## 2. Secrets

```bash
kubectl create ns askqu
kubectl -n askqu create secret generic askqu-secrets \
  --from-literal=KB_DATABASE_URL='postgres://user:pass@YOUR_PG_HOST:5432/askqu?sslmode=require' \
  --from-literal=KB_GITHUB_TOKEN='<github-pat>'
```

One-time preparation on the PostgreSQL side: `CREATE EXTENSION IF NOT EXISTS
vector;` (requires pgvector ≥ 0.8).

## 3. Deploy

```bash
kubectl apply -f deploy/k8s/baked/tei.yaml
kubectl apply -f deploy/k8s/baked/summary.yaml
kubectl -n askqu rollout status deployment/askqu-tei   # 首次加载模型约 1 分钟
kubectl -n askqu rollout status deployment/askqu-summary
kubectl apply -f deploy/k8s/baked/api.yaml
kubectl -n askqu rollout status deployment/askqu-api
```

The `askqu-config` in `api.yaml` already sets
`KB_SUMMARY_LLM_BASE_URL=http://askqu-summary:8080/v1`,
`KB_SUMMARY_LLM_MODEL=Qwen3.5-4B-Q4_K_M`, `KB_SUMMARY_CONCURRENCY=1`, and
`KB_SUMMARY_TIMEOUT=300s`. The `askqu-summary-tuning` ConfigMap in `summary.yaml`
controls llama.cpp: `ctx-size=8192`, `parallel=1`, `threads=8`,
`threads-batch=8`, `batch-size=1024`, `ubatch-size=256`, `cache-ram=256MiB`,
`ctx-checkpoints=0`, `--reasoning off`, `--no-webui`. After changing the
ConfigMap, `kubectl -n askqu rollout restart deployment/askqu-summary` is
required.

If you change to `parallel=2`, the total `ctx-size` must be doubled
accordingly (e.g. 16384), and `KB_SUMMARY_CONCURRENCY` in askqu-config must be
set to 2; do not set a 262K context.

Self-check the embedding path (TEI's protocol differs from the local
embed_server):

```bash
kubectl -n askqu port-forward svc/askqu-tei 18090:80 &
curl -s http://localhost:18090/v1/embeddings -H 'Content-Type: application/json' \
  -d '{"model":"BAAI/bge-m3","input":["example query"]}' | python3 -c \
  "import json,sys; d=json.load(sys.stdin); print('dim =', len(d['data'][0]['embedding']))"
# 期望: dim = 1024
```

Self-check the summary model and non-thinking mode:

```bash
kubectl -n askqu port-forward svc/askqu-summary 18081:8080 &
curl -fsS http://localhost:18081/health
curl -s http://localhost:18081/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"Qwen3.5-4B-Q4_K_M","messages":[{"role":"user","content":"Reply with OK"}],"max_tokens":16,"temperature":0,"chat_template_kwargs":{"enable_thinking":false}}'
```

Admin console → **摘要** → select a scope → start batch summary generation.
By default only empty summaries are backfilled; after generation it writes
`document_summary_index`, and `summary` will appear in the retrieval
`channels`.

## 4. Bootstrap (groups → admin → first sync)

```bash
kubectl -n askqu port-forward svc/askqu-api 18080:8080 &

# 管理员 + bootstrap token（raw token 只显示一次）
kubectl -n askqu exec -it deploy/askqu-api -- /kbadmin \
  -user admin -email admin@example.com -admin -groups compute,all-employees \
  -token-name bootstrap -token-days 30

# 创建你的第一个 KBGroup，或把用户加入已有组
curl -X POST http://localhost:18080/api/admin/groups \
  -H "Authorization: Bearer kb_…" -H 'Content-Type: application/json' \
  -d '{"name":"compute","description":"Optional group"}'

# 触发首次同步（来源配置可写在 askqu-config 的 KB_GITHUB_REPOS_JSON）
curl -X POST http://localhost:18080/api/admin/sync -H "Authorization: Bearer kb_…"
```

## 5. Smoke test

```bash
curl -X POST http://localhost:18080/api/search -H "Authorization: Bearer kb_…" \
  -H 'Content-Type: application/json' -d '{"query":"example query","k":10}'
# 有结果且 degraded=false；无权限用户应 0 结果
```

## Notes

- Do not set `KB_DEV_AUTH` in production; users authenticate with personal
  access tokens (Okta OIDC is a later work item).
- The `askqu-api` / `askqu-tei` / `askqu-summary` Services are ClusterIP; external
  access goes through the corporate Ingress/VPN + TLS.
- The summary worker runs inside the `askqu-api` process and uses a PostgreSQL
  queue (`SKIP LOCKED`, leases, retries). It is safe for multiple `askqu-api`
  replicas to share the queue, but MCP stateful sessions still require 1
  replica.
- A single TEI replica on CPU can roughly sustain pilot-level QPS; to scale
  up, add replicas first (it is stateless and can be scaled directly), then
  load-test.
- If summaries are not used, you can skip applying `summary.yaml` and remove
  the `KB_SUMMARY_*` settings from `api.yaml`; otherwise summary jobs will
  fail to connect. Do not copy the local Compose 8GB parameters directly onto
  production nodes.
- `KB_DENSE_MIN_SCORE` / `KB_LEXICAL_MIN_SCORE` need to be recalibrated for
  your corpus; the examples leave them unset. ACL reconciliation (syncing
  reader_group with the repository's actual permissions) is currently
  maintained manually.
