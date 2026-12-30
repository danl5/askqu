package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"teamkb/internal/domain"
	"teamkb/internal/retrieval"
)

// rerankSearcher wraps the retrieval service with a cross-encoder rerank
// stage for eval-side ablation: fetch fetchK candidates from the hybrid
// pipeline (floors already applied), score (query, doc text) pairs against
// the rerank endpoint, re-sort, truncate to k. It only reorders what the
// inner searcher returned, so ACL and no-answer gating are unchanged.
type rerankSearcher struct {
	inner  interface {
		Search(context.Context, domain.Principal, retrieval.Request) (retrieval.Response, error)
	}
	url    string
	fetchK int
	// minScore is the abstention gate: reranked results scoring below it are
	// dropped (empty result = the system declines to answer). A very negative
	// value disables the gate (pure reorder).
	minScore float64
	hc       *http.Client
}

type rerankRequest struct {
	Query string   `json:"query"`
	Texts []string `json:"texts"`
}

type rerankResponse struct {
	Scores []float64 `json:"scores"`
}

func (r *rerankSearcher) Search(ctx context.Context, p domain.Principal, req retrieval.Request) (retrieval.Response, error) {
	k := req.Limit
	if r.fetchK > k {
		req.Limit = r.fetchK
	}
	res, err := r.inner.Search(ctx, p, req)
	if err != nil || len(res.Results) == 0 {
		return res, err
	}
	texts := make([]string, len(res.Results))
	for i, rr := range res.Results {
		texts[i] = rerankText(rr)
	}
	body, err := json.Marshal(rerankRequest{Query: req.Query, Texts: texts})
	if err != nil {
		return res, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return res, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	hc := r.hc
	if hc == nil {
		hc = &http.Client{Timeout: 120 * time.Second}
	}
	resp, err := hc.Do(httpReq)
	if err != nil {
		return res, fmt.Errorf("rerank: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return res, fmt.Errorf("rerank: status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var parsed rerankResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return res, fmt.Errorf("rerank: %w", err)
	}
	if len(parsed.Scores) != len(res.Results) {
		return res, fmt.Errorf("rerank: got %d scores for %d results", len(parsed.Scores), len(res.Results))
	}
	idx := make([]int, len(res.Results))
	for i := range idx {
		idx[i] = i
	}
	// Stable sort: ties keep the original RRF order.
	sort.SliceStable(idx, func(a, b int) bool { return parsed.Scores[idx[a]] > parsed.Scores[idx[b]] })
	ranked := make([]retrieval.Result, 0, len(idx))
	for _, i := range idx {
		if parsed.Scores[i] < r.minScore {
			continue // abstention gate: below-threshold evidence is withheld
		}
		rr := res.Results[i]
		rr.RerankScore = parsed.Scores[i]
		ranked = append(ranked, rr)
	}
	if k > 0 && len(ranked) > k {
		ranked = ranked[:k]
	}
	res.Results = ranked
	res.Count = len(ranked)
	return res, nil
}

// rerankText approximates a document by its title plus the top section
// snippets, capped to stay well under the cross-encoder's token limit.
func rerankText(r retrieval.Result) string {
	var b strings.Builder
	b.WriteString(r.Document.Title)
	for _, s := range r.Sections {
		if b.Len() >= 800 {
			break
		}
		if s.Snippet == "" {
			continue
		}
		b.WriteString("\n")
		b.WriteString(s.Snippet)
	}
	return b.String()
}
