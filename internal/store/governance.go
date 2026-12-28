package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var ErrInvalidTransition = errors.New("invalid lifecycle transition")
var ErrInvalidOwner = errors.New("invalid owner")
var ErrNotNativeDocument = errors.New("only native documents can be deleted; imported documents are managed by their source")

// TransferOwner moves the governance owner (not the ACL) to a user or group.
// The caller must have verified CanManage before calling.
func (s *Store) TransferOwner(ctx context.Context, docID, ownerType, ownerID, actor string) error {
	if ownerType != "group" && ownerType != "user" {
		return ErrInvalidOwner
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var oldType, oldID string
	if err := tx.QueryRow(ctx, `select owner_type, owner_id from documents where id=$1::uuid for update`, docID).Scan(&oldType, &oldID); err != nil {
		return err
	}
	if ownerType == "user" {
		var exists bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from users where id=$1 and active)`, ownerID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrInvalidOwner
		}
	}
	if _, err := tx.Exec(ctx, `update documents set owner_type=$2, owner_id=$3, updated_at=now(), lock_version=lock_version+1 where id=$1::uuid`, docID, ownerType, ownerID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, before, after)
		values ($1, 'document.transfer_owner', 'document', $2,
		        jsonb_build_object('owner_type',$3::text,'owner_id',$4::text),
		        jsonb_build_object('owner_type',$5::text,'owner_id',$6::text))`,
		actor, docID, oldType, oldID, ownerType, ownerID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetLifecycle changes active/deprecated/superseded state. Publishing a
// draft must still go through PublishNativeDocument so indexing happens
// first; this method never sets draft.
func (s *Store) SetLifecycle(ctx context.Context, docID, newStatus, supersededBy, actor string) error {
	if newStatus != "active" && newStatus != "deprecated" && newStatus != "superseded" {
		return ErrInvalidTransition
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var oldStatus string
	if err := tx.QueryRow(ctx, `select status from documents where id=$1::uuid for update`, docID).Scan(&oldStatus); err != nil {
		return err
	}
	if oldStatus == "draft" || oldStatus == "source_deleted" {
		return fmt.Errorf("%w: cannot transition from %s", ErrInvalidTransition, oldStatus)
	}
	if newStatus == "superseded" {
		if supersededBy == "" || supersededBy == docID {
			return fmt.Errorf("%w: superseded_by is required and must differ from the document", ErrInvalidTransition)
		}
		var exists bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from documents where id=$1::uuid)`, supersededBy).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("%w: superseded_by document not found", ErrInvalidTransition)
		}
		_, err = tx.Exec(ctx, `update documents set status='superseded', superseded_by=$2::uuid, updated_at=now(), lock_version=lock_version+1 where id=$1::uuid`, docID, supersededBy)
	} else {
		_, err = tx.Exec(ctx, `update documents set status=$2, superseded_by=null, updated_at=now(), lock_version=lock_version+1 where id=$1::uuid`, docID, newStatus)
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, before, after)
		values ($1, 'document.lifecycle', 'document', $2, jsonb_build_object('status',$3::text), jsonb_build_object('status',$4::text))`,
		actor, docID, oldStatus, newStatus); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) UserExists(ctx context.Context, userID string) (bool, error) {
	var exists bool
	err := s.Pool.QueryRow(ctx, `select exists(select 1 from users where id=$1 and active)`, userID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return exists, err
}

// DeleteNativeDocument permanently removes a KB-native document and all its
// versions/chunks/ACL rows (cascades). Imported documents are source-owned and
// must be deprecated or removed in the source system instead.
func (s *Store) DeleteNativeDocument(ctx context.Context, docID, actor string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var title, kind string
	if err := tx.QueryRow(ctx, `
		select d.title, sc.kind
		from documents d join source_connections sc on sc.id=d.source_connection_id
		where d.id=$1::uuid`, docID).Scan(&title, &kind); err != nil {
		return err
	}
	if kind != "native" {
		return ErrNotNativeDocument
	}
	if _, err := tx.Exec(ctx, `update documents set superseded_by=null where superseded_by=$1::uuid`, docID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update documents set canonical_doc_id=null where canonical_doc_id=$1::uuid`, docID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, before)
		values ($1, 'document.delete', 'document', $2, jsonb_build_object('title',$3::text))`,
		actor, docID, title); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from documents where id=$1::uuid`, docID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
