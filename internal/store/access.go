package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Source access requests (docs/askqu-design.md Phase 3): a discover-tier
// user asks for read access; the source owner (or an admin) approves, which
// appends the requester to the source's allowed_users.

// ErrAccessRequestPending is returned when a pending request already exists
// for the same (source, requester).
var ErrAccessRequestPending = errors.New("access request already pending")

// AccessRequest is one source_access_requests row joined with its source.
type AccessRequest struct {
	ID              string     `json:"id"`
	SourceID        string     `json:"source_id"`
	SourceName      string     `json:"source_name"`
	SourceKind      string     `json:"source_kind"`
	RequesterUserID string     `json:"requester_user_id"`
	Message         string     `json:"message"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	DecidedBy       *string    `json:"decided_by,omitempty"`
	DecidedAt       *time.Time `json:"decided_at,omitempty"`
}

const accessRequestCols = `
	select r.id::text, r.source_id::text, sc.display_name, sc.kind,
	       r.requester_user_id, r.message, r.status, r.created_at, r.decided_by, r.decided_at
	from source_access_requests r
	join source_connections sc on sc.id = r.source_id`

func scanAccessRequest(row interface{ Scan(...any) error }) (AccessRequest, error) {
	var ar AccessRequest
	err := row.Scan(&ar.ID, &ar.SourceID, &ar.SourceName, &ar.SourceKind,
		&ar.RequesterUserID, &ar.Message, &ar.Status, &ar.CreatedAt, &ar.DecidedBy, &ar.DecidedAt)
	return ar, err
}

// CreateAccessRequest inserts a pending request; ErrAccessRequestPending
// when one is already open for this (source, requester).
func (s *Store) CreateAccessRequest(ctx context.Context, sourceID, requester, message string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `
		insert into source_access_requests (source_id, requester_user_id, message)
		values ($1::uuid, $2, $3)
		returning id::text`, sourceID, requester, message).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return "", ErrAccessRequestPending
	}
	return id, err
}

// GetAccessRequest returns one request by id.
func (s *Store) GetAccessRequest(ctx context.Context, id string) (*AccessRequest, error) {
	ar, err := scanAccessRequest(s.Pool.QueryRow(ctx, accessRequestCols+` where r.id=$1::uuid`, id))
	if err != nil {
		return nil, err
	}
	return &ar, nil
}

// ListPendingAccessRequests returns every pending request, oldest first
// (FIFO work queue). Callers filter by source manage permission.
func (s *Store) ListPendingAccessRequests(ctx context.Context) ([]AccessRequest, error) {
	rows, err := s.Pool.Query(ctx, accessRequestCols+`
		where r.status='pending' order by r.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AccessRequest, 0)
	for rows.Next() {
		ar, err := scanAccessRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ar)
	}
	return out, rows.Err()
}

// ListMyAccessRequests returns the caller's own requests (any status),
// newest first — the discover tier shows the pending state from this.
func (s *Store) ListMyAccessRequests(ctx context.Context, requester string) ([]AccessRequest, error) {
	rows, err := s.Pool.Query(ctx, accessRequestCols+`
		where r.requester_user_id=$1 order by r.created_at desc`, requester)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AccessRequest, 0)
	for rows.Next() {
		ar, err := scanAccessRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ar)
	}
	return out, rows.Err()
}

// DenyAccessRequest marks a pending request denied. Audited.
// ErrNoRows when the request is not pending (already decided).
func (s *Store) DenyAccessRequest(ctx context.Context, id, decider string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update source_access_requests set status='denied', decided_by=$2, decided_at=now()
		where id=$1::uuid and status='pending'`, id, decider)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id)
		values ($1, 'source.access_request_denied', 'source_access_request', $2)`, decider, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// CancelAccessRequest deletes the caller's own pending request.
// ErrNoRows when no such pending request exists for this requester.
func (s *Store) CancelAccessRequest(ctx context.Context, id, requester string) error {
	tag, err := s.Pool.Exec(ctx, `
		delete from source_access_requests
		where id=$1::uuid and requester_user_id=$2 and status='pending'`, id, requester)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// ApproveAccessRequest applies an approval in one tx: the request flips to
// approved, the new source config (requester already appended to
// allowed_users by the caller) is stored, AND every existing document ACL
// snapshot of the source is backfilled, so the requester can read
// immediately without waiting for the next sync. Audited.
// ErrNoRows when the request is not pending or the source is gone.
func (s *Store) ApproveAccessRequest(ctx context.Context, id, decider, sourceID, requester string, newConfig []byte) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update source_access_requests set status='approved', decided_by=$2, decided_at=now()
		where id=$1::uuid and status='pending'`, id, decider)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	tag, err = tx.Exec(ctx, `
		update source_connections set config=$2::jsonb, updated_at=now()
		where id=$1::uuid and deleted_at is null`, sourceID, string(newConfig))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	if _, err := tx.Exec(ctx, `
		update source_acl_snapshots sas
		set allowed_users = array_append(sas.allowed_users, $2), computed_at=now()
		from documents d
		where d.source_connection_id=$1::uuid and d.status='active'
		  and sas.doc_id = d.id and not ($2 = any(sas.allowed_users))`, sourceID, requester); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, after)
		values ($2, 'source.access_request_approved', 'source_access_request', $1,
		        jsonb_build_object('granted_user', $3::text, 'source_id', $4::text))`,
		id, decider, requester, sourceID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
