package embedding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAIEmbedderContract(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"index": 1, "embedding": []float32{.5, .6}},
				{"index": 0, "embedding": []float32{.1, .2}},
			},
		})
	}))
	defer srv.Close()
	e := NewOpenAIEmbedder(srv.URL+"/v1", "secret", "embed-model", 2)
	out, err := e.Embed(context.Background(), []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/embeddings" || gotAuth != "Bearer secret" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if gotBody["model"] != "embed-model" || gotBody["dimensions"] != float64(2) {
		t.Fatalf("body=%v", gotBody)
	}
	if out[0][0] != .1 || out[1][0] != .5 {
		t.Fatalf("response was not reordered by index: %+v", out)
	}
}

func TestOpenAIEmbedderRejectsDimensionMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"index": 0, "embedding": []float32{1, 2}}},
		})
	}))
	defer srv.Close()
	e := NewOpenAIEmbedder(srv.URL, "", "m", 4)
	if _, err := e.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("dimension mismatch must be rejected")
	}
}
