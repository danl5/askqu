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

// OpenAIEmbedder talks to an OpenAI-compatible /embeddings endpoint. It
// supports any provider that implements the standard request/response shape:
//
//	POST <url> {"model":"...","input":["..."],"dimensions":1024}
//	-> {"data":[{"index":0,"embedding":[...]}, ...]}
//
// A provider only needs to be compatible with this shape; it can be an external
// vendor or an internal gateway. API keys are sent only in the request header.
type OpenAIEmbedder struct {
	URL            string
	APIKey         string
	ModelName      string
	Dimensions     int
	HTTP           *http.Client
	BatchSize      int
	SendDimensions bool
}

func NewOpenAIEmbedder(url, apiKey, model string, dimensions int) *OpenAIEmbedder {
	if dimensions <= 0 {
		dimensions = 1024
	}
	return &OpenAIEmbedder{
		URL: strings.TrimSpace(url), APIKey: apiKey, ModelName: model,
		Dimensions: dimensions, HTTP: &http.Client{Timeout: 60 * time.Second},
		BatchSize: 24, SendDimensions: true,
	}
}

func (o *OpenAIEmbedder) Model() string  { return o.ModelName }
func (o *OpenAIEmbedder) Dimension() int { return o.Dimensions }

type openAIEmbedRequest struct {
	Model      string   `json:"model"`
	Input      []string `json:"input"`
	Dimensions *int     `json:"dimensions,omitempty"`
}

type openAIEmbedResponse struct {
	Model string            `json:"model"`
	Data  []openAIEmbedData `json:"data"`
}

type openAIEmbedData struct {
	Index     int       `json:"index"`
	Embedding []float32 `json:"embedding"`
}

func (o *OpenAIEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if o.URL == "" || o.ModelName == "" || o.Dimensions <= 0 {
		return nil, fmt.Errorf("OpenAI-compatible embedding configuration is incomplete")
	}
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	batch := o.BatchSize
	if batch <= 0 {
		batch = 24
	}
	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += batch {
		end := start + batch
		if end > len(texts) {
			end = len(texts)
		}
		part, err := o.embedBatch(ctx, texts[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

func openAIEmbeddingsURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if strings.HasSuffix(u, "/embeddings") {
		return u
	}
	return u + "/embeddings"
}

func (o *OpenAIEmbedder) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	body := openAIEmbedRequest{Model: o.ModelName, Input: texts}
	if o.SendDimensions {
		d := o.Dimensions
		body.Dimensions = &d
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	endpoint := openAIEmbeddingsURL(o.URL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.APIKey)
	}
	hc := o.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("OpenAI-compatible embedding service: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		return nil, fmt.Errorf("OpenAI-compatible embedding service: status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var parsed openAIEmbedResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("OpenAI-compatible embedding response: %w", err)
	}
	if len(parsed.Data) != len(texts) {
		return nil, fmt.Errorf("OpenAI-compatible embedding service returned %d embeddings for %d inputs", len(parsed.Data), len(texts))
	}
	ordered := make([][]float32, len(texts))
	allZeroIndex := len(parsed.Data) > 1
	for _, d := range parsed.Data {
		if d.Index != 0 {
			allZeroIndex = false
			break
		}
	}
	if allZeroIndex {
		// Some compatible servers omit index and return data in input order.
		for i, d := range parsed.Data {
			if len(d.Embedding) != o.Dimensions {
				return nil, fmt.Errorf("OpenAI-compatible embedding vector has dimension %d, want %d", len(d.Embedding), o.Dimensions)
			}
			ordered[i] = d.Embedding
		}
		return ordered, nil
	}
	seen := map[int]bool{}
	for _, d := range parsed.Data {
		idx := d.Index
		if idx < 0 || idx >= len(texts) || seen[idx] {
			return nil, fmt.Errorf("OpenAI-compatible embedding response has invalid index %d", idx)
		}
		seen[idx] = true
		if len(d.Embedding) != o.Dimensions {
			return nil, fmt.Errorf("OpenAI-compatible embedding vector has dimension %d, want %d", len(d.Embedding), o.Dimensions)
		}
		ordered[idx] = d.Embedding
	}
	return ordered, nil
}
