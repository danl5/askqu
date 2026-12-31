package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// SQLExecer is satisfied by *pgxpool.Pool and pgx.Tx, so callers can run the
// statement standalone or inside a surrounding transaction.
type SQLExecer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// SetSourceACL upserts the per-document ACL snapshot for an imported
// document. allow_all holds only when neither a reader group nor explicit
// users are set; user-managed sources default AllowedUsers to the owner, so
// their documents are never world-readable by accident. Shared by the GitHub
// syncer and the push ingestion API.
func SetSourceACL(ctx context.Context, q SQLExecer, docID, readerGroupID string, allowedUsers []string) error {
	allowAll := readerGroupID == "" && len(allowedUsers) == 0
	groups := []string{}
	if readerGroupID != "" {
		groups = []string{readerGroupID}
	}
	if allowedUsers == nil {
		allowedUsers = []string{}
	}
	_, err := q.Exec(ctx, `
		insert into source_acl_snapshots
		  (doc_id, allow_all, allowed_users, allowed_groups, valid, computed_at, invalid_reason)
		values ($1::uuid, $2, $3::text[], $4::text[], true, now(), null)
		on conflict (doc_id) do update
		  set allow_all=excluded.allow_all, allowed_users=excluded.allowed_users,
		      allowed_groups=excluded.allowed_groups, valid=true,
		      computed_at=now(), invalid_reason=null`,
		docID, allowAll, allowedUsers, groups)
	return err
}

// ErrSourceExists is returned by CreateSource when a live source already
// exists for the same (kind, display_name); see docs/source-management.md
// for the dedupe decision.
var ErrSourceExists = errors.New("source already exists")

// Source is a source_connections row. OwnerUserID is nil for
// system/admin-created sources.
type Source struct {
	ID           string          `json:"id"`
	Kind         string          `json:"kind"`
	DisplayName  string          `json:"display_name"`
	Description  string          `json:"description"`
	OwnerUserID  *string         `json:"owner_user_id,omitempty"`
	CreatedBy    string          `json:"created_by"`
	Status       string          `json:"status"`
	LastSyncedAt *time.Time      `json:"last_synced_at,omitempty"`
	Config       json.RawMessage `json:"config,omitempty"`
}

// SyncRun is one recorded sync execution.
type SyncRun struct {
	ID         string     `json:"id"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Added      int        `json:"added"`
	Updated    int        `json:"updated"`
	Deleted    int        `json:"deleted"`
	Unchanged  int        `json:"unchanged"`
	Error      string     `json:"error,omitempty"`
}

// SourceWithStats pairs a source with its document/summary counters and the
// latest sync run. Summarized counts documents with an entry in the L0
// summary index; staleness is enforced separately by the stale-drop path.
type SourceWithStats struct {
	Source
	DocumentsTotal   int      `json:"documents_total"`
	DocumentsActive  int      `json:"documents_active"`
	Indexed          int      `json:"indexed"`
	Summarized       int      `json:"summarized"`
	HasSecret        bool     `json:"has_secret"`
	LastRun          *SyncRun `json:"last_run,omitempty"`
}

// CreateSource inserts a source owned by ownerUserID (nil = system source).
// On a (kind, display_name) conflict it revives a soft-deleted row under the
// new owner (revived=true); when the existing row is live it returns
// ErrSourceExists together with the existing row's id.
func (s *Store) CreateSource(ctx context.Context, kind, displayName, description string,
	ownerUserID *string, createdBy string, config []byte,
) (id string, revived bool, err error) {
	err = s.Pool.QueryRow(ctx, `
		insert into source_connections (kind, display_name, description, owner_user_id, created_by, config, status, updated_at)
		values ($1, $2, $3, $4, $5, $6::jsonb, 'active', now())
		on conflict (kind, display_name) do nothing
		returning id::text`, kind, displayName, description, ownerUserID, createdBy, string(config)).Scan(&id)
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	// Conflict: revive when the existing row is soft-deleted, else dedupe.
	var existingID string
	var deletedAt *time.Time
	if qerr := s.Pool.QueryRow(ctx, `
		select id::text, deleted_at from source_connections
		where kind=$1 and display_name=$2`, kind, displayName).Scan(&existingID, &deletedAt); qerr != nil {
		return "", false, qerr
	}
	if deletedAt == nil {
		return existingID, false, ErrSourceExists
	}
	if _, uerr := s.Pool.Exec(ctx, `
		update source_connections
		set owner_user_id=$2, created_by=$3, description=$4, config=$5::jsonb,
		    status='active', deleted_at=null, updated_at=now()
		where id=$1::uuid`, existingID, ownerUserID, createdBy, description, string(config)); uerr != nil {
		return "", false, uerr
	}
	return existingID, true, nil
}

// GetSource returns one live source by id.
func (s *Store) GetSource(ctx context.Context, id string) (*Source, error) {
	var src Source
	var rawCfg string
	err := s.Pool.QueryRow(ctx, `
		select id::text, kind, display_name, description, owner_user_id, created_by,
		       status, last_synced_at, config::text
		from source_connections
		where id=$1::uuid and deleted_at is null`, id).Scan(
		&src.ID, &src.Kind, &src.DisplayName, &src.Description, &src.OwnerUserID,
		&src.CreatedBy, &src.Status, &src.LastSyncedAt, &rawCfg)
	if err != nil {
		return nil, err
	}
	src.Config = json.RawMessage(rawCfg)
	return &src, nil
}

// UpdateSource edits the description and config of a live source. Ownership
// and credentials are intentionally not touched here.
func (s *Store) UpdateSource(ctx context.Context, id, description string, config []byte) error {
	tag, err := s.Pool.Exec(ctx, `
		update source_connections set description=$2, config=$3::jsonb, updated_at=now()
		where id=$1::uuid and deleted_at is null`, id, description, string(config))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// SoftDeleteSource marks the source deleted and retires its documents
// (source_deleted, chunks dropped) so retrieval stops immediately. The row
// stays so documents keep a valid source reference and a later re-add can
// revive everything.
func (s *Store) SoftDeleteSource(ctx context.Context, id string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update source_connections set deleted_at=now(), updated_at=now()
		where id=$1::uuid and deleted_at is null`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if _, err := tx.Exec(ctx, `
		delete from chunks where doc_id in
		  (select id from documents where source_connection_id=$1::uuid and status <> 'source_deleted')`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		update documents set status='source_deleted', updated_at=now()
		where source_connection_id=$1::uuid and status <> 'source_deleted'`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListSourcesWithStats returns every live source with document counters and
// its latest sync run. Permission partitioning happens in the API layer.
func (s *Store) ListSourcesWithStats(ctx context.Context) ([]SourceWithStats, error) {
	rows, err := s.Pool.Query(ctx, `
		select sc.id::text, sc.kind, sc.display_name, sc.description, sc.owner_user_id,
		       sc.created_by, sc.status, sc.last_synced_at, sc.config::text,
		       coalesce(d.total,0)::int, coalesce(d.active,0)::int,
		       coalesce(d.indexed,0)::int, coalesce(d.summarized,0)::int,
		       (ss.source_connection_id is not null),
		       r.id::text, r.status, r.started_at, r.finished_at,
		       coalesce(r.added,0)::int, coalesce(r.updated,0)::int,
		       coalesce(r.deleted,0)::int, coalesce(r.unchanged,0)::int,
		       coalesce(r.error,'')
		from source_connections sc
		left join lateral (
		  select count(*) total,
		         count(*) filter (where status='active') active,
		         count(*) filter (where status='active' and indexed_version is not null
		                          and indexed_version = source_version) indexed,
		         count(*) filter (where status='active' and exists
		           (select 1 from document_summary_index si where si.doc_id = documents.id)) summarized
		  from documents
		  where source_connection_id = sc.id and status <> 'source_deleted'
		) d on true
		left join source_secrets ss on ss.source_connection_id = sc.id
		left join lateral (
		  select id, status, started_at, finished_at, added, updated, deleted, unchanged, error
		  from source_sync_runs rr
		  where rr.source_connection_id = sc.id
		  order by rr.started_at desc limit 1
		) r on true
		where sc.deleted_at is null
		order by sc.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SourceWithStats, 0)
	for rows.Next() {
		var sw SourceWithStats
		var rawCfg string
		var runID, runStatus *string
		var runStarted *time.Time
		var runFinished *time.Time
		var runAdded, runUpdated, runDeleted, runUnchanged int
		var runErr string
		if err := rows.Scan(&sw.ID, &sw.Kind, &sw.DisplayName, &sw.Description, &sw.OwnerUserID,
			&sw.CreatedBy, &sw.Status, &sw.LastSyncedAt, &rawCfg,
			&sw.DocumentsTotal, &sw.DocumentsActive, &sw.Indexed, &sw.Summarized,
			&sw.HasSecret,
			&runID, &runStatus, &runStarted, &runFinished,
			&runAdded, &runUpdated, &runDeleted, &runUnchanged, &runErr); err != nil {
			return nil, err
		}
		sw.Config = json.RawMessage(rawCfg)
		if runID != nil {
			sw.LastRun = &SyncRun{
				ID: *runID, Status: *runStatus, StartedAt: *runStarted, FinishedAt: runFinished,
				Added: runAdded, Updated: runUpdated, Deleted: runDeleted, Unchanged: runUnchanged,
				Error: runErr,
			}
		}
		out = append(out, sw)
	}
	return out, rows.Err()
}

// SetSourceStatus flips a live source between 'active' and 'paused'. Paused
// sources are skipped by the sync loaders; their documents stay searchable.
func (s *Store) SetSourceStatus(ctx context.Context, id, status string) error {
	tag, err := s.Pool.Exec(ctx, `
		update source_connections set status=$2, updated_at=now()
		where id=$1::uuid and deleted_at is null`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// GitHubSourcesByRepo returns live github sources whose display_name is the
// given owner/repo (case-insensitive: GitHub names are case-insensitive and
// the webhook payload carries the canonical casing).
func (s *Store) GitHubSourcesByRepo(ctx context.Context, fullName string) ([]Source, error) {
	rows, err := s.Pool.Query(ctx, `
		select id::text, kind, display_name, description, owner_user_id, created_by,
		       status, last_synced_at, config::text
		from source_connections
		where kind='github' and deleted_at is null and lower(display_name)=lower($1)
		order by display_name`, fullName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Source, 0)
	for rows.Next() {
		var src Source
		var rawCfg string
		if err := rows.Scan(&src.ID, &src.Kind, &src.DisplayName, &src.Description,
			&src.OwnerUserID, &src.CreatedBy, &src.Status, &src.LastSyncedAt, &rawCfg); err != nil {
			return nil, err
		}
		src.Config = json.RawMessage(rawCfg)
		out = append(out, src)
	}
	return out, rows.Err()
}

// CountSourcesByOwner counts live sources owned by a user (source quota).
func (s *Store) CountSourcesByOwner(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `
		select count(*)::int from source_connections
		where owner_user_id=$1 and deleted_at is null`, userID).Scan(&n)
	return n, err
}

// CountDocumentsBySource counts a source's live documents (document quota).
func (s *Store) CountDocumentsBySource(ctx context.Context, sourceID string) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `
		select count(*)::int from documents
		where source_connection_id=$1::uuid and status <> 'source_deleted'`, sourceID).Scan(&n)
	return n, err
}

// SetSourceSecret upserts the encrypted credential for a source. The value
// must already be encrypted; plaintext must never reach the store layer.
func (s *Store) SetSourceSecret(ctx context.Context, sourceID, kind string, ciphertext []byte) error {
	_, err := s.Pool.Exec(ctx, `
		insert into source_secrets (source_connection_id, kind, ciphertext, updated_at)
		values ($1::uuid, $2, $3, now())
		on conflict (source_connection_id)
		do update set kind=excluded.kind, ciphertext=excluded.ciphertext, updated_at=now()`,
		sourceID, kind, ciphertext)
	return err
}

// GetSourceSecret returns (kind, ciphertext); pgx.ErrNoRows when unset.
func (s *Store) GetSourceSecret(ctx context.Context, sourceID string) (string, []byte, error) {
	var kind string
	var blob []byte
	err := s.Pool.QueryRow(ctx, `
		select kind, ciphertext from source_secrets where source_connection_id=$1::uuid`,
		sourceID).Scan(&kind, &blob)
	return kind, blob, err
}

// DeleteSourceSecret removes the per-source credential (the global token
// fallback applies again).
func (s *Store) DeleteSourceSecret(ctx context.Context, sourceID string) error {
	_, err := s.Pool.Exec(ctx, `
		delete from source_secrets where source_connection_id=$1::uuid`, sourceID)
	return err
}

// CreateSyncRun opens a run row and returns its id.
func (s *Store) CreateSyncRun(ctx context.Context, sourceID string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `
		insert into source_sync_runs (source_connection_id) values ($1::uuid)
		returning id::text`, sourceID).Scan(&id)
	return id, err
}

// FinishSyncRun closes a run with its outcome.
func (s *Store) FinishSyncRun(ctx context.Context, runID, status string,
	added, updated, deleted, unchanged int, runErr error,
) error {
	errText := ""
	if runErr != nil {
		errText = runErr.Error()
	}
	_, err := s.Pool.Exec(ctx, `
		update source_sync_runs
		set finished_at=now(), status=$2, added=$3, updated=$4, deleted=$5, unchanged=$6, error=$7
		where id=$1::uuid`, runID, status, added, updated, deleted, unchanged, errText)
	return err
}

// ListSyncRuns returns recent runs for a source, newest first.
func (s *Store) ListSyncRuns(ctx context.Context, sourceID string, limit int) ([]SyncRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.Pool.Query(ctx, `
		select id::text, status, started_at, finished_at, added, updated, deleted, unchanged, coalesce(error,'')
		from source_sync_runs
		where source_connection_id=$1::uuid
		order by started_at desc limit $2`, sourceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SyncRun, 0)
	for rows.Next() {
		var r SyncRun
		if err := rows.Scan(&r.ID, &r.Status, &r.StartedAt, &r.FinishedAt,
			&r.Added, &r.Updated, &r.Deleted, &r.Unchanged, &r.Error); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// EnsureSpace upserts the space backing a source and returns its id.
func (s *Store) EnsureSpace(ctx context.Context, name, connID, defaultGroupID string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `
		insert into spaces (name, source_connection_id, default_acl_group_id)
		values ($1, $2::uuid, $3::uuid)
		on conflict (name) do update
		  set source_connection_id=excluded.source_connection_id,
		      default_acl_group_id=excluded.default_acl_group_id
		returning id::text`, name, connID, defaultGroupID).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("ensure space %s: %w", name, err)
	}
	return id, nil
}

// SourceIDByName resolves a live source id from its kind and display name —
// the sync path loads configs by name, credentials and run recording by id.
func (s *Store) SourceIDByName(ctx context.Context, kind, displayName string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `
		select id::text from source_connections
		where kind=$1 and display_name=$2 and deleted_at is null`, kind, displayName).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("resolve source %s/%s: %w", kind, displayName, err)
	}
	return id, nil
}
