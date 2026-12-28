package retrieval

import (
	"context"
	"os"
	"testing"

	"teamkb/internal/domain"
	"teamkb/internal/embedding"
	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

// TestVectorMigrationAndDenseSearch is opt-in integration coverage for the
// pgvector path (migration 0002, HNSW index, dense candidates, two-channel RRF).
// It skips on a PostgreSQL without the vector extension installed.
func TestVectorMigrationAndDenseSearch(t *testing.T) {
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatal(err)
	}
	var available bool
	if err := st.Pool.QueryRow(ctx, `select exists(select 1 from pg_available_extensions where name='vector')`).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if !available {
		t.Skip("pgvector extension is not installed in this PostgreSQL")
	}
	if err := st.Migrate(ctx, ""); err != nil {
		t.Fatalf("full migration with pgvector: %v", err)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	emb := embedding.NewHashEmbedder(1024)
	idx := indexing.NewIndexer(st, emb)
	mk := func(title, body string) store.DocumentRecord {
		d, _, err := st.CreateNativeDocument(ctx, store.CreateNativeInput{
			SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
			Title: title, DocType: "note", ContentMarkdown: body,
			OwnerType: "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := idx.IndexDocument(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		if err := st.PublishNativeDocument(ctx, d.ID, "alice"); err != nil {
			t.Fatal(err)
		}
		return d
	}
	alpha := mk("Alpha", "# Alpha\n\nalpha beta gamma delta")
	omega := mk("Omega", "# Omega\n\nomega sigma theta")
	vecs, err := emb.Embed(ctx, []string{"alpha beta gamma delta"})
	if err != nil {
		t.Fatal(err)
	}
	hits, err := st.SearchDense(ctx, vecs[0], emb.Model(), []string{alpha.ID, omega.ID}, 5)
	if err != nil {
		t.Fatalf("dense search: %v", err)
	}
	if len(hits) == 0 || hits[0].DocID != alpha.ID {
		t.Fatalf("dense search did not rank the matching doc first: %+v", hits)
	}
	p := domain.Principal{ID: "alice", GroupIDs: []domain.GroupID{domain.GroupID(boot.AllEmployeesGroupID)}}
	svc := &Service{Store: st, Embedder: emb}
	res, err := svc.Search(ctx, p, Request{Query: "alpha beta", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if res.Degraded || len(res.Channels) != 2 || res.Channels[1] != "dense" {
		t.Fatalf("expected both lexical and dense channels: %+v", res)
	}
	if len(res.Results) == 0 || res.Results[0].Document.ID != alpha.ID {
		t.Fatalf("hybrid search first result = %+v, want alpha", res.Results)
	}
}
