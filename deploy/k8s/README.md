# Kubernetes 部署（MVP，单副本）

这是最小可运行部署清单，不是高可用生产拓扑。API 进程启动时会自动执行数据库
migrations 与 bootstrap；需要 PostgreSQL + pgvector（>=0.8 推荐）可达，并准备
一个 PVC 给 BGE-M3 embedding 模型缓存（首次会下载 BAAI/bge-m3，约 2.3GB）。

双模型拓扑：

```
kb-api (Go，含摘要 worker)
  ├─▶ kb-embedding (BGE-M3, 1024 维, HTTP :8090)
  ├─▶ kb-summary   (llama.cpp + Qwen3.5-4B Q4_K_M, /v1 :8080)
  └─▶ PostgreSQL + pgvector
```

`kb-embedding` 约 3GB 内存；`kb-summary` 约 3–4GiB 常驻。建议节点至少
**16 vCPU / 32GiB RAM / 40GB 以上磁盘**（最小 8 vCPU / 16GiB 只适合小规模）。
两个模型应各自独立容器，不要合并进 API 进程。

## 1. build & push images（替换成你们 registry）

```bash
docker build -t ghcr.io/REPLACE_ME/teamkb:0.1.0 .
docker build -f Dockerfile.embed -t ghcr.io/REPLACE_ME/teamkb-embed:0.1.0 .
docker push ghcr.io/REPLACE_ME/teamkb:0.1.0
docker push ghcr.io/REPLACE_ME/teamkb-embed:0.1.0
```

`summary.yaml` 使用官方的 `ghcr.io/ggml-org/llama.cpp` server 镜像（digest 已固定）并在
initContainer 中从 HuggingFace 下载 `Qwen3.5-4B-Q4_K_M.gguf`（2.74GB，校验
sha256）到 5Gi PVC。如果节点不能访问 GHCR/HuggingFace，请把镜像同步到内部
registry，并修改 `kb-summary-tuning` ConfigMap 的 `QWEN_GGUF_URL` 为内部镜像；
模型文件不变时 sha256 也不需要改。

## 2. secrets（不要 apply secret.example.yaml 到共享环境）

```bash
kubectl create secret generic kb-secrets \
  --from-literal=KB_DATABASE_URL='postgres://...' \
  --from-literal=KB_GITHUB_TOKEN='...'
```

本地 `kb-summary` 是同集群 ClusterIP，不需要 API key。若改接外部摘要 endpoint，
用 `KB_SUMMARY_LLM_API_KEY` 放到同一个 Secret 或独立 Secret，不要写进 ConfigMap。

## 3. 部署

`kb-config` 已把 `KB_SUMMARY_LLM_BASE_URL` 设为 `http://kb-summary:8080/v1`，
`KB_SUMMARY_LLM_MODEL=Qwen3.5-4B-Q4_K_M`，worker 并发 1、超时 300s。因此
`summary.yaml` 应与 `api.yaml` 一起部署（否则摘要 job 会连接失败；只使用检索
时可以去掉这些 `KB_SUMMARY_*` 配置并不 apply summary）。

```bash
kubectl apply -f deploy/k8s/embedding.yaml
kubectl apply -f deploy/k8s/summary.yaml
kubectl rollout status deployment/kb-embedding
kubectl rollout status deployment/kb-summary
kubectl apply -f deploy/k8s/api.yaml
kubectl rollout status deployment/kb-api
```

首次启动 embedding 会下载约 2.3GB；`kb-summary` 的 initContainer 会下载并校验
2.74GB GGUF，随后 llama-server 加载模型。下载阶段 pod 显示 `Init:0/1`，模型
load 完成前 `/health` 返回 503；`startupProbe` 给 300s 加载窗口。`kb-summary`
是 `Recreate`（RWO PVC + 约 3GB 内存），不要改 RollingUpdate。

### 摘要模型调整

`kb-summary-tuning` ConfigMap 的默认值（按 16 vCPU / 32GiB 节点、与 embedding
共享资源调整）：

```text
SUMMARY_CTX_SIZE=8192    SUMMARY_PARALLEL=1
SUMMARY_THREADS=8        SUMMARY_THREADS_BATCH=8
SUMMARY_BATCH_SIZE=1024  SUMMARY_UBATCH_SIZE=256
SUMMARY_CACHE_RAM=256    SUMMARY_CTX_CHECKPOINTS=0
```

`kb-summary` requests `8 CPU / 8Gi`、limits `12 CPU / 16Gi`；`kb-embedding` 调成
requests `4 CPU / 4Gi`、limits `8 CPU / 8Gi`，OMP 4 线程、`--max-batch 32`，给
summary 留出吞吐。若调大 `SUMMARY_THREADS`，不要超过 summary 的 CPU limit，
并确保给 embedding/API 留至少 4 核。

- `parallel` 是 llama-server 的 slot 数；设为 2 时总 `ctx-size` 要相应加倍
  （例如 16384），并把 `kb-config` 的 `KB_SUMMARY_CONCURRENCY` 调到 2。
- 不要设置 262K 上下文；8192–16384 对 2–4k token 摘要输入足够。
- 必须保持非 thinking：server 参数 `--reasoning off`，kb 侧 `KB_SUMMARY_THINKING_OFF=1`。
- 修改 ConfigMap 后需要 `kubectl rollout restart deployment/kb-summary` 才会应用。

### 冒烟

```bash
kubectl port-forward svc/kb-summary 18081:8080 &
curl -fsS http://localhost:18081/health

curl -s http://localhost:18081/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"Qwen3.5-4B-Q4_K_M","messages":[{"role":"user","content":"Reply with OK"}],"max_tokens":16,"temperature":0,"chat_template_kwargs":{"enable_thinking":false}}'
```

管理台 → **摘要** → 选择全部/来源/domain → 开始批量生成摘要；任务进度与取消由
`kb-api` 的 PostgreSQL 队列提供。默认只补 summary 为空的文档。

## 4. 第一个管理员 + 首次个人 Token（raw token 只在输出中出现一次）

```bash
kubectl exec -it deploy/kb-api -- /kbadmin \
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

- 生产环境不要启用 `KB_DEV_AUTH`；用户通过个人访问令牌/未来的 Okta OIDC 访问。
- API 的 `kb-api` Service 目前是 ClusterIP；对外需要公司 Ingress/VPN + TLS 终止。
- MCP `/mcp` 目前是有状态 Streamable HTTP；MVP 用 1 副本。扩展副本前需先配置粘性会话或共享会话存储。
- 摘要 worker 使用 PostgreSQL 队列（`SKIP LOCKED`、租约、重试）；多个 `kb-api` 副本共享 worker 是安全的，但 MCP 仍要求 1 副本。
- embedding 默认用 CPU。如需 100 QPS 级别任意查询吞吐，请换 GPU 节点/镜像并在 args 改 `--device cuda`（或使用 GPU 推理服务），再重新做负载测试。
- 当前未内置 Prometheus exporter；标准输出日志 + `/healthz` 可用。
