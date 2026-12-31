**English** | [中文](README.zh-CN.md)

# Kubernetes deployment (MVP, single replica)

This is a minimal runnable set of deployment manifests, not a highly available
production topology. The API process automatically runs database migrations
and bootstrap on startup; it needs a reachable PostgreSQL + pgvector (>=0.8
recommended), plus a PVC for the BGE-M3 embedding model cache (the first run
downloads BAAI/bge-m3, about 2.3GB).

Dual-model topology:

```
askqu-api (Go，含摘要 worker)
  ├─▶ askqu-embedding (BGE-M3, 1024 维, HTTP :8090)
  ├─▶ askqu-summary   (llama.cpp + Qwen3.5-4B Q4_K_M, /v1 :8080)
  └─▶ PostgreSQL + pgvector
```

`askqu-embedding` uses about 3GB of memory; `askqu-summary` stays resident at about
3–4GiB. Recommended node size: at least **16 vCPU / 32GiB RAM / 40GB+ disk**
(the minimum 8 vCPU / 16GiB is only suitable for small scale). The two models
should each run in their own container; do not merge them into the API
process.

Images are published by default to the `askqu` namespace on Docker Hub
(`docker.io/askqu/...`). If your Docker Hub username/organization differs,
replace the prefix in the build commands below and in the YAML files alike.

## 1. build & push images

```bash
docker build -t docker.io/askqu/askqu:0.1.0 .
docker build -f Dockerfile.embed -t docker.io/askqu/askqu-embed:0.1.0 .
# 把 Qwen3.5-4B Q4_K_M GGUF 烘进 llama.cpp server 镜像（约 2.74GB 下载）
docker build -f Dockerfile.summary -t docker.io/askqu/askqu-summary:0.1.0 .

docker push docker.io/askqu/askqu:0.1.0
docker push docker.io/askqu/askqu-embed:0.1.0
docker push docker.io/askqu/askqu-summary:0.1.0
```

`Dockerfile.summary` downloads `Qwen3.5-4B-Q4_K_M.gguf` from Hugging Face at
build time and verifies its sha256; at runtime it is read from the image, so
no external network and no model PVC are needed. The build environment may add
`--build-arg QWEN_GGUF_URL=<内部镜像>`.

## 2. Secrets (do not apply secret.example.yaml to shared environments)

```bash
kubectl create secret generic askqu-secrets \
  --from-literal=KB_DATABASE_URL='postgres://...' \
  --from-literal=KB_GITHUB_TOKEN='...'
```

The local `askqu-summary` is a ClusterIP in the same cluster and needs no API
key. If you switch to an external summary endpoint instead, put
`KB_SUMMARY_LLM_API_KEY` in the same Secret or a separate Secret — do not
write it into a ConfigMap.

## 3. Deploy

`askqu-config` already sets `KB_SUMMARY_LLM_BASE_URL` to
`http://askqu-summary:8080/v1` and `KB_SUMMARY_LLM_MODEL=Qwen3.5-4B-Q4_K_M`, with
worker concurrency 1 and timeout 300s. Therefore `summary.yaml` should be
deployed together with `api.yaml` (otherwise summary jobs will fail to
connect; if you only use retrieval, you can drop these `KB_SUMMARY_*`
settings and not apply summary).

```bash
kubectl apply -f deploy/k8s/embedding.yaml
kubectl apply -f deploy/k8s/summary.yaml
kubectl rollout status deployment/askqu-embedding
kubectl rollout status deployment/askqu-summary
kubectl apply -f deploy/k8s/api.yaml
kubectl rollout status deployment/askqu-api
```

On first startup, embedding downloads about 2.3GB of weights; `askqu-summary`
loads about 2.74GB of GGUF at startup. `askqu-summary` uses `Recreate` (model
loading takes about 3GB of memory, avoiding a double allocation during a
rolling update); `/health` returns 503 until the model finishes loading, and
`startupProbe` allows a 300s loading window.

If the nodes cannot reach Docker Hub directly, mirror the three images to your
own registry and replace the `docker.io/askqu/...` references in the YAML. You
can also use the pre-baked TEI embedding + summary variant; see
[baked/README.md](baked/README.md) (no external network dependency at
runtime).

### Summary model tuning

Default values in the `askqu-summary-tuning` ConfigMap (tuned for a 16 vCPU /
32GiB node sharing resources with embedding):

```text
SUMMARY_CTX_SIZE=8192    SUMMARY_PARALLEL=1
SUMMARY_THREADS=8        SUMMARY_THREADS_BATCH=8
SUMMARY_BATCH_SIZE=1024  SUMMARY_UBATCH_SIZE=256
SUMMARY_CACHE_RAM=256    SUMMARY_CTX_CHECKPOINTS=0
```

`askqu-summary` requests `8 CPU / 8Gi` with limits `12 CPU / 16Gi`;
`askqu-embedding` is tuned to requests `4 CPU / 4Gi` and limits `8 CPU / 8Gi`,
with OMP 4 threads and `--max-batch 32`, leaving throughput headroom for
summary. If you raise `SUMMARY_THREADS`, do not exceed the summary CPU limit,
and make sure at least 4 cores remain for embedding/API.

- `parallel` is the number of llama-server slots; when set to 2, the total
  `ctx-size` must be doubled accordingly (e.g. 16384), and
  `KB_SUMMARY_CONCURRENCY` in `askqu-config` must be set to 2.
- Do not set a 262K context; 8192–16384 is enough for 2–4k token summary
  inputs.
- Non-thinking mode must be kept: server flag `--reasoning off`, and
  `KB_SUMMARY_THINKING_OFF=1` on the kb side.
- After changing the ConfigMap, `kubectl rollout restart
  deployment/askqu-summary` is required for it to take effect.

### Smoke test

```bash
kubectl port-forward svc/askqu-summary 18081:8080 &
curl -fsS http://localhost:18081/health

curl -s http://localhost:18081/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"Qwen3.5-4B-Q4_K_M","messages":[{"role":"user","content":"Reply with OK"}],"max_tokens":16,"temperature":0,"chat_template_kwargs":{"enable_thinking":false}}'
```

Admin console → **摘要** → select all / source / domain → start batch summary
generation; task progress and cancellation are provided by the `askqu-api`
PostgreSQL queue. By default, only documents with an empty summary are
backfilled.

## 4. First admin + first personal token (the raw token appears only once in the output)

```bash
kubectl exec -it deploy/askqu-api -- /kbadmin \
  -user admin -email admin@example.com -admin -groups compute,storage \
  -token-name bootstrap -token-days 30

# 5. 后续用户（用管理员 bearer token 调 API）
curl -X POST https://kb.example.com/api/admin/users \
  -H "Authorization: Bearer kb_…" -H 'Content-Type: application/json' \
  -d '{"id":"alice","email":"alice@example.com","groups":["compute"]}'
curl -X POST https://kb.example.com/api/admin/users/alice/tokens \
  -H "Authorization: Bearer kb_…" -H 'Content-Type: application/json' \
  -d '{"name":"agent-laptop","expires_in_days":30}'
```

- Do not enable `KB_DEV_AUTH` in production; users authenticate with personal
  access tokens / future Okta OIDC.
- The API's `askqu-api` Service is currently ClusterIP; external access requires
  the corporate Ingress/VPN + TLS termination.
- MCP `/mcp` is currently stateful Streamable HTTP; the MVP uses 1 replica.
  Configure sticky sessions or a shared session store before scaling out
  replicas.
- The summary worker uses a PostgreSQL queue (`SKIP LOCKED`, leases, retries);
  it is safe for multiple `askqu-api` replicas to share the worker, but MCP still
  requires 1 replica.
- Embedding runs on CPU by default. If you need arbitrary query throughput on
  the order of 100 QPS, switch to GPU nodes/images and change `--device cuda`
  in args (or use a GPU inference service), then re-run load testing.
- No Prometheus exporter is built in yet; stdout logs + `/healthz` are
  available.
