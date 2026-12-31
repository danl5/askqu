package store

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

func createTestSource(t *testing.T, s *Store, ctx context.Context, name, owner string) string {
	t.Helper()
	id, revived, err := s.CreateSource(ctx, "github", name, "desc "+name,
		&owner, owner, []byte(`{"owner":"o","repo":"r","branch":"main"}`))
	if err != nil {
		t.Fatal(err)
	}
	if revived {
		t.Fatal("fresh create must not report revive")
	}
	return id
}

func TestSourceCreateGetAndDedupe(t *testing.T) {
	s, ctx := integrationStore(t)
	owner := "alice"
	id := createTestSource(t, s, ctx, "o/r", owner)

	src, err := s.GetSource(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if src.OwnerUserID == nil || *src.OwnerUserID != owner {
		t.Fatalf("owner mismatch: %+v", src.OwnerUserID)
	}
	if src.Description != "desc o/r" || src.Kind != "github" || src.Status != "active" {
		t.Fatalf("unexpected source: %+v", src)
	}

	// A live duplicate is rejected and reports the existing id.
	dupID, revived, err := s.CreateSource(ctx, "github", "o/r", "other",
		&owner, owner, []byte(`{}`))
	if !errors.Is(err, ErrSourceExists) {
		t.Fatalf("expected ErrSourceExists, got %v", err)
	}
	if dupID != id || revived {
		t.Fatalf("dedupe must return the existing id without revive: %q %v", dupID, revived)
	}
}

func TestSourceSoftDeleteAndRevive(t *testing.T) {
	s, ctx := integrationStore(t)
	info, err := s.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	owner := "alice"
	id := createTestSource(t, s, ctx, "o/r", owner)

	// One active document under the source.
	var docID string
	err = s.Pool.QueryRow(ctx, `
		insert into documents
		  (space_id, source_connection_id, external_id, source_url, title, summary,
		   doc_type, owner_type, owner_id, creator_id, status, acl_mode)
		values ($1::uuid, $2::uuid, 'r:path.md', 'https://example.test/r/path.md',
		        'Doc', 'sum', 'note', 'group', $3, 'alice', 'active', 'inherit')
		returning id::text`, info.NativeSpaceID, id, info.AllEmployeesGroupID).Scan(&docID)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SoftDeleteSource(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSource(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("deleted source must be hidden, got %v", err)
	}
	var docStatus string
	if err := s.Pool.QueryRow(ctx, `select status from documents where id=$1::uuid`, docID).Scan(&docStatus); err != nil {
		t.Fatal(err)
	}
	if docStatus != "source_deleted" {
		t.Fatalf("document must be retired, got %q", docStatus)
	}
	// Soft-deleted sources disappear from the stats listing too.
	listed, err := s.ListSourcesWithStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, sw := range listed {
		if sw.ID == id {
			t.Fatal("deleted source must not be listed")
		}
	}

	// Re-adding the same (kind, name) revives the row under the new owner.
	newOwner := "bob"
	revID, revived, err := s.CreateSource(ctx, "github", "o/r", "revived desc",
		&newOwner, newOwner, []byte(`{"owner":"o","repo":"r","branch":"main"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !revived || revID != id {
		t.Fatalf("expected revive of the same id, got %q revived=%v", revID, revived)
	}
	src, err := s.GetSource(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if src.OwnerUserID == nil || *src.OwnerUserID != newOwner || src.Description != "revived desc" {
		t.Fatalf("revived source mismatch: %+v", src)
	}
}

func TestSourceSecretRoundTrip(t *testing.T) {
	s, ctx := integrationStore(t)
	id := createTestSource(t, s, ctx, "o/r", "alice")

	if _, _, err := s.GetSourceSecret(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("no secret expected, got %v", err)
	}
	if err := s.SetSourceSecret(ctx, id, "github_pat", []byte("nonce||ciphertext")); err != nil {
		t.Fatal(err)
	}
	kind, blob, err := s.GetSourceSecret(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "github_pat" || string(blob) != "nonce||ciphertext" {
		t.Fatalf("secret mismatch: %q %q", kind, blob)
	}
	// Upsert replaces the value.
	if err := s.SetSourceSecret(ctx, id, "github_pat", []byte("v2")); err != nil {
		t.Fatal(err)
	}
	_, blob, err = s.GetSourceSecret(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if string(blob) != "v2" {
		t.Fatalf("upsert mismatch: %q", blob)
	}
	// Stats surface has_secret without exposing the value.
	listed, err := s.ListSourcesWithStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sw := range listed {
		if sw.ID == id {
			found = true
			if !sw.HasSecret {
				t.Fatal("has_secret must be true")
			}
		}
	}
	if !found {
		t.Fatal("source missing from stats listing")
	}
	if err := s.DeleteSourceSecret(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.GetSourceSecret(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("secret must be gone, got %v", err)
	}
}

func TestSyncRunsAndStats(t *testing.T) {
	s, ctx := integrationStore(t)
	info, err := s.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := createTestSource(t, s, ctx, "o/r", "alice")

	// Two documents: one active+indexed, one deprecated.
	var activeDoc string
	err = s.Pool.QueryRow(ctx, `
		insert into documents
		  (space_id, source_connection_id, external_id, source_url, title,
		   doc_type, owner_type, owner_id, creator_id, status, acl_mode,
		   source_version, indexed_version)
		values ($1::uuid, $2::uuid, 'r:a.md', 'https://example.test/a', 'A',
		        'note', 'group', $3, 'alice', 'active', 'inherit', 'v1', 'v1')
		returning id::text`, info.NativeSpaceID, id, info.AllEmployeesGroupID).Scan(&activeDoc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `
		insert into documents
		  (space_id, source_connection_id, external_id, source_url, title,
		   doc_type, owner_type, owner_id, creator_id, status, acl_mode)
		values ($1::uuid, $2::uuid, 'r:b.md', 'https://example.test/b', 'B',
		        'note', 'group', $3, 'alice', 'deprecated', 'inherit')`,
		info.NativeSpaceID, id, info.AllEmployeesGroupID); err != nil {
		t.Fatal(err)
	}

	runID, err := s.CreateSyncRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSyncRun(ctx, runID, "success", 1, 2, 3, 4, nil); err != nil {
		t.Fatal(err)
	}
	runs, err := s.ListSyncRuns(ctx, id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Status != "success" ||
		runs[0].Added != 1 || runs[0].Updated != 2 || runs[0].Deleted != 3 || runs[0].Unchanged != 4 {
		t.Fatalf("unexpected runs: %+v", runs)
	}
	if runs[0].FinishedAt == nil {
		t.Fatal("finished run must carry finished_at")
	}

	listed, err := s.ListSourcesWithStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var sw SourceWithStats
	found := false
	for _, x := range listed {
		if x.ID == id {
			sw, found = x, true
		}
	}
	if !found {
		t.Fatal("source missing from stats listing")
	}
	if sw.DocumentsTotal != 2 || sw.DocumentsActive != 1 || sw.Indexed != 1 || sw.Summarized != 0 {
		t.Fatalf("stats mismatch: %+v", sw)
	}
	if sw.LastRun == nil || sw.LastRun.ID != runID || sw.LastRun.Status != "success" {
		t.Fatalf("last run mismatch: %+v", sw.LastRun)
	}

	// A failed run records the error text.
	run2, err := s.CreateSyncRun(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishSyncRun(ctx, run2, "error", 0, 0, 0, 0, errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	runs, err = s.ListSyncRuns(ctx, id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].ID != run2 || runs[0].Status != "error" || runs[0].Error != "boom" {
		t.Fatalf("unexpected runs after failure: %+v", runs)
	}
}

func TestSourceIDByName(t *testing.T) {
	s, ctx := integrationStore(t)
	id := createTestSource(t, s, ctx, "o/r", "alice")
	got, err := s.SourceIDByName(ctx, "github", "o/r")
	if err != nil {
		t.Fatal(err)
	}
	if got != id {
		t.Fatalf("id mismatch: %q vs %q", got, id)
	}
	if _, err := s.SourceIDByName(ctx, "github", "o/missing"); err == nil {
		t.Fatal("missing source must error")
	}
}
