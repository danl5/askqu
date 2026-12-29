package retrieval

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// DefaultDenseMinScore is the calibrated cosine-similarity floor for a dense
// candidate. BGE-M3's cosine scores for unrelated queries sit well below the
// answers on the fixed eval corpus. Set KB_DENSE_MIN_SCORE=0 to disable the
// floor (or raise/lower it for another embedding model).
const DefaultDenseMinScore = 0.50

// DenseMinScoreFromEnv returns nil when the env var is unset (use the default).
func DenseMinScoreFromEnv() (*float64, error) {
	raw := strings.TrimSpace(os.Getenv("KB_DENSE_MIN_SCORE"))
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 || v > 1 {
		return nil, fmt.Errorf("invalid KB_DENSE_MIN_SCORE %q (want 0..1)", raw)
	}
	return &v, nil
}

// LexicalMinScoreFromEnv returns nil when the env var is unset (no lexical
// floor). The lexical channel has no natural score bound (ts_rank_cd plus a
// strict-match bonus), so a floor must be calibrated per corpus: on the
// luobu_compute_notes golden set, 0.65 drops weak common-word hits (the
// no-answer cases) while every answerable case keeps either a stronger
// lexical hit or its dense channel. Set KB_LEXICAL_MIN_SCORE=0 to disable.
func LexicalMinScoreFromEnv() (*float64, error) {
	raw := strings.TrimSpace(os.Getenv("KB_LEXICAL_MIN_SCORE"))
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 {
		return nil, fmt.Errorf("invalid KB_LEXICAL_MIN_SCORE %q (want >= 0)", raw)
	}
	return &v, nil
}
