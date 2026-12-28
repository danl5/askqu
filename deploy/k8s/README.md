# Kubernetes 部署（MVP，单副本）

这是最小可运行部署清单，不是高可用生产拓扑。API 进程启动时会自动执行数据库
migrations 与 bootstrap；需要 PostgreSQL + pgvector（>=0.8 推荐）可达，并准备
一个 PVC 给 embedding 模型缓存（首次会下载 BAAI/bge-m3，约 2.3GB）。

```bash
# 1. build & push images（替换成你们 registry）
docker build -t ghcr.io/REPLACE_ME/teamkb:0.1.0 .
docker build -f Dockerfile.embed -t ghcr.io/REPLACE_ME/teamkb-embed:0.1.0 .
docker push ghcr.io/REPLACE_ME/teamkb:0.1.0
docker push ghcr.io/REPLACE_ME/teamkb-embed:0.1.0

# 2. secrets（不要 apply secret.example.yaml 到共享环境）
kubectl create secret generic kb-secrets \
  --from-literal=KB_DATABASE_URL='postgres://...' \
  --from-literal=KB_GITHUB_TOKEN='...'

# 3. 编辑 api.yaml 中的图片、ConfigMap 中 KB_GITHUB_REPOS_JSON；embedding.yaml 中 image/device
kubectl apply -f deploy/k8s/embedding.yaml
kubectl apply -f deploy/k8s/api.yaml
kubectl rollout status deployment/kb-embedding
kubectl rollout status deployment/kb-api

# 4. 第一个管理员 + 首次个人 Token（raw token 只在输出中出现一次）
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
- embedding 默认用 CPU（资源请求 1 CPU/3Gi 起）。如需 100 QPS 级别任意查询吞吐，
  请换 GPU 节点/镜像并在 args 改 `--device cuda`（或使用 GPU 推理服务），再重新做负载测试。
- 当前未内置 Prometheus exporter；标准输出日志 + `/healthz` 可用。
