package embedding

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// FromEnv selects the embedding provider:
//
//	KB_EMBEDDING_MODE=off|""      no dense channel (lexical-only)
//	KB_EMBEDDING_MODE=hash        dev-only deterministic hashing embedder
//	KB_EMBEDDING_MODE=http        internal local embedding server
//	                               (KB_EMBEDDING_URL, KB_EMBEDDING_MODEL,
//	                                KB_EMBEDDING_DIM default 1024)
//
// The http mode is the production path (for example tools/embed_server.py
// running BAAI/bge-m3 on local infrastructure). It never calls an external
// embedding vendor API.
func FromEnv() (Embedder, error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("KB_EMBEDDING_MODE")))
	switch mode {
	case "", "off":
		return nil, nil
	case "hash":
		return NewHashEmbedder(1024), nil
	case "http":
		url := strings.TrimSpace(os.Getenv("KB_EMBEDDING_URL"))
		if url == "" {
			return nil, fmt.Errorf("KB_EMBEDDING_MODE=http requires KB_EMBEDDING_URL")
		}
		model := strings.TrimSpace(os.Getenv("KB_EMBEDDING_MODEL"))
		if model == "" {
			model = "BAAI/bge-m3"
		}
		dim := 1024
		if raw := strings.TrimSpace(os.Getenv("KB_EMBEDDING_DIM")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("invalid KB_EMBEDDING_DIM %q", raw)
			}
			dim = n
		}
		return NewHTTPEmbedder(url, model, dim), nil
	default:
		return nil, fmt.Errorf("unknown KB_EMBEDDING_MODE %q", mode)
	}
}
