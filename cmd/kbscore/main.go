// Command kbscore dumps per-channel top scores for golden queries so relevance
// thresholds (dense min score, lexical floor) can be calibrated on labeled
// data instead of guessed. See docs/askqu-design.md §8.7.
//
//	KB_DATABASE_URL=... KB_EMBEDDING_MODE=http KB_EMBEDDING_URL=... \
//	go run ./cmd/kbscore -queries eval/queries.luobu.1.0.jsonl \
//	  -manifest eval/luobu-manifest.json -user alice
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"teamkb/internal/domain"
	"teamkb/internal/embedding"
	"teamkb/internal/eval"
	"teamkb/internal/store"
)

func main() {
	var (
		queriesPath  = flag.String("queries", "", "JSONL golden-query file")
		manifestPath = flag.String("manifest", "", "JSON doc-key -> doc-id manifest")
		userID       = flag.String("user", os.Getenv("KB_EVAL_USER"), "principal user id")
	)
	flag.Parse()
	if *queriesPath == "" || *userID == "" {
		fmt.Fprintln(os.Stderr, "usage: kbscore -queries <jsonl> -user <user-id> [-manifest m.json]")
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
		// Parsed only to surface a bad file early; scores don't need id mapping.
		body, err := os.ReadFile(*manifestPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "read manifest:", err)
			os.Exit(1)
		}
		var m struct {
			Docs map[string]string `json:"docs"`
		}
		if err := json.Unmarshal(body, &m); err != nil {
			fmt.Fprintln(os.Stderr, "parse manifest:", err)
			os.Exit(1)
		}
	}

	ctx := context.Background()
	st, err := store.Open(ctx, store.DBURLFromEnv())
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect store:", err)
		os.Exit(1)
	}
	defer st.Close()
	emb, err := embedding.FromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "embedder:", err)
		os.Exit(1)
	}

	p, err := st.ResolvePrincipal(ctx, domain.UserID(*userID))
	if err != nil {
		fmt.Fprintln(os.Stderr, "resolve principal:", err)
		os.Exit(1)
	}
	allowed, err := st.SearchableDocIDs(ctx, p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "authorize:", err)
		os.Exit(1)
	}

	fmt.Println("id\tbucket\tanswerable\tlex_top\tlex_n\tdense_top\tdense_n")
	for _, c := range cases {
		allowedC := allowed
		if c.DocType != "" || c.Domain != "" || c.Audience != "" || c.AppliesTo != "" || c.Tag != "" {
			allowedC, err = st.FilterDocIDs(ctx, allowed, store.SearchFilters{
				DocType: c.DocType, Domain: c.Domain, Audience: c.Audience,
				AppliesTo: c.AppliesTo, Tag: c.Tag,
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, c.ID+": filter:", err)
				continue
			}
		}
		lex, _ := st.SearchLexical(ctx, c.Query, allowedC, 40)
		var dense []store.SearchHit
		if emb != nil {
			if vecs, eerr := emb.Embed(ctx, []string{c.Query}); eerr == nil && len(vecs) == 1 {
				dense, _ = st.SearchDense(ctx, vecs[0], emb.Model(), allowedC, 40)
			}
		}
		lexTop, denseTop := 0.0, 0.0
		if len(lex) > 0 {
			lexTop = lex[0].Score
		}
		if len(dense) > 0 {
			denseTop = dense[0].Score
		}
		answerable := "no"
		if len(c.Gold) > 0 {
			answerable = "yes"
		}
		fmt.Printf("%s\t%s\t%s\t%.4f\t%d\t%.4f\t%d\n",
			c.ID, c.Bucket, answerable, lexTop, len(lex), denseTop, len(dense))
	}
}
