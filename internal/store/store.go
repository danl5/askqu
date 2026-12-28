// Package store owns PostgreSQL persistence. The control-plane data (documents,
// versions, ACL, audit, outbox) is the source of truth; search tables are
// rebuildable derivatives.
package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"teamkb/migrations"
)

type Store struct {
	Pool *pgxpool.Pool
}

// Open creates a pgx pool and verifies connectivity. It does not migrate;
// callers should call Migrate explicitly so boot-time failures are visible.
func Open(ctx context.Context, dsn string) (*Store, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("database DSN is empty")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database DSN: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &Store{Pool: pool}, nil
}

func (s *Store) Close() { s.Pool.Close() }

// Migrate applies embedded SQL migrations in lexical filename order.
//
// maxVersion is optional: an empty string applies every migration. Tests can
// pass "0001_init.sql" on a PostgreSQL installation without pgvector. Each
// migration runs in one transaction and is recorded in schema_migrations.
func (s *Store) Migrate(ctx context.Context, maxVersion string) error {
	if _, err := s.Pool.Exec(ctx, `
		create table if not exists schema_migrations (
		  version text primary key,
		  applied_at timestamptz not null default now()
		)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	names, err := migrationNames()
	if err != nil {
		return err
	}
	for _, name := range names {
		if maxVersion != "" && name > maxVersion {
			break
		}
		var exists bool
		if err := s.Pool.QueryRow(ctx,
			`select exists(select 1 from schema_migrations where version=$1)`, name).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `insert into schema_migrations(version) values ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

func migrationNames() ([]string, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// MigrationNames is exported for diagnostics and tests.
func MigrationNames() ([]string, error) { return migrationNames() }

// ErrNoRows re-exports pgx's no-rows sentinel to avoid callers depending on
// the driver directly.
var ErrNoRows = pgx.ErrNoRows

// EnsureEmbeddedFS lets tests assert the migration bundle is complete.
var _ embed.FS = migrations.FS

// DBURLFromEnv returns KB_DATABASE_URL or the common PGHOST-style fallback is
// intentionally not attempted: an explicit DSN makes test/prod separation
// clearer.
func DBURLFromEnv() string { return os.Getenv("KB_DATABASE_URL") }
