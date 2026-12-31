[English](README.md) | **中文**

# 烘焙镜像部署（AskQu + TEI/BGE-M3 + Qwen3.5-4B，单副本 MVP）

拓扑：`askqu-api`（Go，1 副本）→ `askqu-tei`（TEI serving BGE-M3，CPU）+ `askqu-summary`
（llama.cpp serving Qwen3.5-4B Q4_K_M，CPU）+ PostgreSQL（pgvector ≥ 0.8）。
BGE-M3 权重烘进 TEI 镜像，Qwen GGUF 烘进 summary 镜像，因此运行时不需要下载模型、
不需要模型 PVC；镜像可从 Docker Hub 拉取，也可以先镜像到你的私有 registry。

建议节点 **16 vCPU / 32GiB RAM / 40GB 以上磁盘**。`askqu-summary` requests
`8 CPU / 8Gi`、limits `12 CPU / 16Gi`；`askqu-tei` requests `4 CPU / 4Gi`、limits
`8 CPU / 8Gi`。两个模型 Pod 都是单副本；`askqu-summary` 用 `Recreate`（模型加载占约
3GB 内存，不能滚动时双份）。

## 1. 构建并推送镜像

默认使用 Docker Hub 的 `askqu` 命名空间；如果你的 Docker Hub 用户名/组织不同，
把下面命令和 `deploy/k8s/baked/*.yaml` 里的前缀一起替换掉。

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

构建 summary 镜像时可用 `--build-arg QWEN_GGUF_URL=<模型镜像>` 或
`--build-arg LLAMA_CPP_IMAGE=<llama.cpp 镜像>`；GGUF 默认从
`unsloth/Qwen3.5-4B-GGUF` 下载并校验 sha256。构建阶段需要外网，运行时不需要。

## 2. Secrets

```bash
kubectl create ns askqu
kubectl -n askqu create secret generic askqu-secrets \
  --from-literal=KB_DATABASE_URL='postgres://user:pass@YOUR_PG_HOST:5432/askqu?sslmode=require' \
  --from-literal=KB_GITHUB_TOKEN='<github-pat>'
```

PostgreSQL 侧一次性准备：`CREATE EXTENSION IF NOT EXISTS vector;`（需 pgvector ≥ 0.8）。

## 3. 部署

```bash
kubectl apply -f deploy/k8s/baked/tei.yaml
kubectl apply -f deploy/k8s/baked/summary.yaml
kubectl -n askqu rollout status deployment/askqu-tei   # 首次加载模型约 1 分钟
kubectl -n askqu rollout status deployment/askqu-summary
kubectl apply -f deploy/k8s/baked/api.yaml
kubectl -n askqu rollout status deployment/askqu-api
```

`api.yaml` 的 `askqu-config` 已设置 `KB_SUMMARY_LLM_BASE_URL=http://askqu-summary:8080/v1`、
`KB_SUMMARY_LLM_MODEL=Qwen3.5-4B-Q4_K_M`、`KB_SUMMARY_CONCURRENCY=1`、
`KB_SUMMARY_TIMEOUT=300s`。`summary.yaml` 里的 `askqu-summary-tuning` ConfigMap 控制
llama.cpp：`ctx-size=8192`、`parallel=1`、`threads=8`、`threads-batch=8`、
`batch-size=1024`、`ubatch-size=256`、`cache-ram=256MiB`、`ctx-checkpoints=0`、
`--reasoning off`、`--no-webui`。修改 ConfigMap 后需要
`kubectl -n askqu rollout restart deployment/askqu-summary`。

若改 `parallel=2`，总 `ctx-size` 要相应加倍（如 16384），并把 askqu-config 的
`KB_SUMMARY_CONCURRENCY` 调成 2；不要设置 262K 上下文。

自检 embedding 链路（TEI 的协议与本地 embed_server 不同）：

```bash
kubectl -n askqu port-forward svc/askqu-tei 18090:80 &
curl -s http://localhost:18090/v1/embeddings -H 'Content-Type: application/json' \
  -d '{"model":"BAAI/bge-m3","input":["example query"]}' | python3 -c \
  "import json,sys; d=json.load(sys.stdin); print('dim =', len(d['data'][0]['embedding']))"
# 期望: dim = 1024
```

自检摘要模型与非 thinking：

```bash
kubectl -n askqu port-forward svc/askqu-summary 18081:8080 &
curl -fsS http://localhost:18081/health
curl -s http://localhost:18081/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"Qwen3.5-4B-Q4_K_M","messages":[{"role":"user","content":"Reply with OK"}],"max_tokens":16,"temperature":0,"chat_template_kwargs":{"enable_thinking":false}}'
```

管理台 → **摘要** → 选择范围 → 开始批量生成摘要。默认只补空 summary；生成后写
`document_summary_index`，检索的 `channels` 会出现 `summary`。

## 4. Bootstrap（组 → 管理员 → 首次同步）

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

## 5. 冒烟

```bash
curl -X POST http://localhost:18080/api/search -H "Authorization: Bearer kb_…" \
  -H 'Content-Type: application/json' -d '{"query":"example query","k":10}'
# 有结果且 degraded=false；无权限用户应 0 结果
```

## 备注

- 生产环境不要设 `KB_DEV_AUTH`；用户走个人访问令牌（Okta OIDC 是后续工作项）。
- `askqu-api` / `askqu-tei` / `askqu-summary` Service 是 ClusterIP；对外接公司 Ingress/VPN + TLS。
- 摘要 worker 在 `askqu-api` 进程内，使用 PostgreSQL queue（`SKIP LOCKED`、租约、重试）。
  `askqu-api` 多副本共享队列安全，但 MCP 有状态会话仍要求 1 副本。
- TEI 单副本 CPU 约可支撑试点 QPS；要上量先加副本（无状态，可直接扩）再压测。
- 不使用摘要时可不 apply `summary.yaml`，同时去掉 `api.yaml` 里 `KB_SUMMARY_*`；
  否则摘要 job 会连接失败。不要用本地 Compose 的 8GB 参数直接套生产节点。
- `KB_DENSE_MIN_SCORE` / `KB_LEXICAL_MIN_SCORE` 需按你的语料重新校准；示例里不设值。
  ACL 对账（reader_group 与仓库实际权限同步）目前靠人工维护。
