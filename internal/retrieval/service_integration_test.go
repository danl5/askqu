package retrieval

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"teamkb/internal/glean"
	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

func TestGleanFallbackOnlyWhenLocalEmpty(t *testing.T) {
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
	if err := st.Migrate(ctx, "0005_summary_generation.sql"); err != nil {
		t.Fatal(err)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertUser(ctx, "alice", "alice@example.com", "Alice"); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUserToKBGroup(ctx, "alice", "all-employees"); err != nil {
		t.Fatal(err)
	}
	doc, _, err := st.CreateNativeDocument(ctx, store.CreateNativeInput{
		SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
		Title: "Retry policy", Summary: "A local document",
		ContentMarkdown: "# Retry\n\nUse retry_after from the response.",
		Domain:          []string{"compute"}, OwnerType: "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := indexing.NewIndexer(st, nil).IndexDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.PublishNativeDocument(ctx, doc.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	p, err := st.ResolvePrincipal(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	gs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/rest/api/v1/search" || r.Header.Get("X-Glean-ActAs") != "alice@example.com" {
			http.Error(w, "bad", 400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{{
				"title": "Glean fallback hit", "url": "https://glean.example/hit",
				"snippets": []map[string]string{{"text": "external snippet"}},
				"metadata": map[string]string{"datasource": "gdrive", "documentId": "g1"},
			}},
		})
	}))
	defer gs.Close()
	svc := &Service{Store: st, Glean: &glean.Client{BaseURL: gs.URL, Token: "t", GlobalToken: true, HTTP: gs.Client()}}

	local, err := svc.Search(ctx, p, Request{Query: "retry_after", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if local.Count == 0 || local.Fallback == nil || local.Fallback.Triggered {
		t.Fatalf("local hit must not trigger Glean: %+v", local.Fallback)
	}
	if calls.Load() != 0 {
		t.Fatal("Glean must not be called for local hit")
	}
	empty, err := svc.Search(ctx, p, Request{Query: "nonexistentxyzzy", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if empty.Count != 0 {
		t.Fatalf("expected no local hits, got %d", empty.Count)
	}
	if empty.Fallback == nil || !empty.Fallback.Triggered || len(empty.Fallback.Results) != 1 {
		t.Fatalf("Glean fallback not triggered/parsed: %+v", empty.Fallback)
	}
	if empty.Fallback.Results[0].Title != "Glean fallback hit" || calls.Load() != 1 {
		t.Fatalf("unexpected fallback: %+v calls=%d", empty.Fallback.Results, calls.Load())
	}
}
