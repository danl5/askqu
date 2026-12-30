// Package retrieval orchestrates the two-channel search:
//
//	authorize candidates → lexical search + dense search → RRF → document groups
//
// Both channels use the same allowed-document set and the same ACL decision;
// no raw score from one channel is compared with the other channel's score.
package retrieval

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"teamkb/internal/domain"
	"teamkb/internal/embedding"
	"teamkb/internal/glean"
	"teamkb/internal/search"
	"teamkb/internal/store"
)

type Service struct {
	Store           *store.Store
	Embedder        embedding.Embedder // nil means lexical-only (dev fallback)
	Glean           *glean.Client      // nil means external fallback is not configured
	DenseMinScore   *float64           // nil = DefaultDenseMinScore; 0 disables
	LexicalMinScore *float64           // nil/0 = no lexical floor; see LexicalMinScoreFromEnv
	// LexicalDefaultOff suppresses the lexical channels while dense retrieval
	// is healthy (the calibrated BGE-M3 default; see eval/open-docs/v1.1/REPORT.md).
	// When dense is unavailable the unfloored lexical fallback is restored so a
	// degraded deployment still returns results. Ignored when LexicalMinScore
	// is set: an explicit floor always wins.
	LexicalDefaultOff bool

	cacheMu    sync.Mutex
	queryCache map[string][]float32
	cacheOrder []string
}

// lexicalPlan decides whether the lexical channels (chunk + L0 summary)
// participate in fusion, and with which score floor. Any explicit
// LexicalMinScore wins — including 0, which keeps the lexical channel on
// unfloored and cancels LexicalDefaultOff. LexicalDefaultOff suppresses the
// lexical channels only while dense retrieval is healthy; when dense is down
// the unfloored lexical fallback is restored.
func (s *Service) lexicalPlan(denseDown bool) (participate bool, floor float64) {
	if s.LexicalMinScore != nil {
		if *s.LexicalMinScore > 0 {
			return true, *s.LexicalMinScore
		}
		return true, 0
	}
	if s.LexicalDefaultOff && !denseDown {
		return false, 0
	}
	return true, 0
}

func filterByScore(hits []store.SearchHit, floor float64) []store.SearchHit {
	kept := hits[:0]
	for _, h := range hits {
		if h.Score >= floor {
			kept = append(kept, h)
		}
	}
	return kept
}

type Request struct {
	Query      string
	Limit      int
	ForceGlean bool
	DocType    string
	Domain     string
	Audience   string
	AppliesTo  string
	Tag        string
}

type SectionResult struct {
	Anchor      string   `json:"anchor"`
	HeadingPath []string `json:"heading_path"`
	Snippet     string   `json:"snippet"`
	MatchReason string   `json:"match_reason"`
}

type Result struct {
	Document    store.DocumentRecord `json:"document"`
	Sections    []SectionResult      `json:"sections"`
	MatchReason string               `json:"match_reason"`
	// Relevance is a coarse caller-facing hint derived from RelevanceScore:
	// "high" / "medium" / "low". It says how strongly the dense channel
	// associates the document with the query topic. It is NOT an
	// answerability verdict: near-domain confusables (wrong version,
	// nonexistent parameter) can score "high" — verify before citing.
	// Empty when the dense channel had no opinion on this document
	// (degraded mode or lexical-only hit); judge by match_reason then.
	Relevance string `json:"relevance,omitempty"`
	// RelevanceScore is the best dense cosine similarity among the
	// document's chunk and L0-summary hits (0 when no dense hit).
	RelevanceScore float64 `json:"relevance_score,omitempty"`
	RRFScore       float64 `json:"-"`
	// RerankScore is the cross-encoder score, set only when a rerank stage
	// ran (eval/diagnostic today; the product abstention gate will use it).
	RerankScore float64 `json:"rerank_score,omitempty"`
}

// Relevance label thresholds on the dense cosine score. Calibrated on the
// v1.1 dev split (2026-12-30, 110 answerable + 41 no-answer): "low" covers
// 59% of no-answer top-1 scores vs 8% of answerable gold; "high" covers 38%
// of gold vs 7% of no-answer. A hint, not an abstention gate — see
// eval/open-docs/v1.1/RERANK-ABLATION.md for why gating was rejected.
const (
	RelevanceHighScore   = 0.70
	RelevanceMediumScore = 0.60
)

func relevanceLabel(score float64) string {
	switch {
	case score >= RelevanceHighScore:
		return "high"
	case score >= RelevanceMediumScore:
		return "medium"
	default:
		return "low"
	}
}

type Response struct {
	Results  []Result      `json:"results"`
	Count    int           `json:"count"`
	Channels []string      `json:"channels"`
	Degraded bool          `json:"degraded,omitempty"`
	Fallback *FallbackInfo `json:"fallback,omitempty"`
}

// FallbackInfo reports the optional external fallback. Results from a
// provider are never mixed into local results or the local ACL model.
type FallbackInfo struct {
	Provider  string         `json:"provider"`
	Available bool           `json:"available"`
	Triggered bool           `json:"triggered"`
	Reason    string         `json:"reason,omitempty"`
	Results   []glean.Result `json:"results,omitempty"`
	Error     string         `json:"error,omitempty"`
}

func (s *Service) Search(ctx context.Context, p domain.Principal, req Request) (Response, error) {
	var resp Response
	q := strings.TrimSpace(req.Query)
	if q == "" {
		return resp, errors.New("query is required")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 8
	}
	if limit > 50 {
		limit = 50
	}
	allowed, err := s.Store.SearchableDocIDs(ctx, p)
	if err != nil {
		return resp, fmt.Errorf("authorize search candidates: %w", err)
	}
	if req.DocType != "" || req.Domain != "" || req.Audience != "" || req.AppliesTo != "" || req.Tag != "" {
		allowed, err = s.Store.FilterDocIDs(ctx, allowed, store.SearchFilters{
			DocType: req.DocType, Domain: req.Domain, Audience: req.Audience,
			AppliesTo: req.AppliesTo, Tag: req.Tag,
		})
		if err != nil {
			return resp, fmt.Errorf("filter search candidates: %w", err)
		}
	}
	if len(allowed) == 0 {
		resp.Results = []Result{}
		s.attachFallback(ctx, p, q, req, &resp)
		return resp, nil
	}

	// Lexical hits are fetched now but join fusion only after dense health is
	// known: LexicalDefaultOff suppresses them in healthy dense mode, and a
	// dense outage must restore the unfloored lexical fallback.
	lex, err := s.Store.SearchLexical(ctx, q, allowed, 40)
	if err != nil {
		return resp, err
	}
	const summaryIDPrefix = "summary:"
	var sumLex []store.SummaryHit
	if sl, serr := s.Store.SearchSummaryLexical(ctx, q, allowed, 40); serr == nil {
		sumLex = sl
	} else {
		// The summary index is an auxiliary L0 recall channel. A failure there
		// must not make the existing lexical/dense search unusable.
		resp.Degraded = true
	}

	chunkToDoc := make(map[string]string, len(lex))
	hitByChunk := make(map[string]store.SearchHit, len(lex))
	var summaryLists []search.RankedList
	// Best dense score per doc across channels, for the relevance hint.
	denseScoreByDoc := map[string]float64{}

	denseDown := s.Embedder == nil
	var denseIDs []string
	if s.Embedder != nil {
		vec, eerr := s.embedQueryCached(ctx, q)
		if eerr == nil && len(vec) == s.Embedder.Dimension() {
			dense, derr := s.Store.SearchDense(ctx, vec, s.Embedder.Model(), allowed, 40)
			if derr != nil {
				// Dense failures should not make the lexical result unusable.
				resp.Degraded = true
				denseDown = true
			} else {
				threshold := DefaultDenseMinScore
				if s.DenseMinScore != nil {
					threshold = *s.DenseMinScore
				}
				denseIDs = make([]string, 0, len(dense))
				for _, h := range dense {
					if threshold > 0 && h.Score < threshold {
						continue
					}
					chunkToDoc[h.ChunkID] = h.DocID
					hitByChunk[h.ChunkID] = h
					denseIDs = append(denseIDs, h.ChunkID)
					if h.Score > denseScoreByDoc[h.DocID] {
						denseScoreByDoc[h.DocID] = h.Score
					}
				}
			}
			if sumDense, serr := s.Store.SearchSummaryDense(ctx, vec, s.Embedder.Model(), allowed, 40); serr == nil {
				floor := DefaultDenseMinScore
				if s.DenseMinScore != nil {
					floor = *s.DenseMinScore
				}
			ids := make([]string, 0, len(sumDense))
			for _, h := range sumDense {
				if floor > 0 && h.Score < floor {
					continue
				}
				id := summaryIDPrefix + h.DocID
				ids = append(ids, id)
				if h.Score > denseScoreByDoc[h.DocID] {
					denseScoreByDoc[h.DocID] = h.Score
				}
			}
				if len(ids) > 0 {
					summaryLists = append(summaryLists, search.RankedList{Name: "summary_dense", IDs: ids})
				}
			}
		} else if eerr != nil {
			resp.Degraded = true
			denseDown = true
		} else {
			denseDown = true // dimension mismatch: dense unusable, keep the lexical fallback live
		}
	} else {
		resp.Degraded = true // dense disabled: lexical-only result is explicit
	}

	// Lexical channels join fusion only now that dense health is known.
	lists := []search.RankedList{}
	if participate, floor := s.lexicalPlan(denseDown); participate {
		if floor > 0 {
			lex = filterByScore(lex, floor)
			kept := sumLex[:0]
			for _, h := range sumLex {
				if h.Score >= floor {
					kept = append(kept, h)
				}
			}
			sumLex = kept
		}
		resp.Channels = append(resp.Channels, "lexical")
		lexIDs := make([]string, 0, len(lex))
		for _, h := range lex {
			chunkToDoc[h.ChunkID] = h.DocID
			hitByChunk[h.ChunkID] = h
			lexIDs = append(lexIDs, h.ChunkID)
		}
		lists = append(lists, search.RankedList{Name: "lexical", IDs: lexIDs})
		if len(sumLex) > 0 {
			ids := make([]string, 0, len(sumLex))
			for _, h := range sumLex {
				ids = append(ids, summaryIDPrefix+h.DocID)
			}
			// Keep summary_lexical ahead of summary_dense, the historical order.
			summaryLists = append([]search.RankedList{{Name: "summary_lexical", IDs: ids}}, summaryLists...)
		}
	}
	if len(denseIDs) > 0 {
		resp.Channels = append(resp.Channels, "dense")
		lists = append(lists, search.RankedList{Name: "dense", IDs: denseIDs})
	}

	if len(summaryLists) > 0 {
		fusedSummary := search.RRF(summaryLists, 60)
		ids := make([]string, 0, 40)
		for _, h := range fusedSummary {
			if len(ids) >= 40 {
				break
			}
			if !strings.HasPrefix(h.ID, summaryIDPrefix) {
				continue
			}
			chunkToDoc[h.ID] = strings.TrimPrefix(h.ID, summaryIDPrefix)
			ids = append(ids, h.ID)
		}
		if len(ids) > 0 {
			lists = append(lists, search.RankedList{Name: "summary", IDs: ids})
			resp.Channels = append(resp.Channels, "summary")
		}
	}

	fused := search.RRF(lists, 60)
	// Summary synthetic IDs share a document with chunk hits but are not
	// section records; keep a little room for both in the group.
	groupLimit := 2
	if len(summaryLists) > 0 {
		groupLimit = 3
	}
	groups := search.GroupByDocument(fused, chunkToDoc, groupLimit)

	exactTerms := search.ExtractExactTerms(q)
	for _, g := range groups {
		if len(resp.Results) >= limit {
			break
		}
		rec, err := s.Store.GetDocument(ctx, g.DocID)
		if err != nil {
			continue
		}
		// Defense-in-depth: re-evaluate current policy for the returned doc.
		access, src, err := s.Store.GetDocumentAccess(ctx, g.DocID)
		if err != nil {
			continue
		}
		if !domain.EvaluateRead(p, access, src).Allowed {
			continue
		}
		res := Result{Document: rec, RRFScore: g.TopScore}
		if score := denseScoreByDoc[g.DocID]; score > 0 {
			res.RelevanceScore = score
			res.Relevance = relevanceLabel(score)
		}
		var reasons []string
		for _, chunkID := range g.ChunkIDs {
			if strings.HasPrefix(chunkID, summaryIDPrefix) {
				continue
			}
			h := hitByChunk[chunkID]
			f, _ := fusedByID(fused, chunkID)
			_, hasLex := f.Ranks["lexical"]
			_, hasDense := f.Ranks["dense"]
			reason := "semantic"
			if hasLex && hasDense {
				reason = "both"
			} else if hasLex {
				reason = "exact"
			}
			if len(exactTerms) > 0 {
				low := strings.ToLower(h.Snippet)
				for _, t := range exactTerms {
					if strings.Contains(low, t) {
						reason = "both"
						if !hasDense {
							reason = "exact"
						}
						break
					}
				}
			}
			res.Sections = append(res.Sections, SectionResult{
				Anchor: h.Anchor, HeadingPath: h.HeadingPath, Snippet: h.Snippet, MatchReason: reason,
			})
			reasons = append(reasons, reason)
		}
		if len(res.Sections) > 2 {
			res.Sections = res.Sections[:2]
		}
		res.MatchReason = mergeReasons(reasons)
		resp.Results = append(resp.Results, res)
	}
	resp.Count = len(resp.Results)
	if resp.Results == nil {
		resp.Results = []Result{}
	}
	s.attachFallback(ctx, p, q, req, &resp)
	return resp, nil
}

// embedQueryCached avoids paying for the same query embedding on every repeat
// (a common agent pattern). Only the query vector is cached; search results
// are never cached because authorization must be evaluated per principal.
// The cache is bounded and in-process.
func (s *Service) embedQueryCached(ctx context.Context, query string) ([]float32, error) {
	const maxCache = 256
	key := s.Embedder.Model() + "\x00" + query
	s.cacheMu.Lock()
	if vec, ok := s.queryCache[key]; ok {
		s.cacheMu.Unlock()
		return vec, nil
	}
	s.cacheMu.Unlock()
	vecs, err := s.Embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	if len(vecs) != 1 {
		return nil, fmt.Errorf("embedder returned %d vectors for one query", len(vecs))
	}
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.queryCache == nil {
		s.queryCache = make(map[string][]float32)
	}
	if len(s.cacheOrder) >= maxCache {
		old := s.cacheOrder[0]
		s.cacheOrder = s.cacheOrder[1:]
		delete(s.queryCache, old)
	}
	s.queryCache[key] = vecs[0]
	s.cacheOrder = append(s.cacheOrder, key)
	return vecs[0], nil
}

// attachFallback implements the basic Glean fallback: only when the local
// result set is empty, or when the caller explicitly forces an external
// search. A "low relevance" threshold is intentionally not hard-coded here;
// it must be calibrated on the annotated evaluation set before automatic
// low-score fallback is enabled.
func (s *Service) attachFallback(ctx context.Context, p domain.Principal, q string, req Request, resp *Response) {
	if s.Glean == nil {
		return
	}
	fb := &FallbackInfo{Provider: "glean", Available: true}
	if len(resp.Results) > 0 && !req.ForceGlean {
		fb.Reason = "local_results_found"
		resp.Fallback = fb
		return
	}
	fb.Triggered = true
	if len(resp.Results) == 0 {
		fb.Reason = "no_local_results"
	} else {
		fb.Reason = "forced"
	}
	if strings.TrimSpace(p.Email) == "" {
		fb.Error = "user email unavailable"
		resp.Fallback = fb
		return
	}
	results, err := s.Glean.Search(ctx, p.Email, q, 5)
	if err != nil {
		// Never fail the local search because an optional external service is
		// down. Do not echo upstream bodies/credentials to the client.
		fb.Error = "external search unavailable"
		resp.Fallback = fb
		return
	}
	fb.Results = results
	resp.Fallback = fb
}

func fusedByID(fused []search.FusedHit, id string) (search.FusedHit, bool) {
	for _, f := range fused {
		if f.ID == id {
			return f, true
		}
	}
	return search.FusedHit{}, false
}

func mergeReasons(reasons []string) string {
	if len(reasons) == 0 {
		return "semantic"
	}
	hasBoth, hasExact, hasSemantic := false, false, false
	for _, r := range reasons {
		switch r {
		case "both":
			hasBoth = true
		case "exact":
			hasExact = true
		case "semantic":
			hasSemantic = true
		}
	}
	if hasBoth || (hasExact && hasSemantic) {
		return "both"
	}
	if hasExact {
		return "exact"
	}
	return "semantic"
}
