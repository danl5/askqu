package embedding

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPEmbedderContract(t *testing.T) {
	var gotTexts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req httpEmbedRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotTexts = req.Texts
		_ = json.NewEncoder(w).Encode(httpEmbedResponse{
			Model: "bge-m3", Dimension: 4,
			Embeddings: [][]float32{{.1, .2, .3, .4}, {.5, .6, .7, .8}},
		})
	}))
	defer srv.Close()
	h := NewHTTPEmbedder(srv.URL, "bge-m3", 4)
	out, err := h.Embed(context.Background(), []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || len(out[0]) != 4 || gotTexts[1] != "b" {
		t.Fatalf("bad response: %+v / texts=%v", out, gotTexts)
	}
}

func TestHTTPEmbedderRejectsDimensionMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(httpEmbedResponse{Model: "m", Embeddings: [][]float32{{1, 2}}})
	}))
	defer srv.Close()
	h := NewHTTPEmbedder(srv.URL, "m", 4)
	if _, err := h.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("dimension mismatch must error")
	}
}
