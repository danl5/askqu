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
