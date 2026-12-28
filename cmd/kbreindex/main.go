// Command kbreindex rebuilds chunks and embeddings for documents.
//
// Run it after changing the embedding provider/model (and stopping writes or
// accepting that in-flight requests may briefly see the old/new mix):
//
//	KB_DATABASE_URL=... KB_EMBEDDING_MODE=openai ... go run ./cmd/kbreindex
//	KB_DATABASE_URL=... KB_EMBEDDING_MODE=http ...   go run ./cmd/kbreindex -doc <id>
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"teamkb/internal/embedding"
	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

func main() {
	docID := flag.String("doc", "", "only reindex this document id (default: all)")
	lexicalOnly := flag.Bool("lexical-only", false, "intentionally rebuild without embeddings (removes old vectors)")
	flag.Parse()
	dsn := os.Getenv("KB_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "KB_DATABASE_URL is required")
		os.Exit(2)
	}
	emb, err := embedding.FromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "embedding configuration:", err)
		os.Exit(2)
	}
	if emb == nil && !*lexicalOnly {
		fmt.Fprintln(os.Stderr, "no embedding provider configured; set KB_EMBEDDING_MODE or pass -lexical-only")
		os.Exit(2)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open database:", err)
		os.Exit(1)
	}
	defer st.Close()

	var ids []string
	if *docID != "" {
		ids = []string{*docID}
	} else {
		rows, err := st.Pool.Query(ctx, `
			select id::text from documents
			where status <> 'source_deleted'
			order by id`)
		if err != nil {
			fmt.Fprintln(os.Stderr, "list documents:", err)
			os.Exit(1)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				fmt.Fprintln(os.Stderr, "scan document:", err)
				os.Exit(1)
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			fmt.Fprintln(os.Stderr, "list documents:", err)
			os.Exit(1)
		}
	}
	idx := indexing.NewIndexer(st, emb)
	start := time.Now()
	failed := 0
	for i, id := range ids {
		if err := idx.IndexDocument(ctx, id); err != nil {
			failed++
			fmt.Fprintf(os.Stderr, "FAIL %s: %v\n", id, err)
			continue
		}
		fmt.Printf("[%d/%d] reindexed %s\n", i+1, len(ids), id)
	}
	fmt.Printf("done: %d documents, %d failed, %.1fs\n", len(ids)-failed, failed, time.Since(start).Seconds())
	if failed > 0 {
		os.Exit(1)
	}
}
