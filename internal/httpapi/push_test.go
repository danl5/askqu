package httpapi

import (
	"context"
	"encoding/json"
	"testing"

	"teamkb/internal/domain"
)

func createPushSource(t *testing.T, e *sourceAPITestEnv, user, body string) (string, string) {
	t.Helper()
	code, resp := e.do("POST", "/api/sources/push", body, user)
	if code != 200 {
		t.Fatalf("create push source: %d %s", code, resp)
	}
	var created struct {
		SourceID  string `json:"source_id"`
		IngestURL string `json:"ingest_url"`
		Revived   bool   `json:"revived"`
	}
	if err := json.Unmarshal(resp, &created); err != nil || created.SourceID == "" || created.IngestURL == "" {
		t.Fatalf("bad create response: %s", resp)
	}
	if created.Revived {
		t.Fatalf("fresh create must not revive: %s", resp)
	}
	return created.SourceID, created.IngestURL
}

func ingest(t *testing.T, e *sourceAPITestEnv, ingestURL, user, body string) (int, map[string]any) {
	t.Helper()
	code, resp := e.do("POST", ingestURL, body, user)
	out := map[string]any{}
	_ = json.Unmarshal(resp, &out)
	if code >= 400 {
		t.Logf("ingest failed: %d %s", code, resp)
	}
	return code, out
}

func TestPushSourceLifecycle(t *testing.T) {
	e := newSourceAPITestEnv(t)
	ctx := context.Background()

	srcID, ingestURL := createPushSource(t, e, "alice",
		`{"name":"obsidian-vault","description":"alice notes","default_tags":["notes"]}`)

	// Config defaults: per-user owner group, owner-only reading.
	var cfgOwnerGroup string
	var cfgUsers []string
	if err := e.st.Pool.QueryRow(ctx, `
		select config->>'owner_group', (select array_agg(u) from jsonb_array_elements_text(config->'allowed_users') u)
		from source_connections where id=$1::uuid`, srcID).Scan(&cfgOwnerGroup, &cfgUsers); err != nil {
		t.Fatal(err)
	}
	if cfgOwnerGroup != "user:alice" || len(cfgUsers) != 1 || cfgUsers[0] != "alice" {
		t.Fatalf("push config defaults wrong: %q %v", cfgOwnerGroup, cfgUsers)
	}

	// Dedupe by (kind, name).
	code, resp := e.do("POST", "/api/sources/push", `{"name":"obsidian-vault"}`, "alice")
	if code != 409 {
		t.Fatalf("duplicate push source must conflict: %d %s", code, resp)
	}
	// Name validation.
	if code, resp = e.do("POST", "/api/sources/push", `{"name":"  "}`, "alice"); code != 400 {
		t.Fatalf("blank name must be 400: %d %s", code, resp)
	}

	// Ingest a document.
	code, out := ingest(t, e, ingestURL, "alice",
		`{"external_id":"notes/a.md","title":"Note A","markdown":"# Alpha\n\nfirst body","tags":["alpha"]}`)
	if code != 200 || out["status"] != "created" || out["doc_id"] == "" {
		t.Fatalf("first ingest: %d %v", code, out)
	}
	docID, _ := out["doc_id"].(string)

	// Document state: active, published, tags merged (default + per-doc).
	var status, title, summarySource string
	if err := e.st.Pool.QueryRow(ctx, `
		select status, title, coalesce(summary_source,'') from documents where id=$1::uuid`, docID).
		Scan(&status, &title, &summarySource); err != nil {
		t.Fatal(err)
	}
	if status != "active" || title != "Note A" {
		t.Fatalf("document state wrong: %q %q", status, title)
	}
	var tags []string
	if err := e.st.Pool.QueryRow(ctx, `
		select coalesce(array_agg(t.name order by t.name), '{}')
		from document_tags dt join tags t on t.id = dt.tag_id
		where dt.doc_id=$1::uuid`, docID).Scan(&tags); err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 { // alpha + notes
		t.Fatalf("merged tags wrong: %v", tags)
	}

	// Same content is a no-op; changed content updates and adds a version.
	code, out = ingest(t, e, ingestURL, "alice",
		`{"external_id":"notes/a.md","title":"Note A","markdown":"# Alpha\n\nfirst body"}`)
	if code != 200 || out["status"] != "unchanged" {
		t.Fatalf("re-ingest same content: %d %v", code, out)
	}
	code, out = ingest(t, e, ingestURL, "alice",
		`{"external_id":"notes/a.md","title":"Note A v2","markdown":"# Alpha\n\nsecond body","summary":"second"}`)
	if code != 200 || out["status"] != "updated" {
		t.Fatalf("changed ingest: %d %v", code, out)
	}
	var versions int
	if err := e.st.Pool.QueryRow(ctx, `select count(*) from document_versions where doc_id=$1::uuid`, docID).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if versions != 2 {
		t.Fatalf("expected 2 versions, got %d", versions)
	}
	if err := e.st.Pool.QueryRow(ctx, `
		select title, coalesce(summary,''), coalesce(summary_source,'') from documents where id=$1::uuid`, docID).
		Scan(&title, &status, &summarySource); err != nil {
		t.Fatal(err)
	}
	if title != "Note A v2" || status != "second" || summarySource != "frontmatter" {
		t.Fatalf("update did not apply: %q %q %q", title, status, summarySource)
	}

	// ACL: alice can search it, carol cannot.
	allID, err := e.st.GroupIDByName(ctx, "all-employees")
	if err != nil {
		t.Fatal(err)
	}
	alice := domain.Principal{ID: "alice", GroupIDs: []domain.GroupID{domain.GroupID(allID)}}
	carol := domain.Principal{ID: "carol", GroupIDs: []domain.GroupID{domain.GroupID(allID)}}
	allowed, err := e.st.SearchableDocIDs(ctx, alice)
	if err != nil || len(allowed) != 1 {
		t.Fatalf("alice searchable = %d, want 1 (%v)", len(allowed), err)
	}
	allowed, err = e.st.SearchableDocIDs(ctx, carol)
	if err != nil || len(allowed) != 0 {
		t.Fatalf("carol searchable = %d, want 0 (%v)", len(allowed), err)
	}

	// Manage tier only: strangers and shared readers cannot ingest.
	if code, _ = ingest(t, e, ingestURL, "bob",
		`{"external_id":"notes/b.md","title":"B","markdown":"b"}`); code != 403 {
		t.Fatalf("stranger ingest must be 403, got %d", code)
	}
	code, resp = e.do("PATCH", "/api/sources/"+srcID,
		`{"reader_group":"","allowed_users":["alice","bob"],"default_tags":["notes"]}`, "alice")
	if code != 200 {
		t.Fatalf("share patch: %d %s", code, resp)
	}
	if code, _ = ingest(t, e, ingestURL, "bob",
		`{"external_id":"notes/b.md","title":"B","markdown":"b"}`); code != 403 {
		t.Fatalf("shared reader ingest must still be 403, got %d", code)
	}
	// Admins manage every source.
	code, out = ingest(t, e, ingestURL, "carol!admin",
		`{"external_id":"notes/c.md","title":"C","markdown":"c body"}`)
	if code != 200 || out["status"] != "created" {
		t.Fatalf("admin ingest: %d %v", code, out)
	}

	// Delete then revive.
	code, out = ingest(t, e, ingestURL, "alice", `{"external_id":"notes/a.md","deleted":true}`)
	if code != 200 || out["status"] != "deleted" {
		t.Fatalf("delete ingest: %d %v", code, out)
	}
	if err := e.st.Pool.QueryRow(ctx, `select status from documents where id=$1::uuid`, docID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "source_deleted" {
		t.Fatalf("deleted doc status = %q", status)
	}
	allowed, err = e.st.SearchableDocIDs(ctx, alice)
	if err != nil || len(allowed) != 1 { // notes/c.md remains
		t.Fatalf("alice searchable after delete = %d, want 1 (%v)", len(allowed), err)
	}
	code, out = ingest(t, e, ingestURL, "alice",
		`{"external_id":"notes/a.md","title":"Note A","markdown":"# Alpha\n\nrevived"}`)
	if code != 200 || out["status"] != "updated" {
		t.Fatalf("revive ingest: %d %v", code, out)
	}
	if err := e.st.Pool.QueryRow(ctx, `select status from documents where id=$1::uuid`, docID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "active" {
		t.Fatalf("revived doc status = %q", status)
	}

	// Deleting a nonexistent external_id is a no-op.
	code, out = ingest(t, e, ingestURL, "alice", `{"external_id":"notes/nope.md","deleted":true}`)
	if code != 200 || out["status"] != "unchanged" {
		t.Fatalf("delete missing doc: %d %v", code, out)
	}

	// Validation.
	if code, _ = ingest(t, e, ingestURL, "alice",
		`{"external_id":"x","title":"T","markdown":"m","doc_type":"novel"}`); code != 400 {
		t.Fatalf("bad doc_type must be 400, got %d", code)
	}
	if code, _ = ingest(t, e, ingestURL, "alice",
		`{"external_id":"x","title":"T","markdown":"  "}`); code != 400 {
		t.Fatalf("blank markdown must be 400, got %d", code)
	}
}

func TestPushSourceListPartitions(t *testing.T) {
	e := newSourceAPITestEnv(t)
	srcID, _ := createPushSource(t, e, "alice", `{"name":"team-runbooks","description":"ops notes"}`)

	// Owner partition: managed; stranger: discover with minimal fields.
	if got := e.list("alice"); len(got.Managed) != 1 || got.Managed[0].ID != srcID {
		t.Fatalf("owner partition wrong: %+v", got)
	}
	asBob := e.list("bob")
	if len(asBob.Discover) != 1 || len(asBob.Shared) != 0 {
		t.Fatalf("stranger partition wrong: %+v", asBob)
	}

	// Sharing moves it to the reader's shared list.
	code, resp := e.do("PATCH", "/api/sources/"+srcID,
		`{"allowed_users":["alice","bob"],"default_tags":[]}`, "alice")
	if code != 200 {
		t.Fatalf("share patch: %d %s", code, resp)
	}
	asBob = e.list("bob")
	if len(asBob.Shared) != 1 || len(asBob.Discover) != 0 {
		t.Fatalf("shared partition wrong: %+v", asBob)
	}

	// Update validation still applies to push sources.
	code, resp = e.do("PATCH", "/api/sources/"+srcID, `{"reader_group":"no-such-group"}`, "alice")
	if code != 400 {
		t.Fatalf("unknown reader_group must be 400: %d %s", code, resp)
	}
	// Strangers cannot edit push sources either.
	if code, resp = e.do("PATCH", "/api/sources/"+srcID, `{"description":"hax"}`, "dave"); code != 403 {
		t.Fatalf("stranger patch must be 403: %d %s", code, resp)
	}
}
