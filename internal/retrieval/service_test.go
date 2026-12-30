package retrieval

import "testing"

func TestLexicalPlan(t *testing.T) {
	floor := 0.30
	zero := 0.0
	cases := []struct {
		name            string
		svc             *Service
		denseDown       bool
		wantParticipate bool
		wantFloor       float64
	}{
		{"hybrid default, dense healthy", &Service{}, false, true, 0},
		{"hybrid default, dense down", &Service{}, true, true, 0},
		{"default-off suppresses lexical when dense healthy", &Service{LexicalDefaultOff: true}, false, false, 0},
		{"default-off restores unfloored lexical when dense down", &Service{LexicalDefaultOff: true}, true, true, 0},
		{"explicit floor beats default-off, healthy", &Service{LexicalDefaultOff: true, LexicalMinScore: &floor}, false, true, floor},
		{"explicit floor beats default-off, degraded", &Service{LexicalDefaultOff: true, LexicalMinScore: &floor}, true, true, floor},
		{"explicit floor without default-off", &Service{LexicalMinScore: &floor}, false, true, floor},
		{"zero floor means no floor", &Service{LexicalMinScore: &zero}, false, true, 0},
		{"explicit zero cancels default-off (legacy hybrid)", &Service{LexicalDefaultOff: true, LexicalMinScore: &zero}, false, true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			participate, gotFloor := tc.svc.lexicalPlan(tc.denseDown)
			if participate != tc.wantParticipate || gotFloor != tc.wantFloor {
				t.Fatalf("lexicalPlan(denseDown=%v) = (%v, %v), want (%v, %v)",
					tc.denseDown, participate, gotFloor, tc.wantParticipate, tc.wantFloor)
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
