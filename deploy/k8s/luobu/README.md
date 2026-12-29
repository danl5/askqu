# Luobu 部署（AskQu + TEI/BGE-M3，单副本 MVP）

拓扑：`kb-api`（Go，1 副本）→ `kb-tei`（TEI serving BGE-M3，CPU，1 副本）+ luobu PG（pgvector ≥ 0.8，平台已有）。
完全自包含：模型权重烘进 TEI 镜像，运行时无任何跨境/外网依赖。无 chat 模型，LLM 打标/摘要功能保持关闭。

阈值 `KB_DENSE_MIN_SCORE=0.58 / KB_LEXICAL_MIN_SCORE=0.65` 直接继承本地校准结果
（同一 embedding 模型才成立；换模型必须用 `tools/tune_thresholds.py` 重新校准）。

## 1. 构建并推送镜像

```bash
# AskQu 本体（repo 根目录的 Dockerfile）
docker build -t docker.artifactory.rbx.cn/REPLACE_ME/askqu:0.1.0 .

# TEI + BGE-M3（在有 HF 访问的环境构建；或加 --build-arg HF_ENDPOINT=https://hf-mirror.com）
docker build -f deploy/k8s/luobu/Dockerfile.tei-bge-m3 \
  -t docker.artifactory.rbx.cn/REPLACE_ME/tei-bge-m3:cpu-1.10 deploy/k8s/luobu

docker push docker.artifactory.rbx.cn/REPLACE_ME/askqu:0.1.0
docker push docker.artifactory.rbx.cn/REPLACE_ME/tei-bge-m3:cpu-1.10
```

把 `api.yaml` / `tei.yaml` 里的 `REPLACE_ME` 改成实际 artifactory 路径。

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
kubectl apply -f deploy/k8s/luobu/api.yaml
kubectl -n askqu rollout status deployment/kb-tei   # 首次加载模型约 1 分钟
kubectl -n askqu rollout status deployment/kb-api
```

自检 embedding 链路（协议与本地 embed_server 不同，必须先验证）：

```bash
kubectl -n askqu port-forward svc/kb-tei 18090:80 &
curl -s http://localhost:18090/v1/embeddings -H 'Content-Type: application/json' \
  -d '{"model":"BAAI/bge-m3","input":["rke2 证书轮换"]}' | python3 -c \
  "import json,sys; d=json.load(sys.stdin); print('dim =', len(d['data'][0]['embedding']))"
# 期望: dim = 1024
```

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
- `kb-api` Service 是 ClusterIP；对外接公司 Ingress/VPN + TLS。
- TEI 单副本 CPU 约可支撑试点 QPS；要上量先加副本（无状态，可直接扩）再压测。
- ACL 对账（reader_group 与 GitHub 仓库实际权限同步）是 G2 工作项，目前靠人工维护。
