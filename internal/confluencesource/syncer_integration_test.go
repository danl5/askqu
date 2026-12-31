package confluencesource

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sync"
	"testing"
	"time"

	"teamkb/internal/domain"
	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

type fakePage struct {
	id       string
	title    string
	storage  string
	version  int
	modified time.Time
	labels   []string
}

type fakeConfluence struct {
	mu    sync.Mutex
	pages map[string]*fakePage
}

func (f *fakeConfluence) handler(t *testing.T) http.Handler {
	sinceRe := regexp.MustCompile(`lastmodified > "([^"]+)"`)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/rest/api/content":
			// ID listing for the deletion sweep.
			ids := make([]map[string]string, 0)
			for _, p := range f.pages {
				ids = append(ids, map[string]string{"id": p.id})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": ids, "start": 0, "limit": 500, "size": len(ids),
			})
		case r.URL.Path == "/rest/api/content/search":
			var since time.Time
			if m := sinceRe.FindStringSubmatch(r.URL.Query().Get("cql")); len(m) == 2 {
				if t0, err := time.Parse("2006/01/02 15:04", m[1]); err == nil {
					since = t0
				}
			}
			results := make([]map[string]any, 0)
			for _, p := range f.pages {
				if !since.IsZero() && !p.modified.After(since) {
					continue
				}
				labels := make([]map[string]string, 0)
				for _, l := range p.labels {
					labels = append(labels, map[string]string{"name": l})
				}
				results = append(results, map[string]any{
					"id":    p.id,
					"title": p.title,
					"version": map[string]any{
						"number": p.version,
						"when":   p.modified.UTC().Format(time.RFC3339),
					},
					"body":     map[string]any{"storage": map[string]string{"value": p.storage}},
					"metadata": map[string]any{"labels": map[string]any{"results": labels}},
					"_links":   map[string]string{"webui": "/spaces/ENG/pages/" + p.id},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": results, "start": 0, "limit": 100, "size": len(results),
			})
		default:
			http.NotFound(w, r)
		}
	})
}

func confluenceIntegrationStore(t *testing.T) (*store.Store, context.Context) {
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
	if err := st.Migrate(ctx, "0007_push_source.sql"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	return st, ctx
}

func TestSyncSpaceIntegration(t *testing.T) {
	st, ctx := confluenceIntegrationStore(t)

	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	fake := &fakeConfluence{pages: map[string]*fakePage{
		"101": {id: "101", title: "Deploy runbook", version: 3, modified: t0,
			storage: `<h1>Deploy</h1><p>Roll back with <code>kubectl rollout undo</code>.</p>`,
			labels:  []string{"ops"}},
		"102": {id: "102", title: "On-call FAQ", version: 1, modified: t0,
			storage: `<p>Escalate to the <strong>primary</strong> on-call.</p>`},
	}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()

	syncer := &Syncer{
		Store: st, Indexer: indexing.NewIndexer(st, nil),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	cfg := SpaceConfig{
		BaseURL: srv.URL, SpaceKey: "ENG", OwnerGroup: "eng",
		AllowedUsers: []string{"alice"}, DefaultTags: []string{"wiki"},
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	client := &Client{BaseURL: srv.URL, HTTP: srv.Client()}

	stats, err := syncer.SyncSpaceWith(ctx, cfg, client)
	if err != nil {
		t.Fatalf("first sync: %v (stats=%+v)", err, stats)
	}
	if stats.Created != 2 || stats.Pages != 2 || stats.Deleted != 0 {
		t.Fatalf("first sync stats: %+v", stats)
	}

	// Documents are active with merged tags and per-user ACL.
	var docCount int
	if err := st.Pool.QueryRow(ctx, `
		select count(*) from documents d
		join source_connections sc on sc.id = d.source_connection_id
		where sc.kind='confluence' and d.status='active'`).Scan(&docCount); err != nil {
		t.Fatal(err)
	}
	if docCount != 2 {
		t.Fatalf("active confluence docs = %d, want 2", docCount)
	}
	var tags []string
	if err := st.Pool.QueryRow(ctx, `
		select coalesce(array_agg(t.name order by t.name), '{}')
		from document_tags dt join tags t on t.id = dt.tag_id
		join documents d on d.id = dt.doc_id
		where d.external_id='101'`).Scan(&tags); err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 || tags[0] != "ops" || tags[1] != "wiki" {
		t.Fatalf("merged tags wrong: %v", tags)
	}

	allID, err := st.GroupIDByName(ctx, "all-employees")
	if err != nil {
		t.Fatal(err)
	}
	alice := domain.Principal{ID: "alice", GroupIDs: []domain.GroupID{domain.GroupID(allID)}}
	carol := domain.Principal{ID: "carol", GroupIDs: []domain.GroupID{domain.GroupID(allID)}}
	allowed, err := st.SearchableDocIDs(ctx, alice)
	if err != nil || len(allowed) != 2 {
		t.Fatalf("alice searchable = %d, want 2 (%v)", len(allowed), err)
	}
	allowed, err = st.SearchableDocIDs(ctx, carol)
	if err != nil || len(allowed) != 0 {
		t.Fatalf("carol searchable = %d, want 0 (%v)", len(allowed), err)
	}

	// Incremental no-op: cursor set, nothing modified since.
	stats, err = syncer.SyncSpaceWith(ctx, cfg, client)
	if err != nil {
		t.Fatalf("second sync: %v (stats=%+v)", err, stats)
	}
	if stats.Created != 0 || stats.Updated != 0 || stats.Deleted != 0 || stats.Pages != 0 {
		t.Fatalf("incremental no-op stats: %+v", stats)
	}

	// One page changes, the other disappears from the space.
	fake.mu.Lock()
	fake.pages["101"].storage = `<h1>Deploy</h1><p>Roll back with <code>helm rollback</code> instead.</p>`
	fake.pages["101"].version = 4
	fake.pages["101"].modified = t0.Add(2 * time.Hour)
	delete(fake.pages, "102")
	fake.mu.Unlock()

	stats, err = syncer.SyncSpaceWith(ctx, cfg, client)
	if err != nil {
		t.Fatalf("third sync: %v (stats=%+v)", err, stats)
	}
	if stats.Updated != 1 || stats.Deleted != 1 || stats.Created != 0 {
		t.Fatalf("third sync stats: %+v", stats)
	}
	var status string
	if err := st.Pool.QueryRow(ctx, `select status from documents where external_id='102'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "source_deleted" {
		t.Fatalf("deleted page status = %q", status)
	}
	allowed, err = st.SearchableDocIDs(ctx, alice)
	if err != nil || len(allowed) != 1 {
		t.Fatalf("alice searchable after deletion = %d, want 1 (%v)", len(allowed), err)
	}

	// Sync runs were recorded (3 runs, all success).
	srcID, err := st.SourceIDByName(ctx, "confluence", DisplayName(srv.URL, "ENG"))
	if err != nil {
		t.Fatal(err)
	}
	runs, err := st.ListSyncRuns(ctx, srcID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 {
		t.Fatalf("sync runs = %d, want 3", len(runs))
	}
	for _, r := range runs {
		if r.Status != "success" {
			t.Fatalf("run status = %q", r.Status)
		}
	}
	if runs[0].Updated != 1 || runs[0].Deleted != 1 {
		t.Fatalf("latest run counters wrong: %+v", runs[0])
	}
}

func TestSyncSpaceDocQuota(t *testing.T) {
	st, ctx := confluenceIntegrationStore(t)

	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	fake := &fakeConfluence{pages: map[string]*fakePage{
		"201": {id: "201", title: "Page one", version: 1, modified: t0, storage: `<p>one</p>`},
		"202": {id: "202", title: "Page two", version: 1, modified: t0, storage: `<p>two</p>`},
	}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()

	syncer := &Syncer{
		Store: st, Indexer: indexing.NewIndexer(st, nil),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		MaxDocsPerSource: 1,
	}
	cfg := SpaceConfig{BaseURL: srv.URL, SpaceKey: "ENG", OwnerGroup: "eng"}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	client := &Client{BaseURL: srv.URL, HTTP: srv.Client()}

	// Only one of the two pages fits the quota; the other is a per-page
	// error (and the cursor stays put so a later run can retry).
	stats, err := syncer.SyncSpaceWith(ctx, cfg, client)
	if err == nil {
		t.Fatalf("quota sync must report an error (stats=%+v)", stats)
	}
	if stats.Created != 1 || len(stats.Errors) != 1 {
		t.Fatalf("quota sync stats: %+v", stats)
	}
	var docCount int
	if err := st.Pool.QueryRow(ctx, `select count(*) from documents`).Scan(&docCount); err != nil {
		t.Fatal(err)
	}
	if docCount != 1 {
		t.Fatalf("docs after quota sync = %d, want 1", docCount)
	}

	// Updates to the already-imported page still apply under a full quota.
	var externalID string
	if err := st.Pool.QueryRow(ctx, `select external_id from documents`).Scan(&externalID); err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.pages[externalID].storage = `<p>revised</p>`
	fake.pages[externalID].version = 2
	fake.pages[externalID].modified = t0.Add(time.Hour)
	fake.mu.Unlock()

	stats, err = syncer.SyncSpaceWith(ctx, cfg, client)
	if err == nil {
		t.Fatalf("second quota sync must still report the blocked page (stats=%+v)", stats)
	}
	if stats.Updated != 1 || stats.Created != 0 {
		t.Fatalf("second quota sync stats: %+v", stats)
	}
}
