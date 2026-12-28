package store

import (
	"context"
	"os"
	"testing"
)

// TestMigrateBaseSchema is an opt-in integration test. It drops the public
// schema of the database in KB_TEST_DATABASE_URL, so both env vars must be set:
//
//	KB_TEST_DATABASE_URL=postgres://.../kb_test KB_TEST_RESET_SCHEMA=1 \
//	  GOCACHE=$PWD/.cache/go-build go test ./internal/store
//
// The base 0001 migration deliberately does not require pgvector.
func TestMigrateBaseSchema(t *testing.T) {
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx := context.Background()
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := s.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := s.Migrate(ctx, "0001_init.sql"); err != nil {
		t.Fatalf("migrate base schema: %v", err)
	}
	// Re-running must be a no-op.
	if err := s.Migrate(ctx, "0001_init.sql"); err != nil {
		t.Fatalf("migrate must be idempotent: %v", err)
	}
	var count int
	if err := s.Pool.QueryRow(ctx, `
		select count(*) from information_schema.tables
		where table_schema='public' and table_name in
		('kb_groups','documents','document_versions','chunks','audit_events','outbox')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 6 {
		t.Fatalf("missing core tables: got %d of 6", count)
	}
}
