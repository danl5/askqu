package retrieval

import "testing"

func TestLexicalFloor(t *testing.T) {
	floor := 0.30
	zero := 0.0
	denseOnly := 999999.0
	cases := []struct {
		name string
		svc  *Service
		want float64
	}{
		{"unset means hybrid, lexical unfloored", &Service{}, 0},
		{"explicit floor wins", &Service{LexicalMinScore: &floor}, floor},
		{"explicit zero is unfloored hybrid", &Service{LexicalMinScore: &zero}, 0},
		{"very high floor is dense-only operation", &Service{LexicalMinScore: &denseOnly}, denseOnly},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.svc.lexicalFloor(); got != tc.want {
				t.Fatalf("lexicalFloor() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFilterByScore(t *testing.T) {
	// ponytail: in-place filter semantics must keep the backing array stable
	// for the caller's remaining use; only the length changes.
	hits := filterByScore(nil, 0.5)
	if len(hits) != 0 {
		t.Fatalf("nil hits should stay empty, got %d", len(hits))
	}
}

func TestRelevanceLabel(t *testing.T) {
	cases := []struct {
		score float64
		want  string
	}{
		{0.80, "high"},
		{RelevanceHighScore, "high"},
		{RelevanceHighScore - 0.001, "medium"},
		{RelevanceMediumScore, "medium"},
		{RelevanceMediumScore - 0.001, "low"},
		{0.0, "low"},
	}
	for _, c := range cases {
		if got := relevanceLabel(c.score); got != c.want {
			t.Errorf("relevanceLabel(%v) = %q, want %q", c.score, got, c.want)
		}
	}
}
