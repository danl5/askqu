// Package embedding defines the provider boundary shared by indexing and the
// query path. The default production setup uses self-hosted BGE-M3, but the
// same Embedder interface also supports an OpenAI-compatible external
// /embeddings API (KB_EMBEDDING_MODE=openai) or a compatible gateway. Provider
// choice is deployment-level; index and query must use the same model.
package embedding

import (
	"context"
	"hash/fnv"
	"math"
	"regexp"
	"strings"
	"unicode"
)

// Embedder is the interface shared by the indexing pipeline and query path.
// Model() must return the same identifier used when storing embeddings.
type Embedder interface {
	Model() string
	Dimension() int
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// HashEmbedder is a deterministic, local, feature-hashing embedding for
// development and tests only. It provides lexical similarity, not semantic
// understanding. Production must use a real multilingual local model
// (for example BGE-M3) behind the same interface.
type HashEmbedder struct {
	dim  int
	name string
}

func NewHashEmbedder(dim int) *HashEmbedder {
	if dim <= 0 {
		dim = 1024
	}
	return &HashEmbedder{dim: dim, name: "dev-hash-1024"}
}

func (h *HashEmbedder) Model() string  { return h.name }
func (h *HashEmbedder) Dimension() int { return h.dim }

var wordRe = regexp.MustCompile(`[A-Za-z0-9_]+|[\p{Han}]`)

func (h *HashEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float32, h.dim)
		for _, w := range wordRe.FindAllString(strings.ToLower(text), -1) {
			if !hasContent(w) {
				continue
			}
			hasher := fnv.New32a()
			_, _ = hasher.Write([]byte(w))
			sum := hasher.Sum32()
			idx := int(sum % uint32(h.dim))
			if sum&1 == 0 {
				v[idx] += 1
			} else {
				v[idx] -= 1
			}
		}
		var norm float64
		for _, f := range v {
			norm += float64(f) * float64(f)
		}
		if norm > 0 {
			inv := float32(1 / math.Sqrt(norm))
			for j := range v {
				v[j] *= inv
			}
		}
		out[i] = v
	}
	return out, nil
}

func hasContent(w string) bool {
	for _, r := range w {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}
