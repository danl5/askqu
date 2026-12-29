#!/usr/bin/env python3
"""Minimal local embedding server for the team knowledge base.

It runs a real multilingual sentence-transformers model on our infrastructure.
No document text leaves this process via any external API.

Install (one-time):
    python3 -m pip install --target .cache/py sentence-transformers
Run:
    PYTHONPATH=.cache/py HF_HOME=.cache/hf TOKENIZERS_PARALLELISM=false \
      python3 tools/embed_server.py --model BAAI/bge-m3 --port 8090

POST /embed:
    {"model":"BAAI/bge-m3","texts":["..."]}
    -> {"model":"BAAI/bge-m3","dimension":1024,"embeddings":[[...],...]}

With --reranker-model BAAI/bge-reranker-v2-m3, also:
POST /rerank:
    {"query":"...","texts":["..."]}
    -> {"scores":[...]}   # higher = more relevant; eval-side ablation only
"""

from __future__ import annotations

import argparse
import json
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Batcher:
    """Coalesce concurrent HTTP requests into larger model.encode batches.

    A single loaded transformer is intentionally owned by one batch thread;
    HTTP threads wait on an Event. The short wait window (default 8 ms) is
    negligible for a single request but allows 20 concurrent agents to share
    one GPU/CPU forward pass.
    """

    def __init__(self, model, max_batch: int = 64, wait_ms: float = 8.0):
        self.model = model
        self.max_batch = max(1, max_batch)
        self.wait = max(0.0, wait_ms / 1000.0)
        self.cond = threading.Condition()
        self.queue = []
        self.thread = threading.Thread(target=self._loop, name="embed-batcher", daemon=True)
        self.thread.start()

    def submit(self, texts: list[str]) -> list[list[float]]:
        if not texts:
            return []
        item = {"texts": texts, "event": threading.Event(), "result": None, "error": None}
        with self.cond:
            self.queue.append(item)
            self.cond.notify()
        item["event"].wait()
        if item["error"] is not None:
            raise item["error"]
        return item["result"]

    def _loop(self):
        while True:
            with self.cond:
                while not self.queue:
                    self.cond.wait()
                items, flat = [], []
                deadline = time.monotonic() + self.wait
                while self.queue:
                    nxt = self.queue[0]
                    if items and len(flat) + len(nxt["texts"]) > self.max_batch:
                        break
                    self.queue.pop(0)
                    items.append(nxt)
                    flat.extend(nxt["texts"])
                    if len(flat) >= self.max_batch:
                        break
                    remaining = deadline - time.monotonic()
                    if remaining <= 0:
                        break
                    self.cond.wait(timeout=remaining)
            try:
                vectors = self.model.encode(
                    flat,
                    normalize_embeddings=True,
                    batch_size=min(32, max(8, len(flat))),
                    show_progress_bar=False,
                ).tolist()
                offset = 0
                for item in items:
                    n = len(item["texts"])
                    item["result"] = vectors[offset : offset + n]
                    offset += n
            except Exception as exc:  # propagate to each waiter
                for item in items:
                    item["error"] = exc
            finally:
                for item in items:
                    item["event"].set()


class App:
    def __init__(self, model_name: str, device: str, max_batch: int = 64, wait_ms: float = 8.0,
                 reranker_model: str | None = None):
        from sentence_transformers import SentenceTransformer

        self.model_name = model_name
        self.device = device
        self.model = SentenceTransformer(model_name, device=device)
        self.dimension = int(self.model.get_sentence_embedding_dimension())
        self.batcher = Batcher(self.model, max_batch=max_batch, wait_ms=wait_ms)
        # Optional cross-encoder for eval-side rerank ablation (kbeval -rerank-url).
        self.reranker = None
        self.reranker_name = reranker_model
        if reranker_model:
            from sentence_transformers import CrossEncoder
            self.reranker = CrossEncoder(reranker_model, device=device)
            self.rerank_lock = threading.Lock()

    def embed(self, texts: list[str]) -> list[list[float]]:
        return self.batcher.submit(texts)

    def rerank(self, query: str, texts: list[str]) -> list[float]:
        if self.reranker is None:
            raise ValueError("server started without --reranker-model")
        # ponytail: single global lock, one cross-encoder forward at a time; fine for
        # sequential eval runs, upgrade path is a Batcher like the embed path.
        with self.rerank_lock:
            scores = self.reranker.predict([(query, t) for t in texts], show_progress_bar=False)
        return [float(s) for s in scores]


def make_handler(app: App):
    class Handler(BaseHTTPRequestHandler):
        server_version = "teamkb-embed/0.1"

        def log_message(self, fmt, *args):
            # Keep stdout clean for the parent process; errors still go to stderr
            # in send_error via the default path.
            return

        def send_json(self, status: int, payload: dict):
            body = json.dumps(payload).encode("utf-8")
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            if self.path == "/health":
                self.send_json(200, {
                    "status": "ok", "model": app.model_name, "dimension": app.dimension,
                    "device": app.device, "reranker": app.reranker_name,
                })
            else:
                self.send_json(404, {"error": "not found"})

        def do_POST(self):
            if self.path == "/rerank":
                self.handle_rerank()
                return
            if self.path != "/embed":
                self.send_json(404, {"error": "not found"})
                return
            try:
                length = int(self.headers.get("Content-Length", "0"))
                if length <= 0 or length > 20 * 1024 * 1024:
                    raise ValueError("invalid request size")
                req = json.loads(self.rfile.read(length))
                requested_model = req.get("model", app.model_name)
                if requested_model != app.model_name:
                    self.send_json(400, {"error": f"model mismatch: server has {app.model_name}"})
                    return
                texts = req.get("texts")
                if not isinstance(texts, list) or not all(isinstance(x, str) for x in texts):
                    raise ValueError("texts must be a list of strings")
                if len(texts) > 512:
                    raise ValueError("too many texts in one request")
                vectors = app.embed(texts)
                self.send_json(200, {
                    "model": app.model_name, "dimension": app.dimension, "embeddings": vectors,
                })
            except Exception as exc:  # local dev server: return concise error
                self.send_json(400, {"error": str(exc)})

        def handle_rerank(self):
            try:
                length = int(self.headers.get("Content-Length", "0"))
                if length <= 0 or length > 20 * 1024 * 1024:
                    raise ValueError("invalid request size")
                req = json.loads(self.rfile.read(length))
                query = req.get("query")
                texts = req.get("texts")
                if not isinstance(query, str) or not query:
                    raise ValueError("query must be a non-empty string")
                if not isinstance(texts, list) or not all(isinstance(x, str) for x in texts):
                    raise ValueError("texts must be a list of strings")
                if len(texts) > 256:
                    raise ValueError("too many texts in one request")
                self.send_json(200, {"scores": app.rerank(query, texts)})
            except Exception as exc:
                self.send_json(400, {"error": str(exc)})

    return Handler


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--host", default="127.0.0.1")
    p.add_argument("--port", type=int, default=8090)
    p.add_argument("--model", default="BAAI/bge-m3")
    p.add_argument("--device", default="cpu", help="cpu, mps (Apple GPU), cuda, ...")
    p.add_argument("--max-batch", type=int, default=64, help="max texts per model forward batch")
    p.add_argument("--batch-wait-ms", type=float, default=8.0, help="small coalescing window")
    p.add_argument("--reranker-model", default=None,
                   help="optional cross-encoder (e.g. BAAI/bge-reranker-v2-m3) enabling POST /rerank")
    args = p.parse_args()

    app = App(args.model, args.device, max_batch=args.max_batch, wait_ms=args.batch_wait_ms,
              reranker_model=args.reranker_model)
    server = ThreadingHTTPServer((args.host, args.port), make_handler(app))
    print(json.dumps({
        "listening": f"http://{args.host}:{args.port}",
        "model": app.model_name, "dimension": app.dimension, "device": app.device,
    }), flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
