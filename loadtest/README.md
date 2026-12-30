**English** | [中文](README.zh-CN.md)

# Load test — 2026-12-28

Tool: `go run ./cmd/kbload -base <url> -qps 100 -concurrency 20 -duration 10s|15s -dev-user alice`

Environment: Apple arm64, 16 GB RAM, local PostgreSQL 14.18 + pgvector 0.8.6,
`BAAI/bge-m3` on CPU or Apple MPS via `tools/embed_server.py`, API over
localhost. Corpus: 201 native documents, 802 chunks (the normal 1-doc smoke
fixture plus 200 synthetic docs created by `tools/seed_load_docs.py`).
Query rotation: the 8 built-in `kbload` queries. All runs returned HTTP 200 and
zero errors.

| Mode | Target QPS | Achieved QPS | p50 (ms) | p95 (ms) | p99 (ms) | Requests | Report |
|---|---:|---:|---:|---:|---:|---:|---|
| Lexical only (`KB_EMBEDDING_MODE=off`) | 100 | 98.66 | 32.4 | 34.7 | 40.6 | 1480/1480 | [lexical-201docs.json](results/lexical-201docs.json) |
| Hybrid, BGE-M3 CPU, serialized model | 100 | 11.97 | 1620.9 | 1630.5 | 1683.2 | 139/139 | [hybrid-cpu-201docs.json](results/hybrid-cpu-201docs.json) |
| Hybrid, BGE-M3 CPU→MPS, serialized | 100 | 34.31 | 481.7 | 1432.4 | 2028.2 | 359/359 | [hybrid-mps-serial-201docs.json](results/hybrid-mps-serial-201docs.json) |
| Hybrid, BGE-M3 MPS + dynamic request batching | 100 | 53.18 | 300.0 | 843.3 | 1247.2 | 548/548 | [hybrid-mps-batched-201docs.json](results/hybrid-mps-batched-201docs.json) |
| Hybrid, MPS + batching + query-vector cache (cold start) | 100 | 89.79 | 42.1 | 45.7 | 1232.9 | 898/898 | [hybrid-mps-batched-cache-cold-201docs.json](results/hybrid-mps-batched-cache-cold-201docs.json) |
| Hybrid, MPS + batching + query-vector cache (warmed) | 100 | 97.99 | 44.0 | 47.1 | 55.8 | 980/980 | [hybrid-mps-batched-cache-warm-201docs.json](results/hybrid-mps-batched-cache-warm-201docs.json) |

## Conclusion

- **Lexical API path meets 100 QPS / 20 concurrency** at ~99 QPS with p95 35 ms.
- **Cold / arbitrary-query hybrid path does not meet 100 QPS on this single
  machine** with the local BGE-M3 CPU/MPS setup. The bottleneck is query
  embedding — `201 docs` did not stress PostgreSQL. CPU serial embedding gave
  ~12 QPS; adding MPS gave ~34 QPS; dynamic batching raised it to ~53 QPS with
  p95 843 ms.
- A bounded in-process **query-vector cache** (keyed by model+query, never
  caching search results or bypassing ACL) makes a repeated query mix reach
  ~98 QPS at p95 47 ms after warmup. Cold start still shows p99 1.2 s while
  the cache fills. This is a hot-query benefit, not a capacity guarantee for
  arbitrary unseen queries: cold/random queries remain ~53 QPS on this host.
- Do not claim general 100 QPS hybrid until a GPU-backed embedding service is
  provisioned (or embedding workers are horizontally scaled and re-measured),
  or the product explicitly accepts the lower cold-query capacity.
- The `kbload` load generator is closed-loop per worker; dropped ticks when
  the server is busy mean achieved QPS can be below target. A report with
  achieved QPS below target is a capacity finding, not a benchmark success.

`cmd/kbload` writes the same JSON to stdout and to `-json <path>`.
