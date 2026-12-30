package indexing

import (
	"context"
	"os"
	"testing"

	"teamkb/internal/store"
)

func integrationStore(t *testing.T) (*store.Store, context.Context) {
	t.Helper()
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if _, err := st.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "0005_summary_generation.sql"); err != nil {
		t.Fatal(err)
	}
	return st, ctx
}

func summaryIndexRows(t *testing.T, st *store.Store, ctx context.Context, docID string) int {
	t.Helper()
	var n int
	if err := st.Pool.QueryRow(ctx,
		`select count(*) from document_summary_index where doc_id=$1::uuid`, docID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A generated (llm) summary describes one title/content snapshot. Once the
// document moves on, the stale summary must not stay in the L0 index and
// masquerade as current retrieval evidence. Human summaries carry no input
// hash and are always treated as fresh (the author owns their currency).
func TestIndexSummaryDropsStaleGeneratedSummary(t *testing.T) {
	st, ctx := integrationStore(t)
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ix := NewIndexer(st, nil)

	contentV1 := "# Policy\n\nThe old limit is three attempts."
	doc, _, err := st.CreateNativeDocument(ctx, store.CreateNativeInput{
		SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
		Title: "Retry policy", Summary: "Generated summary of the old content.",
		ContentMarkdown: contentV1,
		OwnerType:       "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate SaveGeneratedSummary: llm source + input hash of content v1.
	if _, err := st.Pool.Exec(ctx, `
		update documents set summary_source='llm', summary_model='test-model',
		    summary_input_hash=$2, summary_generated_at=now()
		where id=$1::uuid`, doc.ID, store.SummaryInputHash(doc.Title, contentV1)); err != nil {
		t.Fatal(err)
	}
	if err := ix.IndexDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if n := summaryIndexRows(t, st, ctx, doc.ID); n != 1 {
		t.Fatalf("fresh generated summary must be indexed, got %d rows", n)
	}

	// Edit the body; the summary still describes v1 and is now stale.
	newContent := "# Policy\n\nThe new limit is five attempts."
	if err := st.UpdateDocument(ctx, doc.ID, store.UpdateDocumentInput{
		ContentMarkdown: &newContent, Actor: "alice",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ix.IndexDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if n := summaryIndexRows(t, st, ctx, doc.ID); n != 0 {
		t.Fatalf("stale generated summary must be dropped from the L0 index, got %d rows", n)
	}

	// Control: a human summary (no input hash) survives the same edit.
	humanDoc, _, err := st.CreateNativeDocument(ctx, store.CreateNativeInput{
		SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
		Title: "On-call guide", Summary: "Author-maintained summary.",
		ContentMarkdown: "# On-call\n\nPage the primary.",
		OwnerType:       "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ix.IndexDocument(ctx, humanDoc.ID); err != nil {
		t.Fatal(err)
	}
	humanContent := "# On-call\n\nPage the secondary instead."
	if err := st.UpdateDocument(ctx, humanDoc.ID, store.UpdateDocumentInput{
		ContentMarkdown: &humanContent, Actor: "alice",
	}); err != nil {
		t.Fatal(err)
	}
	if err := ix.IndexDocument(ctx, humanDoc.ID); err != nil {
		t.Fatal(err)
	}
	if n := summaryIndexRows(t, st, ctx, humanDoc.ID); n != 1 {
		t.Fatalf("human summary must stay indexed after a content edit, got %d rows", n)
	}
}
