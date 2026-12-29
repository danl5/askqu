package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/domain"
)

type CreateNativeInput struct {
	ID                 string // optional explicit id for deterministic fixtures
	SpaceID            string
	SourceConnectionID string
	Title              string
	Summary            string
	DocType            string
	ContentMarkdown    string
	Domain             []string
	Audience           []string
	AppliesTo          []string
	OwnerType          string // user | group
	OwnerID            string
	Creator            string
	ActorAgent         string // empty for UI
}

type NativeVersion struct {
	ID              int64
	VersionNo       int
	ContentHash     string
	ContentMarkdown string
	CreatedAt       time.Time
}

func hashMarkdown(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// CreateNativeDocument creates a draft and its first immutable version.
// Authorization (who may create, and which owner is allowed) is the caller's
// responsibility; this function stores the already-authorized decision.
func (s *Store) CreateNativeDocument(ctx context.Context, in CreateNativeInput) (DocumentRecord, NativeVersion, error) {
	var rec DocumentRecord
	var v NativeVersion
	if strings.TrimSpace(in.Title) == "" {
		return rec, v, errors.New("title is required")
	}
	if in.OwnerType != string(domain.SubjectUser) && in.OwnerType != string(domain.SubjectGroup) {
		return rec, v, errors.New("owner_type must be user or group")
	}
	if in.OwnerID == "" || in.Creator == "" || in.SpaceID == "" || in.SourceConnectionID == "" {
		return rec, v, errors.New("missing owner, creator, space or connection")
	}
	if in.DocType == "" {
		in.DocType = string(domain.TypeNote)
	}
	hash := hashMarkdown(in.ContentMarkdown)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return rec, v, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := strings.TrimSpace(in.ID)
	if id == "" {
		if err := tx.QueryRow(ctx, `select gen_random_uuid()::text`).Scan(&id); err != nil {
			return rec, v, err
		}
	}
	_, err = tx.Exec(ctx, `
		insert into documents
		  (id, space_id, source_connection_id, external_id, source_url, source_version,
		   title, summary, doc_type, domain, audience, applies_to,
		   owner_type, owner_id, creator_id, status, acl_mode, freshness_policy, content_hash, summary_source)
		values ($1::uuid, $2::uuid, $3::uuid, $1, $4, '1', $5, $6, $7, $8, $9, $10,
		        $11, $12, $13, 'draft', 'inherit', 'evergreen', $14,
		        case when btrim($6) <> '' then 'human' else null end)`,
		id, in.SpaceID, in.SourceConnectionID, "/kb/docs/"+id, in.Title, in.Summary, in.DocType,
		nonNilStrings(in.Domain), nonNilStrings(in.Audience), nonNilStrings(in.AppliesTo),
		in.OwnerType, in.OwnerID, in.Creator, hash)
	if err != nil {
		return rec, v, fmt.Errorf("insert document: %w", err)
	}
	if err := tx.QueryRow(ctx, `
		insert into document_versions (doc_id, source_version, content_markdown, content_hash, created_by)
		values ($1::uuid, '1', $2, $3, $4) returning id`,
		id, in.ContentMarkdown, hash, in.Creator).Scan(&v.ID); err != nil {
		return rec, v, fmt.Errorf("insert native version: %w", err)
	}
	v.VersionNo = 1
	v.ContentHash = hash
	v.ContentMarkdown = in.ContentMarkdown

	// A native document has no external source ACL; the KB policy is the only
	// gate. Setting source ACL to valid + allow-all lets the evaluator apply
	// the inherited space default or the doc-level restricted allowlist.
	if _, err := tx.Exec(ctx, `
		insert into source_acl_snapshots (doc_id, allow_all, valid, computed_at)
		values ($1::uuid, true, true, now())`, id); err != nil {
		return rec, v, err
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, actor_agent, action, resource_type, resource_id, after)
		values ($1, nullif($2,''), 'document.create_native', 'document', $3,
		        jsonb_build_object('title', $4::text, 'status', 'draft', 'acl_mode', 'inherit'))`,
		in.Creator, in.ActorAgent, id, in.Title); err != nil {
		return rec, v, err
	}
	if err := tx.Commit(ctx); err != nil {
		return rec, v, err
	}
	rec, err = s.GetDocument(ctx, id)
	return rec, v, err
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// LatestNativeContent returns the newest immutable version of a document.
func (s *Store) LatestVersion(ctx context.Context, docID string) (NativeVersion, error) {
	var v NativeVersion
	err := s.Pool.QueryRow(ctx, `
		select id, content_markdown, content_hash, fetched_at
		from document_versions where doc_id=$1::uuid order by id desc limit 1`, docID).Scan(
		&v.ID, &v.ContentMarkdown, &v.ContentHash, &v.CreatedAt)
	return v, err
}

// PublishNativeDocument moves a draft to active and records the transition.
// It requires that a version exists. The caller must have already verified
// owner/admin authority.
func (s *Store) PublishNativeDocument(ctx context.Context, docID, actor string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	if err := tx.QueryRow(ctx, `select status from documents where id=$1::uuid for update`, docID).Scan(&status); err != nil {
		return err
	}
	if status != string(domain.StatusDraft) {
		return fmt.Errorf("only draft documents can be published (status=%s)", status)
	}
	// Stage-then-switch: publish only after the latest content/version exists.
	// The real indexing worker will pick up the outbox event and set indexed_version.
	if _, err := tx.Exec(ctx, `update documents set status='active', updated_at=now(), lock_version=lock_version+1 where id=$1::uuid`, docID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into outbox (aggregate_type, aggregate_id, event_type, payload)
		values ('document', $1::text, 'document.published', jsonb_build_object('doc_id', $1::text))`, docID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, before, after)
		values ($1, 'document.publish', 'document', $2, jsonb_build_object('status','draft'), jsonb_build_object('status','active'))`,
		actor, docID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateVisibility replaces the document-level ACL override and bumps
// lock_version. Grants are only meaningful in restricted mode; switching to
// inherit removes old explicit grants so a later switch back is not surprising.
func (s *Store) UpdateVisibility(ctx context.Context, docID, mode string, groupIDs, userIDs []string, actor string) error {
	if mode != string(domain.ACLInherit) && mode != string(domain.ACLRestricted) {
		return errors.New("acl_mode must be inherit or restricted")
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before string
	if err := tx.QueryRow(ctx, `select acl_mode from documents where id=$1::uuid for update`, docID).Scan(&before); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update documents set acl_mode=$2, lock_version=lock_version+1, updated_at=now() where id=$1::uuid`, docID, mode); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from document_acl_entries where doc_id=$1::uuid`, docID); err != nil {
		return err
	}
	if mode == string(domain.ACLRestricted) {
		for _, g := range groupIDs {
			if g == "" {
				continue
			}
			if _, err := tx.Exec(ctx, `insert into document_acl_entries(doc_id, principal_type, principal_id, added_by) values ($1::uuid,'group',$2,$3) on conflict do nothing`, docID, g, actor); err != nil {
				return err
			}
		}
		for _, u := range userIDs {
			if u == "" {
				continue
			}
			if _, err := tx.Exec(ctx, `insert into document_acl_entries(doc_id, principal_type, principal_id, added_by) values ($1::uuid,'user',$2,$3) on conflict do nothing`, docID, u, actor); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, before, after)
		values ($1, 'document.visibility', 'document', $2, jsonb_build_object('acl_mode',$3::text), jsonb_build_object('acl_mode',$4::text))`,
		actor, docID, before, mode); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// HasGroupName reports whether the principal is in a KBGroup with the given
// name. It is used for special roles such as kb-admins where id is less useful.
func (s *Store) HasGroupName(ctx context.Context, p domain.Principal, name string) (bool, error) {
	var exists bool
	err := s.Pool.QueryRow(ctx, `
		select exists(
		  select 1 from kb_group_members m join kb_groups g on g.id=m.kb_group_id
		  where g.name=$1 and m.member_type='user' and m.member_id=$2
		)`, name, string(p.ID)).Scan(&exists)
	return exists, err
}

// TouchUpdated re-exports a tiny helper for callers needing consistent now().
func TouchUpdated(ctx context.Context, tx pgx.Tx, docID string) error {
	_, err := tx.Exec(ctx, `update documents set updated_at=now() where id=$1::uuid`, docID)
	return err
}
