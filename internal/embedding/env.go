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
//	KB_EMBEDDING_MODE=http        our tiny local embedding-server protocol
//	                               (KB_EMBEDDING_URL, KB_EMBEDDING_MODEL,
//	                                KB_EMBEDDING_DIM default 1024)
//	KB_EMBEDDING_MODE=openai      OpenAI-compatible /embeddings endpoint
//	                               (KB_EMBEDDING_URL, KB_EMBEDDING_MODEL,
//	                                KB_EMBEDDING_API_KEY,
//	                                KB_EMBEDDING_SEND_DIMENSIONS=1|0)
//
// http mode is for tools/embed_server.py running locally; openai mode allows
// any external/self-hosted OpenAI-compatible provider. The schema currently
// pins vectors to 1024 dimensions and the configured dimension is validated.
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
	case "openai", "openai_compatible":
		url := strings.TrimSpace(os.Getenv("KB_EMBEDDING_URL"))
		model := strings.TrimSpace(os.Getenv("KB_EMBEDDING_MODEL"))
		if url == "" || model == "" {
			return nil, fmt.Errorf("KB_EMBEDDING_MODE=openai requires KB_EMBEDDING_URL and KB_EMBEDDING_MODEL")
		}
		dim := 1024
		if raw := strings.TrimSpace(os.Getenv("KB_EMBEDDING_DIM")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("invalid KB_EMBEDDING_DIM %q", raw)
			}
			dim = n
		}
		e := NewOpenAIEmbedder(url, os.Getenv("KB_EMBEDDING_API_KEY"), model, dim)
		if raw := strings.TrimSpace(os.Getenv("KB_EMBEDDING_SEND_DIMENSIONS")); raw != "" {
			v, err := strconv.ParseBool(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid KB_EMBEDDING_SEND_DIMENSIONS %q", raw)
			}
			e.SendDimensions = v
		}
		return e, nil
	default:
		return nil, fmt.Errorf("unknown KB_EMBEDDING_MODE %q", mode)
	}
}
