package search

import (
	"math"
	"testing"
)

func almost(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

func TestRRFCombinesBothChannels(t *testing.T) {
	got := RRF([]RankedList{
		{Name: "lexical", IDs: []string{"a", "b", "c"}},
		{Name: "dense", IDs: []string{"b", "d"}},
	}, 60)
	if len(got) != 4 {
		t.Fatalf("got %d hits, want 4", len(got))
	}
	if got[0].ID != "b" {
		t.Fatalf("first hit = %q, want b (present in both channels)", got[0].ID)
	}
	want := 1.0/62.0 + 1.0/61.0
	if !almost(got[0].Score, want) {
		t.Fatalf("b score = %v, want %v", got[0].Score, want)
	}
	if got[0].Ranks["lexical"] != 2 || got[0].Ranks["dense"] != 1 {
		t.Fatalf("unexpected ranks: %+v", got[0].Ranks)
	}
	// A (only lexical #1) and D (only dense #2) must both be represented.
	ids := map[string]bool{}
	for _, h := range got {
		ids[h.ID] = true
	}
	if !ids["a"] || !ids["d"] || !ids["c"] {
		t.Fatalf("missing ids: %+v", got)
	}
}

func TestRRFWeightsAndDuplicates(t *testing.T) {
	got := RRF([]RankedList{
		{Name: "lexical", IDs: []string{"a", "a", "z"}, Weight: 2},
		{Name: "dense", IDs: []string{"b"}},
	}, 60)
	byID := map[string]FusedHit{}
	for _, h := range got {
		byID[h.ID] = h
	}
	if byID["a"].Score > byID["z"].Score && !almost(byID["a"].Score, 2.0/61.0) {
		t.Fatalf("duplicate a must contribute once at rank 1, got %v", byID["a"].Score)
	}
	if got[0].ID != "a" {
		t.Fatalf("weighted lexical first item should win, got %q", got[0].ID)
	}
	if _, exists := byID["a"].Ranks["lexical"]; !exists || byID["a"].Ranks["lexical"] != 1 {
		t.Fatalf("duplicate must not change first rank, got %+v", byID["a"].Ranks)
	}
}

func TestRRFDeterministicTieBreak(t *testing.T) {
	got := RRF([]RankedList{{Name: "x", IDs: []string{"b", "a"}}}, 60)
	// Same list means different ranks, so only the order assertion is useful.
	if got[0].ID != "b" || got[1].ID != "a" {
		t.Fatalf("rank order lost: %+v", got)
	}
	// Two different lists with equal scores: tie-break by best rank then ID.
	got2 := RRF([]RankedList{
		{Name: "l", IDs: []string{"a"}},
		{Name: "d", IDs: []string{"b"}},
	}, 60)
	if got2[0].ID != "a" {
		t.Fatalf("tie should be deterministic by ID, got %+v", got2)
	}
}

func TestGroupByDocument(t *testing.T) {
	hits := []FusedHit{
		{ID: "c1", Score: .05},
		{ID: "c2", Score: .04},
		{ID: "c3", Score: .03},
	}
	groups := GroupByDocument(hits, map[string]string{"c1": "d1", "c2": "d2", "c3": "d1"}, 1)
	if len(groups) != 2 || groups[0].DocID != "d1" || groups[1].DocID != "d2" {
		t.Fatalf("bad groups: %+v", groups)
	}
	if len(groups[0].ChunkIDs) != 1 || groups[0].ChunkIDs[0] != "c1" {
		t.Fatalf("maxChunksPerDoc not enforced: %+v", groups[0])
	}
}
