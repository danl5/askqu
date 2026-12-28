package embedding

import (
	"context"
	"math"
	"testing"
)

func dot(a, b []float32) float64 {
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func TestHashEmbedderDeterministicAndNormalised(t *testing.T) {
	h := NewHashEmbedder(1024)
	out, err := h.Embed(context.Background(), []string{"retry after rate limit", "retry after rate limit", "unrelated zebra"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 || len(out[0]) != 1024 {
		t.Fatalf("bad embedding shape: %d x %d", len(out), len(out[0]))
	}
	if math.Abs(dot(out[0], out[0])-1) > 1e-5 {
		t.Fatalf("not normalised: %v", dot(out[0], out[0]))
	}
	for i := range out[0] {
		if out[0][i] != out[1][i] {
			t.Fatal("embedding must be deterministic")
		}
	}
	// This is only a lexical smoke test for the dev embedder; it is not a
	// semantic quality assertion.
	if dot(out[0], out[2]) >= dot(out[0], out[0]) {
		t.Fatal("unrelated text should not outscore identical text")
	}
}
