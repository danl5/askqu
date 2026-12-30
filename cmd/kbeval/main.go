// Command kbeval runs the golden-query retrieval evaluation against the
// PostgreSQL-backed knowledge base.
//
//	KB_DATABASE_URL=... go run ./cmd/kbeval -queries eval/queries.jsonl -user alice -k 10 -json report.json
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"teamkb/internal/domain"
	"teamkb/internal/embedding"
	"teamkb/internal/eval"
	"teamkb/internal/retrieval"
	"teamkb/internal/store"
)

func main() {
	var (
		queriesPath  = flag.String("queries", "", "JSONL golden-query file")
		manifestPath = flag.String("manifest", "", "JSON document-key -> doc-id manifest from kbevalseed")
		userID       = flag.String("user", os.Getenv("KB_EVAL_USER"), "principal user id used for all queries")
		k            = flag.Int("k", 10, "top-K documents evaluated")
		jsonPath     = flag.String("json", "", "write full JSON report to this path")
		minHit       = flag.Float64("min-hit", 0, "optional minimum hit rate gate (0 disables)")
		minRecall    = flag.Float64("min-recall", 0, "optional minimum mean recall gate (0 disables)")
		minNoAnswer  = flag.Float64("min-no-answer", 0, "optional minimum no-answer correct rate gate (0 disables)")
		failOnLeak   = flag.Bool("fail-on-leak", true, "exit non-zero when must_not_return is violated")
		showMisses   = flag.Bool("show-misses", true, "print missed/no-answer-failed case ids")
		rerankURL    = flag.String("rerank-url", "", "optional cross-encoder rerank endpoint (embed_server /rerank); reorders candidates, keeps ACL/gating")
		rerankFetch  = flag.Int("rerank-fetch", 30, "candidate depth fetched before reranking (truncated back to -k)")
		rerankMin    = flag.Float64("rerank-min-score", -1e9, "abstention gate: drop reranked results below this score (empty = decline to answer)")
	)
	flag.Parse()
	if *queriesPath == "" || *userID == "" {
		fmt.Fprintln(os.Stderr, "usage: kbeval -queries <jsonl> -user <user-id> [-k 10] [-json report.json]")
		os.Exit(2)
	}
	dsn := os.Getenv("KB_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "KB_DATABASE_URL is required")
		os.Exit(2)
	}
	f, err := os.Open(*queriesPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open queries:", err)
		os.Exit(1)
	}
	cases, err := eval.LoadJSONL(f)
	_ = f.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load queries:", err)
		os.Exit(1)
	}
	if *manifestPath != "" {
		body, err := os.ReadFile(*manifestPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "read manifest:", err)
			os.Exit(1)
		}
		var manifest struct {
			Docs map[string]string `json:"docs"`
		}
		if err := json.Unmarshal(body, &manifest); err != nil {
			fmt.Fprintln(os.Stderr, "parse manifest:", err)
			os.Exit(1)
		}
		if err := eval.ResolveDocKeys(cases, manifest.Docs); err != nil {
			fmt.Fprintln(os.Stderr, "resolve doc keys:", err)
			os.Exit(1)
		}
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open database:", err)
		os.Exit(1)
	}
	defer st.Close()
	// -user is the default principal; a case may override it with
	// principal.user (ACL/lifecycle feature matrices run per-case users).
	for i := range cases {
		if cases[i].Principal == nil {
			cases[i].Principal = &eval.PrincipalSpec{User: *userID}
		}
	}
	resolve := func(ctx context.Context, userID string) (domain.Principal, error) {
		return st.ResolvePrincipal(ctx, domain.UserID(userID))
	}
	svc := &retrieval.Service{Store: st}
	emb, err := embedding.FromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "embedding configuration:", err)
		os.Exit(2)
	}
	svc.Embedder = emb
	svc.DenseMinScore, err = retrieval.DenseMinScoreFromEnv()
	if err == nil {
		svc.LexicalMinScore, err = retrieval.LexicalMinScoreFromEnv()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dense score configuration:", err)
		os.Exit(2)
	}
	// Mirror the product default (cmd/kb): dense-only for BGE-M3 unless an
	// explicit KB_LEXICAL_MIN_SCORE takes over (=0 reproduces legacy hybrid).
	if emb != nil && svc.LexicalMinScore == nil &&
		strings.Contains(strings.ToLower(emb.Model()), "bge-m3") {
		svc.LexicalDefaultOff = true
	}
	var searcher eval.Searcher = svc
	if *rerankURL != "" {
		searcher = &rerankSearcher{inner: svc, url: *rerankURL, fetchK: *rerankFetch, minScore: *rerankMin}
	}
	report, err := eval.Run(ctx, searcher, resolve, cases, *k)
	if err != nil {
		fmt.Fprintln(os.Stderr, "evaluate:", err)
		os.Exit(1)
	}
	fmt.Print(report.FormatSummary())
	if *showMisses {
		for _, c := range report.Cases {
			if c.Error != "" || c.Leak || len(c.ChannelsMissing) > 0 || (!c.NoAnswer && !c.Hit) || (c.NoAnswer && !c.NoAnswerCorrect) {
				fmt.Printf("FAIL %-28s bucket=%-10s user=%-12s hit=%t recall=%.2f leak=%t channels_missing=%v err=%q\n",
					c.ID, c.Bucket, c.User, c.Hit, c.Recall, c.Leak, c.ChannelsMissing, c.Error)
			}
		}
	}
	if *jsonPath != "" {
		body, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(*jsonPath, append(body, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "write report:", err)
			os.Exit(1)
		}
	}
	failed := false
	if *failOnLeak && report.Overall.LeakCount > 0 {
		fmt.Fprintln(os.Stderr, "gate failed: forbidden document leak detected (must_not_return)")
		failed = true
	}
	if report.Overall.ChannelMissCount > 0 {
		fmt.Fprintln(os.Stderr, "gate failed: expected retrieval channel missing (expect_channels)")
		failed = true
	}
	if *minHit > 0 && report.Overall.HitRate < *minHit {
		fmt.Fprintf(os.Stderr, "gate failed: hit rate %.3f < %.3f\n", report.Overall.HitRate, *minHit)
		failed = true
	}
	if *minRecall > 0 && report.Overall.MeanRecall < *minRecall {
		fmt.Fprintf(os.Stderr, "gate failed: mean recall %.3f < %.3f\n", report.Overall.MeanRecall, *minRecall)
		failed = true
	}
	if *minNoAnswer > 0 && report.Overall.NoAnswerCorrectRate < *minNoAnswer {
		fmt.Fprintf(os.Stderr, "gate failed: no-answer correct rate %.3f < %.3f\n", report.Overall.NoAnswerCorrectRate, *minNoAnswer)
		failed = true
	}
	if failed {
		os.Exit(1)
	}
}
