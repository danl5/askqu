package githubsource

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"testing"

	"teamkb/internal/domain"
	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

func TestSyncRepoIntegration(t *testing.T) {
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
	if err := st.Migrate(ctx, "0006_source_ownership.sql"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}

	fake := &fakeGitHub{sha: "c1", files: map[string]string{
		"README.md":       "# Compute overview\n\nCompute cluster basics.",
		"docs/retry.md":   "# Retry\n\nUse `retry_after` from the API response.",
		"docs/ignore.txt": "not markdown",
	}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	syncer := &Syncer{
		Store: st, Indexer: indexing.NewIndexer(st, nil),
		Client: &Client{BaseURL: srv.URL, HTTP: srv.Client()},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	cfg := RepoConfig{Owner: "acme", Repo: "compute", OwnerGroup: "compute", Domain: "compute"}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	stats, err := syncer.SyncRepo(ctx, cfg)
	if err != nil {
		t.Fatalf("first sync: %v (stats=%+v)", err, stats)
	}
	if stats.Created != 2 || stats.Files != 2 || stats.Deleted != 0 {
		t.Fatalf("first sync stats: %+v", stats)
	}
	// Only Markdown files were imported and they are active/searchable.
	allID, err := st.GroupIDByName(ctx, "all-employees")
	if err != nil {
		t.Fatal(err)
	}
	p := domain.Principal{ID: "alice", GroupIDs: []domain.GroupID{domain.GroupID(allID)}}
	allowed, err := st.SearchableDocIDs(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(allowed) != 2 {
		t.Fatalf("searchable docs = %d, want 2", len(allowed))
	}
	hits, err := st.SearchLexical(ctx, "retry_after", allowed, 10)
	if err != nil || len(hits) == 0 {
		t.Fatalf("lexical search after sync: %v, %+v", err, hits)
	}
	// Same commit is a cursor no-op.
	again, err := syncer.SyncRepo(ctx, cfg)
	if err != nil || !again.Skipped {
		t.Fatalf("same commit should skip: %+v %v", again, err)
	}

	// New commit: update one doc and delete the other.
	fake.mu.Lock()
	fake.sha = "c2"
	fake.files = map[string]string{
		"docs/retry.md": "# Retry\n\nUse exponential backoff with jitter.",
	}
	fake.mu.Unlock()
	stats2, err := syncer.SyncRepo(ctx, cfg)
	if err != nil {
		t.Fatalf("second sync: %v (%+v)", err, stats2)
	}
	if stats2.Updated != 1 || stats2.Deleted != 1 || stats2.Created != 0 {
		t.Fatalf("second sync stats: %+v", stats2)
	}
	allowed, err = st.SearchableDocIDs(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(allowed) != 1 {
		t.Fatalf("after deletion searchable docs = %d, want 1", len(allowed))
	}
	hits, err = st.SearchLexical(ctx, "jitter", allowed, 10)
	if err != nil || len(hits) == 0 {
		t.Fatalf("updated document not searchable by new term: %v %+v", err, hits)
	}
	hits, _ = st.SearchLexical(ctx, "Compute overview", allowed, 10)
	if len(hits) != 0 {
		t.Fatalf("deleted document still searchable: %+v", hits)
	}
}

func TestSyncRepoAllowedUsersACL(t *testing.T) {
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
	if err := st.Migrate(ctx, "0006_source_ownership.sql"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}

	fake := &fakeGitHub{sha: "c1", files: map[string]string{
		"docs/owner-only.md": "# Owner only\n\nPer-user ACL sync fixture.",
	}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	syncer := &Syncer{
		Store: st, Indexer: indexing.NewIndexer(st, nil),
		Client: &Client{BaseURL: srv.URL, HTTP: srv.Client()},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	// A user-managed source: no reader group, explicit allowed_users.
	cfg := RepoConfig{Owner: "acme", Repo: "private", OwnerGroup: "user:alice", AllowedUsers: []string{"alice"}}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	stats, err := syncer.SyncRepo(ctx, cfg)
	if err != nil {
		t.Fatalf("sync: %v (stats=%+v)", err, stats)
	}
	if stats.Created != 1 {
		t.Fatalf("stats: %+v", stats)
	}

	// The ACL snapshot is per-user: not allow_all, alice listed.
	var allowAll bool
	var users []string
	err = st.Pool.QueryRow(ctx, `
		select s.allow_all, s.allowed_users
		from source_acl_snapshots s
		join documents d on d.id = s.doc_id
		join source_connections sc on sc.id = d.source_connection_id
		where sc.display_name = 'acme/private'`).Scan(&allowAll, &users)
	if err != nil {
		t.Fatal(err)
	}
	if allowAll || len(users) != 1 || users[0] != "alice" {
		t.Fatalf("acl snapshot wrong: allow_all=%v users=%v", allowAll, users)
	}

	// alice can search the document; carol (no grant) cannot.
	allID, err := st.GroupIDByName(ctx, "all-employees")
	if err != nil {
		t.Fatal(err)
	}
	alice := domain.Principal{ID: "alice", GroupIDs: []domain.GroupID{domain.GroupID(allID)}}
	carol := domain.Principal{ID: "carol", GroupIDs: []domain.GroupID{domain.GroupID(allID)}}
	allowed, err := st.SearchableDocIDs(ctx, alice)
	if err != nil || len(allowed) != 1 {
		t.Fatalf("alice searchable = %d, want 1 (%v)", len(allowed), err)
	}
	allowed, err = st.SearchableDocIDs(ctx, carol)
	if err != nil || len(allowed) != 0 {
		t.Fatalf("carol searchable = %d, want 0 (%v)", len(allowed), err)
	}

	// The sync execution was recorded in source_sync_runs.
	srcID, err := st.SourceIDByName(ctx, "github", "acme/private")
	if err != nil {
		t.Fatal(err)
	}
	runs, err := st.ListSyncRuns(ctx, srcID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Status != "success" || runs[0].Added != 1 {
		t.Fatalf("sync runs: %+v", runs)
	}
}
