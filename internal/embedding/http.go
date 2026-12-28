package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// HTTPEmbedder talks to our internal local embedding server. It is deliberately
// a minimal JSON protocol, not an external vendor API.
//
// Request:  {"model":"...","texts":["..."]}
// Response: {"model":"...","dimension":1024,"embeddings":[[...],...]}
type HTTPEmbedder struct {
	URL        string
	ModelName  string
	Dimensions int
	HTTP       *http.Client
	BatchSize  int
}

func NewHTTPEmbedder(url, model string, dimensions int) *HTTPEmbedder {
	if dimensions <= 0 {
		dimensions = 1024
	}
	return &HTTPEmbedder{
		URL: url, ModelName: model, Dimensions: dimensions,
		HTTP: &http.Client{Timeout: 60 * time.Second}, BatchSize: 24,
	}
}

func (h *HTTPEmbedder) Model() string  { return h.ModelName }
func (h *HTTPEmbedder) Dimension() int { return h.Dimensions }

type httpEmbedRequest struct {
	Model string   `json:"model"`
	Texts []string `json:"texts"`
}

type httpEmbedResponse struct {
	Model      string      `json:"model"`
	Dimension  int         `json:"dimension"`
	Embeddings [][]float32 `json:"embeddings"`
}

func (h *HTTPEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if h.URL == "" {
		return nil, fmt.Errorf("embedding server URL is empty")
	}
	if h.Dimensions <= 0 || h.ModelName == "" {
		return nil, fmt.Errorf("embedding model configuration is incomplete")
	}
	out := make([][]float32, 0, len(texts))
	batch := h.BatchSize
	if batch <= 0 {
		batch = 24
	}
	for start := 0; start < len(texts); start += batch {
		end := start + batch
		if end > len(texts) {
			end = len(texts)
		}
		part, err := h.embedBatch(ctx, texts[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

func (h *HTTPEmbedder) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	payload, err := json.Marshal(httpEmbedRequest{Model: h.ModelName, Texts: texts})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	hc := h.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("local embedding service: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return nil, fmt.Errorf("local embedding service: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed httpEmbedResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("local embedding service: decode: %w", err)
	}
	if parsed.Model != "" && parsed.Model != h.ModelName {
		return nil, fmt.Errorf("local embedding service returned model %q, want %q", parsed.Model, h.ModelName)
	}
	if len(parsed.Embeddings) != len(texts) {
		return nil, fmt.Errorf("local embedding service returned %d vectors for %d texts", len(parsed.Embeddings), len(texts))
	}
	for i, v := range parsed.Embeddings {
		if len(v) != h.Dimensions {
			return nil, fmt.Errorf("local embedding vector %d has dimension %d, want %d", i, len(v), h.Dimensions)
		}
	}
	return parsed.Embeddings, nil
}
