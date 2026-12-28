package retrieval

import (
	"context"
	"sync/atomic"
	"testing"
)

type countingEmbedder struct {
	calls atomic.Int32
	dim   int
}

func (c *countingEmbedder) Model() string  { return "test-model" }
func (c *countingEmbedder) Dimension() int { return c.dim }
func (c *countingEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	c.calls.Add(1)
	out := make([][]float32, len(texts))
	for i := range out {
		out[i] = make([]float32, c.dim)
		out[i][0] = 1
	}
	return out, nil
}

func TestQueryEmbeddingCache(t *testing.T) {
	e := &countingEmbedder{dim: 4}
	svc := &Service{Embedder: e}
	if _, err := svc.embedQueryCached(context.Background(), "retry policy"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.embedQueryCached(context.Background(), "retry policy"); err != nil {
		t.Fatal(err)
	}
	if e.calls.Load() != 1 {
		t.Fatalf("same query should call embedder once, got %d", e.calls.Load())
	}
	if _, err := svc.embedQueryCached(context.Background(), "other query"); err != nil {
		t.Fatal(err)
	}
	if e.calls.Load() != 2 {
		t.Fatalf("different query should call embedder again, got %d", e.calls.Load())
	}
}
