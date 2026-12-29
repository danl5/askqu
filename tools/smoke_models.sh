#!/usr/bin/env bash
# Smoke test both locally hosted models in Docker Compose:
#   BGE-M3 embedding (/embed) + Qwen3.5-4B llama.cpp (/v1/chat/completions).
# Run from anywhere; first run downloads ~2.74GB Qwen GGUF into a named volume.
set -euo pipefail

cd "$(dirname "$0")/.."
SUMMARY_MODEL="${KB_SUMMARY_LLM_MODEL:-Qwen3.5-4B-Q4_K_M}"

echo "==> Starting postgres / embedding / summary-model-download / summary-model / kb"
docker compose up -d

for i in $(seq 1 300); do
  cid="$(docker compose ps -aq summary-model-download)"
  if [[ -n "$cid" && "$(docker inspect -f '{{.State.Status}}' "$cid")" == "exited" ]]; then
    break
  fi
  sleep 2
done
cid="$(docker compose ps -aq summary-model-download)"
code="$(docker inspect -f '{{.State.ExitCode}}' "$cid")"
if [[ "$code" != "0" ]]; then
  echo "summary model download failed (exit $code):" >&2
  docker compose logs --tail=30 summary-model-download >&2
  exit 1
fi

wait_healthy() {
  local svc="$1"
  local i status cid
  for i in $(seq 1 180); do
    cid="$(docker compose ps -q "$svc")"
    if [[ -n "$cid" ]]; then
      status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$cid")"
      if [[ "$status" == "healthy" ]]; then
        echo "==> $svc healthy"
        return 0
      fi
    fi
    sleep 2
  done
  echo "timed out waiting for $svc" >&2
  docker compose logs --tail=30 "$svc" >&2 || true
  return 1
}
wait_healthy embedding
wait_healthy summary-model

echo "==> Embedding request: BGE-M3"
docker compose exec -T embedding python3 - <<'PY'
import json, math, urllib.request
body = json.dumps({"model": "BAAI/bge-m3", "texts": ["AskQu two-model smoke"]}).encode()
req = urllib.request.Request(
    "http://127.0.0.1:8090/embed", data=body, headers={"Content-Type": "application/json"}
)
with urllib.request.urlopen(req, timeout=120) as resp:
    data = json.load(resp)
vec = data["embeddings"][0]
assert data["dimension"] == 1024 and len(vec) == 1024, data
norm = math.sqrt(sum(v * v for v in vec))
print(f"embedding OK: model={data['model']} dim={data['dimension']} norm={norm:.4f}")
PY

echo "==> Chat request: Qwen3.5-4B (non-thinking)"
payload="$(printf '{"model":"%s","messages":[{"role":"system","content":"You are a concise assistant."},{"role":"user","content":"Reply with the single word OK."}],"max_tokens":16,"temperature":0,"chat_template_kwargs":{"enable_thinking":false}}' "$SUMMARY_MODEL")"
summary_out="$(docker compose exec -T summary-model curl -fsS --max-time 180 \
  http://127.0.0.1:8080/v1/chat/completions -H 'Content-Type: application/json' -d "$payload")"
printf '%s' "$summary_out" | python3 -c '
import json, sys
p = json.load(sys.stdin)
msg = p["choices"][0]["message"]
text = (msg.get("content") or "").strip()
assert text, p
assert not (msg.get("reasoning_content") or "").strip(), "thinking content unexpectedly returned"
print("summary model OK: " + text[:120].replace("\n", " "))
'

kb_addr="$(docker compose port kb 8080 2>/dev/null || true)"
if [[ -n "$kb_addr" ]]; then
  for i in $(seq 1 30); do
    if curl -fsS --max-time 5 "http://$kb_addr/healthz" >/dev/null 2>&1; then
      echo "==> kb healthy at http://$kb_addr"
      break
    fi
    sleep 1
  done
fi

echo "Both local models are serving."
