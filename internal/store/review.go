package store

import (
	"context"
	"fmt"
	"time"
)

// Owner review flow (docs/askqu-design.md Phase 2 "my workspace"): the
// schema has always carried freshness_policy / review_due_at / reviewed_at
// and document_tags.source/state; these methods finally wire them up.
// Permission filtering (CanManage) happens in the API layer, same as
// handleListDocs.

var knownFreshnessPolicies = map[string]bool{
	"evergreen": true, "review_on_signal": true, "scheduled_review": true,
}

// SetDocumentReview sets a document's freshness policy and next review due
// date (nil dueAt clears the schedule). Audited.
func (s *Store) SetDocumentReview(ctx context.Context, docID, policy string, dueAt *time.Time, actor string) error {
	if !knownFreshnessPolicies[policy] {
		return fmt.Errorf("%w: unknown freshness_policy %q", ErrInvalidTransition, policy)
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update documents set freshness_policy=$2, review_due_at=$3, updated_at=now()
		where id=$1::uuid`, docID, policy, dueAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, after)
		values ($1, 'document.review_schedule', 'document', $2,
		        jsonb_build_object('freshness_policy', $3::text, 'review_due_at', $4::timestamptz))`,
		actor, docID, policy, dueAt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// CompleteDocumentReview stamps reviewed_at=now() and clears the due date;
// scheduling the next review is a separate explicit act. Audited.
func (s *Store) CompleteDocumentReview(ctx context.Context, docID, actor string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update documents set reviewed_at=now(), review_due_at=null, updated_at=now()
		where id=$1::uuid`, docID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id)
		values ($1, 'document.review_complete', 'document', $2)`, actor, docID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ConfirmDocumentTags re-stamps every accepted machine-sourced tag on the
// document as human-confirmed. Audited; a no-op when nothing is pending.
func (s *Store) ConfirmDocumentTags(ctx context.Context, docID, actor string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		update document_tags set source='human', confirmed_by=$2, confirmed_at=now()
		where doc_id=$1::uuid and state='accepted' and source <> 'human'`, docID, actor); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id)
		values ($1, 'document.confirm_tags', 'document', $2)`, actor, docID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReviewQueueItem is one document with a review schedule.
type ReviewQueueItem struct {
	DocID           string     `json:"doc_id"`
	Title           string     `json:"title"`
	OwnerType       string     `json:"owner_type"`
	OwnerID         string     `json:"owner_id"`
	FreshnessPolicy string     `json:"freshness_policy"`
	ReviewDueAt     *time.Time `json:"review_due_at"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
	Overdue         bool       `json:"overdue"`
}

// ListReviewQueue returns active documents that have a review due date,
// soonest first. Callers filter by manage permission.
func (s *Store) ListReviewQueue(ctx context.Context) ([]ReviewQueueItem, error) {
	rows, err := s.Pool.Query(ctx, `
		select id::text, title, owner_type, owner_id, freshness_policy, review_due_at, reviewed_at
		from documents
		where review_due_at is not null and status='active'
		order by review_due_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	out := make([]ReviewQueueItem, 0)
	for rows.Next() {
		var it ReviewQueueItem
		if err := rows.Scan(&it.DocID, &it.Title, &it.OwnerType, &it.OwnerID,
			&it.FreshnessPolicy, &it.ReviewDueAt, &it.ReviewedAt); err != nil {
			return nil, err
		}
		it.Overdue = it.ReviewDueAt != nil && it.ReviewDueAt.Before(now)
		out = append(out, it)
	}
	return out, rows.Err()
}

// TagConfirmItem is one document whose tags no human has ever confirmed.
type TagConfirmItem struct {
	DocID     string   `json:"doc_id"`
	Title     string   `json:"title"`
	OwnerType string   `json:"owner_type"`
	OwnerID   string   `json:"owner_id"`
	Tags      []string `json:"tags"`
}

// ListTagConfirmQueue returns active documents that carry accepted tags but
// none from a human (all machine-sourced: import/llm). Callers filter by
// manage permission. ponytail: the SQL caps candidates before the
// permission filter, so on a huge import-heavy corpus a manageable doc can
// hide beyond the cap; raise it if that ever bites.
func (s *Store) ListTagConfirmQueue(ctx context.Context, limit int) ([]TagConfirmItem, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.Pool.Query(ctx, `
		select d.id::text, d.title, d.owner_type, d.owner_id,
		       array_agg(t.name order by t.name)
		from documents d
		join document_tags dt on dt.doc_id = d.id and dt.state='accepted'
		join tags t on t.id = dt.tag_id
		where d.status='active'
		group by d.id
		having count(*) filter (where dt.source = 'human') = 0
		order by d.updated_at desc
		limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TagConfirmItem, 0)
	for rows.Next() {
		var it TagConfirmItem
		if err := rows.Scan(&it.DocID, &it.Title, &it.OwnerType, &it.OwnerID, &it.Tags); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// DocumentReviewState returns the review fields for one document (kept off
// DocumentRecord so its many scan sites stay untouched).
func (s *Store) DocumentReviewState(ctx context.Context, docID string) (reviewedAt, reviewDueAt *time.Time, err error) {
	err = s.Pool.QueryRow(ctx, `
		select reviewed_at, review_due_at from documents where id=$1::uuid`, docID).
		Scan(&reviewedAt, &reviewDueAt)
	if err != nil {
		return nil, nil, err
	}
	return reviewedAt, reviewDueAt, nil
}
