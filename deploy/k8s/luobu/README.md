# Luobu 部署（AskQu + TEI/BGE-M3 + Qwen3.5-4B，单副本 MVP）

拓扑：`kb-api`（Go，1 副本）→ `kb-tei`（TEI serving BGE-M3，CPU）+ `kb-summary`
（llama.cpp serving Qwen3.5-4B Q4_K_M，CPU）+ luobu PG（pgvector ≥ 0.8，平台已有）。
完全自包含：BGE-M3 权重烘进 TEI 镜像，Qwen GGUF 烘进 summary 镜像，运行时无任何
跨境/外网依赖、无模型 PVC。摘要为管理员手动触发的异步 job；不自动生成。

建议节点 **16 vCPU / 32GiB RAM / 40GB 以上磁盘**。`kb-summary` requests
`8 CPU / 8Gi`、limits `12 CPU / 16Gi`；`kb-tei` requests `4 CPU / 4Gi`、limits
`8 CPU / 8Gi`。两个 Pod 都是单副本；`kb-summary` 用 `Recreate`（模型加载占约
3GB 内存，不能滚动时双份）。

阈值 `KB_DENSE_MIN_SCORE=0.58 / KB_LEXICAL_MIN_SCORE=0.65` 直接继承本地校准结果
（同一 embedding 模型才成立；换模型必须用 `tools/tune_thresholds.py` 重新校准）。

## 1. 构建并推送镜像

```bash
# AskQu 本体（repo 根目录的 Dockerfile）
docker build -t docker.artifactory.rbx.cn/REPLACE_ME/askqu:0.1.0 .

# TEI + BGE-M3（在有 HF 访问的环境构建；或加 --build-arg HF_ENDPOINT=https://hf-mirror.com）
docker build -f deploy/k8s/luobu/Dockerfile.tei-bge-m3 \
  -t docker.artifactory.rbx.cn/REPLACE_ME/tei-bge-m3:cpu-1.10 deploy/k8s/luobu

# Qwen3.5-4B Q4_K_M + llama.cpp server（有 HF 访问的环境构建；约 2.74GB 下载）
docker build -f deploy/k8s/luobu/Dockerfile.summary \
  -t docker.artifactory.rbx.cn/REPLACE_ME/askqu-qwen3.5-4b:cpu-0.1 .

docker push docker.artifactory.rbx.cn/REPLACE_ME/askqu:0.1.0
docker push docker.artifactory.rbx.cn/REPLACE_ME/tei-bge-m3:cpu-1.10
docker push docker.artifactory.rbx.cn/REPLACE_ME/askqu-qwen3.5-4b:cpu-0.1
```

把 `api.yaml` / `tei.yaml` / `summary.yaml` 里的 `REPLACE_ME` 改成实际 artifactory
路径。构建 summary 镜像时也可用 `--build-arg QWEN_GGUF_URL=<内部镜像>` 或
`--build-arg LLAMA_CPP_IMAGE=<artifactory 中的 llama.cpp 镜像>`；GGUF 默认从
`unsloth/Qwen3.5-4B-GGUF` 下载并校验 sha256。构建阶段需要外网，运行时不需要。

## 2. Secrets

```bash
kubectl create ns askqu
kubectl -n askqu create secret generic kb-secrets \
  --from-literal=KB_DATABASE_URL='postgres://user:pass@<pg-host>:5432/askqu?sslmode=require' \
  --from-literal=KB_GITHUB_TOKEN='<pat>'
```

PG 侧一次性准备：`CREATE EXTENSION IF NOT EXISTS vector;`（需 pgvector ≥ 0.8）。

## 3. 部署

```bash
kubectl apply -f deploy/k8s/luobu/tei.yaml
kubectl apply -f deploy/k8s/luobu/summary.yaml
kubectl -n askqu rollout status deployment/kb-tei   # 首次加载模型约 1 分钟
kubectl -n askqu rollout status deployment/kb-summary
kubectl apply -f deploy/k8s/luobu/api.yaml
kubectl -n askqu rollout status deployment/kb-api
```

`api.yaml` 的 `kb-config` 已设置 `KB_SUMMARY_LLM_BASE_URL=http://kb-summary:8080/v1`、
`KB_SUMMARY_LLM_MODEL=Qwen3.5-4B-Q4_K_M`、`KB_SUMMARY_CONCURRENCY=1`、
`KB_SUMMARY_TIMEOUT=300s`。`summary.yaml` 里的 `kb-summary-tuning` ConfigMap 控制
llama.cpp：`ctx-size=8192`、`parallel=1`、`threads=8`、`threads-batch=8`、
`batch-size=1024`、`ubatch-size=256`、`cache-ram=256MiB`、`ctx-checkpoints=0`、
`--reasoning off`、`--no-webui`。修改 ConfigMap 后需要
`kubectl -n askqu rollout restart deployment/kb-summary`。

若 `parallel=2`，总 `ctx-size` 要相应加倍（如 16384），并把 kb-config 的
`KB_SUMMARY_CONCURRENCY` 调成 2；不要设置 262K 上下文。

自检 embedding 链路（协议与本地 embed_server 不同，必须先验证）：

```bash
kubectl -n askqu port-forward svc/kb-tei 18090:80 &
curl -s http://localhost:18090/v1/embeddings -H 'Content-Type: application/json' \
  -d '{"model":"BAAI/bge-m3","input":["rke2 证书轮换"]}' | python3 -c \
  "import json,sys; d=json.load(sys.stdin); print('dim =', len(d['data'][0]['embedding']))"
# 期望: dim = 1024
```

自检摘要模型与非 thinking：

```bash
kubectl -n askqu port-forward svc/kb-summary 18081:8080 &
curl -fsS http://localhost:18081/health
curl -s http://localhost:18081/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"Qwen3.5-4B-Q4_K_M","messages":[{"role":"user","content":"Reply with OK"}],"max_tokens":16,"temperature":0,"chat_template_kwargs":{"enable_thinking":false}}'
```

管理台 → **摘要** → 选择范围 → 开始批量生成摘要。默认只补空 summary；生成后写
`document_summary_index`，检索的 `channels` 会出现 `summary`。

## 4. Bootstrap（组 → 管理员 → 首次同步）

`KB_GITHUB_REPOS_JSON` 引用了 `compute` 组，需先创建，否则首次同步会失败：

```bash
kubectl -n askqu port-forward svc/kb-api 18080:8080 &

# 管理员 + bootstrap token（raw token 只显示一次）
kubectl -n askqu exec -it deploy/kb-api -- /kbadmin \
  -user admin -email admin@roblox.com -admin -groups compute,all-employees \
  -token-name bootstrap -token-days 30

# compute 组已随 admin 创建；把试点用户加进去
curl -X POST http://localhost:18080/api/admin/groups/compute/members \
  -H "Authorization: Bearer kb_…" -H 'Content-Type: application/json' \
  -d '{"user_id":"<luobu-username>"}'

# 触发首次同步（源已由 KB_GITHUB_REPOS_JSON 声明，无需再注册）
curl -X POST http://localhost:18080/api/admin/sync -H "Authorization: Bearer kb_…"
# 期望约 84 docs / 1099 chunks / 100% embeddings
```

## 5. 冒烟

```bash
curl -X POST http://localhost:18080/api/search -H "Authorization: Bearer kb_…" \
  -H 'Content-Type: application/json' -d '{"query":"rke2 证书轮换","k":10}'
# 有结果且 degraded=false；非 compute 成员应 0 结果
```

## 备注

- 不要设 `KB_DEV_AUTH`；用户走个人访问令牌（Okta OIDC 是后续 G1 工作项）。
- `kb-api` / `kb-tei` / `kb-summary` Service 是 ClusterIP；对外接公司 Ingress/VPN + TLS。
- 摘要 worker 在 `kb-api` 进程内，使用 PostgreSQL queue（`SKIP LOCKED`、租约、重试）。
  `kb-api` 多副本共享队列安全，但 MCP 有状态会话仍要求 1 副本。
- TEI 单副本 CPU 约可支撑试点 QPS；要上量先加副本（无状态，可直接扩）再压测。
- 不使用摘要时可不 apply `summary.yaml`，同时去掉 `api.yaml` 里 `KB_SUMMARY_*`；
  否则摘要 job 会连接失败。不要用本地 Compose 的 8GB 参数直接套生产节点。
- ACL 对账（reader_group 与 GitHub 仓库实际权限同步）是 G2 工作项，目前靠人工维护。
