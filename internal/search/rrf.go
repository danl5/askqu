// Package search contains deterministic retrieval building blocks that do not
// depend on a database, an embedding provider, or a model.
package search

import (
	"fmt"
	"sort"
	"strings"
)

// RankedList is one retrieval channel's ordered candidates (best first).
// Weight == 0 means the default weight 1.
type RankedList struct {
	Name   string
	IDs    []string
	Weight float64
}

// FusedHit is a single item after reciprocal-rank fusion.
type FusedHit struct {
	ID    string
	Score float64
	Ranks map[string]int // channel name -> 1-based rank
}

// RRF fuses full-text and dense candidate lists using reciprocal rank fusion:
//
//	score(d) = sum_i weight_i / (k + rank_i(d))
//
// Scores from the two channels are never compared directly; only within-list
// ranks contribute. k must be > 0 (60 unless tuned by evaluation).
//
// Duplicate IDs inside one list are ignored after their first (best) rank.
func RRF(lists []RankedList, k int) []FusedHit {
	if k <= 0 {
		k = 60
	}
	type acc struct {
		id    string
		score float64
		ranks map[string]int
		best  int
	}
	byID := make(map[string]*acc)
	for _, list := range lists {
		if list.Name == "" {
			list.Name = fmt.Sprintf("list_%d", len(byID))
		}
		w := list.Weight
		if w == 0 {
			w = 1
		}
		seen := make(map[string]struct{}, len(list.IDs))
		for i, id := range list.IDs {
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			rank := i + 1
			a, ok := byID[id]
			if !ok {
				a = &acc{id: id, ranks: make(map[string]int), best: rank}
				byID[id] = a
			}
			a.score += w / float64(k+rank)
			// A channel appears once in a normal call. Keeping the first
			// (best) rank if a caller passes duplicates is deterministic.
			if _, exists := a.ranks[list.Name]; !exists {
				a.ranks[list.Name] = rank
			}
			if rank < a.best {
				a.best = rank
			}
		}
	}
	out := make([]FusedHit, 0, len(byID))
	for _, a := range byID {
		out = append(out, FusedHit{ID: a.id, Score: a.score, Ranks: a.ranks})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		// Deterministic tie-break: best rank in any channel, then ID.
		bi, bj := minRank(out[i].Ranks), minRank(out[j].Ranks)
		if bi != bj {
			return bi < bj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func minRank(ranks map[string]int) int {
	best := int(^uint(0) >> 1)
	for _, r := range ranks {
		if r < best {
			best = r
		}
	}
	return best
}

// DocGroup is the document-level view of possibly multiple chunk hits.
type DocGroup struct {
	DocID    string
	TopScore float64
	ChunkIDs []string
}

// GroupByDocument collapses chunk-level fused hits into document-level
// results. It expects hits in descending score order. The first hit for a
// document determines its top score; chunk order follows the original list.
// maxChunksPerDoc limits how many sections a single document can contribute.
func GroupByDocument(hits []FusedHit, docIDByChunk map[string]string, maxChunksPerDoc int) []DocGroup {
	if maxChunksPerDoc <= 0 {
		maxChunksPerDoc = 2
	}
	index := make(map[string]int)
	out := make([]DocGroup, 0)
	for _, h := range hits {
		// Never parse a document ID out of a chunk ID: real doc IDs can
		// contain ':' and '/' (e.g. a GitHub identity). Callers pass the
		// explicit chunk -> document mapping.
		docID, ok := docIDByChunk[h.ID]
		if !ok || docID == "" {
			docID = h.ID
		}
		i, ok := index[docID]
		if !ok {
			i = len(out)
			index[docID] = i
			out = append(out, DocGroup{DocID: docID, TopScore: h.Score})
		}
		if len(out[i].ChunkIDs) < maxChunksPerDoc {
			out[i].ChunkIDs = append(out[i].ChunkIDs, h.ID)
		}
	}
	return out
}

// ChunkDocMap helper for callers that encode a chunk key with a delimiter
// known to be absent from their docs. Prefer building the map explicitly.
func ChunkDocMap(docs map[string][]string) map[string]string {
	out := make(map[string]string)
	for docID, chunkIDs := range docs {
		for _, id := range chunkIDs {
			out[id] = docID
		}
	}
	return out
}

// DocIDFromChunkKey is a convenience for the canonical chunk key format
// "<docID>#<anchor>" where docID is a generated UUID (hex + hyphens) and
// therefore cannot contain the delimiter.
func DocIDFromChunkKey(key string) string {
	if i := strings.LastIndexByte(key, '#'); i > 0 {
		return key[:i]
	}
	return key
}
