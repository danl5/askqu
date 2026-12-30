[English](README.md) | **中文**

# 负载测试 — 2026-12-28

工具：`go run ./cmd/kbload -base <url> -qps 100 -concurrency 20 -duration 10s|15s -dev-user alice`

环境：Apple arm64，16 GB RAM，本地 PostgreSQL 14.18 + pgvector 0.8.6，
`BAAI/bge-m3` 跑在 CPU 或 Apple MPS 上（经 `tools/embed_server.py`），API 走
localhost。语料：201 篇原生文档，802 个 chunks（常规的 1 篇文档 smoke
fixture 加上 `tools/seed_load_docs.py` 创建的 200 篇合成文档）。
查询轮换：`kbload` 内置的 8 条查询。所有运行均返回 HTTP 200，零错误。

| 模式 | 目标 QPS | 实际 QPS | p50 (ms) | p95 (ms) | p99 (ms) | 请求数 | 报告 |
|---|---:|---:|---:|---:|---:|---:|---|
| 仅词法（`KB_EMBEDDING_MODE=off`） | 100 | 98.66 | 32.4 | 34.7 | 40.6 | 1480/1480 | [lexical-201docs.json](results/lexical-201docs.json) |
| Hybrid，BGE-M3 CPU，串行模型 | 100 | 11.97 | 1620.9 | 1630.5 | 1683.2 | 139/139 | [hybrid-cpu-201docs.json](results/hybrid-cpu-201docs.json) |
| Hybrid，BGE-M3 CPU→MPS，串行 | 100 | 34.31 | 481.7 | 1432.4 | 2028.2 | 359/359 | [hybrid-mps-serial-201docs.json](results/hybrid-mps-serial-201docs.json) |
| Hybrid，BGE-M3 MPS + 动态请求批处理 | 100 | 53.18 | 300.0 | 843.3 | 1247.2 | 548/548 | [hybrid-mps-batched-201docs.json](results/hybrid-mps-batched-201docs.json) |
| Hybrid，MPS + 批处理 + query-vector 缓存（冷启动） | 100 | 89.79 | 42.1 | 45.7 | 1232.9 | 898/898 | [hybrid-mps-batched-cache-cold-201docs.json](results/hybrid-mps-batched-cache-cold-201docs.json) |
| Hybrid，MPS + 批处理 + query-vector 缓存（已预热） | 100 | 97.99 | 44.0 | 47.1 | 55.8 | 980/980 | [hybrid-mps-batched-cache-warm-201docs.json](results/hybrid-mps-batched-cache-warm-201docs.json) |

## 结论

- **词法 API 路径达到 100 QPS / 20 并发**：约 99 QPS，p95 35 ms。
- **冷 / 任意查询的 hybrid 路径在这台单机上达不到 100 QPS**（本地 BGE-M3
  CPU/MPS 配置下）。瓶颈在 query embedding——`201 docs` 并没有压满
  PostgreSQL。CPU 串行 embedding 约 12 QPS；加上 MPS 约 34 QPS；动态批处理
  提升到约 53 QPS，p95 843 ms。
- 有界的进程内 **query-vector 缓存**（以 model+query 为 key，绝不缓存搜索
  结果、绝不绕过 ACL）使重复查询混合在预热后达到约 98 QPS、p95 47 ms。
  缓存填充期间冷启动仍有 p99 1.2 s。这是热点查询收益，而不是对任意未见
  查询的容量保证：本机上冷/随机查询仍约 53 QPS。
- 在配备 GPU 支撑的 embedding 服务（或水平扩展 embedding worker 并重新
  测量）之前，或产品明确接受较低的冷查询容量之前，不要宣称通用的
  100 QPS hybrid。
- `kbload` 负载生成器是 per-worker 闭环的；服务器繁忙时丢弃的 tick 意味着
  实际 QPS 可能低于目标。实际 QPS 低于目标的报告是容量结论，而不是基准
  测试成功。

`cmd/kbload` 将同一份 JSON 同时写到 stdout 和 `-json <path>`。
