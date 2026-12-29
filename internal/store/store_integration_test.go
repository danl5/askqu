package store

import (
	"context"
	"os"
	"testing"

	"teamkb/internal/domain"
)

func integrationStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx := context.Background()
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if _, err := s.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx, "0005_summary_generation.sql"); err != nil {
		t.Fatal(err)
	}
	return s, ctx
}

func TestBootstrapAndACLRoundTrip(t *testing.T) {
	s, ctx := integrationStore(t)
	info, err := s.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.AllEmployeesGroupID == "" || info.NativeSpaceID == "" {
		t.Fatalf("incomplete bootstrap: %+v", info)
	}
	if err := s.UpsertUser(ctx, "alice", "alice@example.test", "Alice"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddUserToKBGroup(ctx, "alice", "all-employees"); err != nil {
		t.Fatal(err)
	}
	p, err := s.ResolvePrincipal(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if p.IsAdmin || !p.HasGroup(domain.GroupID(info.AllEmployeesGroupID)) {
		t.Fatalf("unexpected principal resolution: %+v", p)
	}

	// Create an active imported document; source ACL is explicit allow-all.
	var docID string
	err = s.Pool.QueryRow(ctx, `
		insert into documents
		  (space_id, source_connection_id, external_id, source_url, title, summary,
		   doc_type, owner_type, owner_id, creator_id, status, acl_mode)
		values ($1::uuid, $2::uuid, 'fixture/path.md', 'https://example.test/fixture/path.md',
		        'Retry policy', 'How retries work', 'runbook', 'group', $3, 'alice', 'active', 'inherit')
		returning id::text`,
		info.NativeSpaceID, info.NativeConnectionID, info.AllEmployeesGroupID).Scan(&docID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `
		insert into source_acl_snapshots (doc_id, allow_all, valid, computed_at)
		values ($1::uuid, true, true, now())`, docID); err != nil {
		t.Fatal(err)
	}
	access, src, err := s.GetDocumentAccess(ctx, docID)
	if err != nil {
		t.Fatal(err)
	}
	if dec := domain.EvaluateRead(p, access, src); !dec.Allowed || !dec.Searchable {
		t.Fatalf("inherited all-employees access should be allowed: %+v", dec)
	}
	if _, err := s.AuthorizeGet(ctx, p, docID); err != nil {
		t.Fatalf("AuthorizeGet should allow: %v", err)
	}

	// Switch to restricted: explicit group that excludes alice. The old space
	// default must NOT keep granting access.
	computeID, err := s.ensureGroup(ctx, "compute", "compute team")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `update documents set acl_mode='restricted' where id=$1::uuid`, docID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `
		insert into document_acl_entries(doc_id, principal_type, principal_id, added_by)
		values ($1::uuid, 'group', $2, 'admin')`, docID, computeID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AuthorizeGet(ctx, p, docID); err != ErrForbidden {
		t.Fatalf("alice must be forbidden after restriction, got %v", err)
	}
}

func TestNativeDocumentCreatePublishAndVisibility(t *testing.T) {
	s, ctx := integrationStore(t)
	info, err := s.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertUser(ctx, "alice", "alice@example.test", "Alice"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddUserToKBGroup(ctx, "alice", "all-employees"); err != nil {
		t.Fatal(err)
	}
	p, _ := s.ResolvePrincipal(ctx, "alice")
	rec, v, err := s.CreateNativeDocument(ctx, CreateNativeInput{
		SpaceID:            info.NativeSpaceID,
		SourceConnectionID: info.NativeConnectionID,
		Title:              "Native retry guide",
		Summary:            "An example native document",
		DocType:            "howto",
		ContentMarkdown:    "# Retry\n\nUse `retry_after`.",
		Domain:             []string{"compute"},
		OwnerType:          "group",
		OwnerID:            info.AllEmployeesGroupID,
		Creator:            "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != "draft" || v.ID == 0 {
		t.Fatalf("unexpected create result: %+v / %+v", rec, v)
	}
	latest, err := s.LatestVersion(ctx, rec.ID)
	if err != nil || latest.ContentHash == "" {
		t.Fatalf("latest version: %+v err=%v", latest, err)
	}
	// Draft is allowed to creator (and not yet searchable).
	if _, err := s.AuthorizeGet(ctx, p, rec.ID); err != nil {
		t.Fatalf("creator should read own draft: %v", err)
	}
	access, src, err := s.GetDocumentAccess(ctx, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if domain.EvaluateSearch(p, access, src).Allowed {
		t.Fatal("draft must not enter default search")
	}
	if err := s.PublishNativeDocument(ctx, rec.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	access, src, _ = s.GetDocumentAccess(ctx, rec.ID)
	if dec := domain.EvaluateSearch(p, access, src); !dec.Allowed || !dec.Searchable {
		t.Fatalf("published native doc with inherit all-employees must be searchable: %+v", dec)
	}
	if err := s.PublishNativeDocument(ctx, rec.ID, "alice"); err == nil {
		t.Fatal("publishing an already active document must fail")
	}
	computeID, err := s.ensureGroup(ctx, "compute", "compute team")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateVisibility(ctx, rec.ID, "restricted", []string{computeID}, nil, "alice"); err != nil {
		t.Fatalf("UpdateVisibility: %v", err)
	}
	access, src, _ = s.GetDocumentAccess(ctx, rec.ID)
	if dec := domain.EvaluateSearch(p, access, src); dec.Allowed {
		t.Fatalf("alice is not in compute; restricted doc must not be searchable: %+v", dec)
	}
}

func TestGovernanceOwnerAndLifecycle(t *testing.T) {
	s, ctx := integrationStore(t)
	boot, err := s.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertUser(ctx, "alice", "alice@example.test", "Alice"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddUserToKBGroup(ctx, "alice", "all-employees"); err != nil {
		t.Fatal(err)
	}
	rec, _, err := s.CreateNativeDocument(ctx, CreateNativeInput{
		SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
		Title: "Governance doc", DocType: "note", ContentMarkdown: "# Body",
		OwnerType: "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	computeID, err := s.EnsureGroup(ctx, "compute", "compute team")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.TransferOwner(ctx, rec.ID, "group", computeID, "alice"); err != nil {
		t.Fatalf("transfer owner: %v", err)
	}
	if err := s.PublishNativeDocument(ctx, rec.ID, "alice"); err != nil {
		t.Fatalf("publish before lifecycle test: %v", err)
	}
	got, err := s.GetDocument(ctx, rec.ID)
	if err != nil || got.OwnerID != computeID || got.OwnerType != "group" {
		t.Fatalf("owner not updated: %+v err=%v", got, err)
	}
	if err := s.SetLifecycle(ctx, rec.ID, "deprecated", "", "alice"); err != nil {
		t.Fatalf("deprecate: %v", err)
	}
	got, _ = s.GetDocument(ctx, rec.ID)
	if got.Status != "deprecated" {
		t.Fatalf("status = %q, want deprecated", got.Status)
	}
	if err := s.SetLifecycle(ctx, rec.ID, "active", "", "alice"); err != nil {
		t.Fatalf("reactivate: %v", err)
	}
	if err := s.SetLifecycle(ctx, rec.ID, "superseded", "", "alice"); err == nil {
		t.Fatal("superseded without superseded_by must fail")
	}
}

func TestDocumentTagsAndSearchFilters(t *testing.T) {
	s, ctx := integrationStore(t)
	boot, err := s.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rec, _, err := s.CreateNativeDocument(ctx, CreateNativeInput{
		SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
		Title: "Tagged doc", Summary: "", DocType: "runbook",
		ContentMarkdown: "# Body",
		Domain:          []string{"payments"}, Audience: []string{"sre"}, AppliesTo: []string{"v2"},
		OwnerType: "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDocumentTags(ctx, rec.ID, []string{" Retry ", "payments", "retry"}, "human", "alice"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetDocument(ctx, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "payments" || got.Tags[1] != "retry" {
		t.Fatalf("tags = %v", got.Tags)
	}
	ids := []string{rec.ID}
	if out, err := s.FilterDocIDs(ctx, ids, SearchFilters{DocType: "runbook", Domain: "payments", Audience: "sre", AppliesTo: "v2", Tag: "retry"}); err != nil || len(out) != 1 {
		t.Fatalf("matching filter: %v %v", out, err)
	}
	if out, err := s.FilterDocIDs(ctx, ids, SearchFilters{Tag: "other"}); err != nil || len(out) != 0 {
		t.Fatalf("nonmatching filter: %v %v", out, err)
	}
}
