package store

import (
	"context"
	"time"
)

// Document feedback + owner to-do queues (docs/askqu-design.md §11.5,
// Phase 2). Readers flag documents; owners work the queue in /workspace.
// Permission filtering (CanManage) happens in the API layer, same as the
// review queue.

// DocFeedback is one doc_feedback row joined with its document.
type DocFeedback struct {
	ID             string     `json:"id"`
	DocID          string     `json:"doc_id"`
	DocTitle       string     `json:"doc_title"`
	OwnerType      string     `json:"owner_type"`
	OwnerID        string     `json:"owner_id"`
	ReporterUserID string     `json:"reporter_user_id"`
	Kind           string     `json:"kind"`
	Comment        string     `json:"comment"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	ResolvedBy     *string    `json:"resolved_by,omitempty"`
	ResolvedAt     *time.Time `json:"resolved_at,omitempty"`
}

// AddDocFeedback records a reader report on a document. Kind must match the
// doc_feedback CHECK constraint (validated in the API layer for a clean 400).
func (s *Store) AddDocFeedback(ctx context.Context, docID, reporter, kind, comment string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `
		insert into doc_feedback (document_id, reporter_user_id, kind, comment)
		values ($1::uuid, $2, $3, $4)
		returning id::text`, docID, reporter, kind, comment).Scan(&id)
	return id, err
}

// DocFeedbackDocID resolves the document a feedback row belongs to (the API
// layer manage-gates on that document before resolving).
func (s *Store) DocFeedbackDocID(ctx context.Context, feedbackID string) (string, error) {
	var docID string
	err := s.Pool.QueryRow(ctx, `
		select document_id::text from doc_feedback where id=$1::uuid`, feedbackID).Scan(&docID)
	return docID, err
}

// ResolveDocFeedback marks one report resolved. Audited.
func (s *Store) ResolveDocFeedback(ctx context.Context, feedbackID, actor string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update doc_feedback set status='resolved', resolved_by=$2, resolved_at=now()
		where id=$1::uuid and status='open'`, feedbackID, actor)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id)
		values ($1, 'document.resolve_feedback', 'doc_feedback', $2)`, actor, feedbackID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ListOpenFeedback returns every open report, newest first. Callers filter
// by manage permission on the document.
func (s *Store) ListOpenFeedback(ctx context.Context) ([]DocFeedback, error) {
	rows, err := s.Pool.Query(ctx, `
		select f.id::text, f.document_id::text, d.title, d.owner_type, d.owner_id,
		       f.reporter_user_id, f.kind, f.comment, f.status, f.created_at
		from doc_feedback f
		join documents d on d.id = f.document_id
		where f.status='open'
		order by f.created_at desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DocFeedback, 0)
	for rows.Next() {
		var f DocFeedback
		if err := rows.Scan(&f.ID, &f.DocID, &f.DocTitle, &f.OwnerType, &f.OwnerID,
			&f.ReporterUserID, &f.Kind, &f.Comment, &f.Status, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// DuplicateDoc is one document in a duplicate cluster.
type DuplicateDoc struct {
	DocID     string    `json:"doc_id"`
	Title     string    `json:"title"`
	OwnerType string    `json:"owner_type"`
	OwnerID   string    `json:"owner_id"`
	SourceID  string    `json:"source_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DuplicateCluster groups active documents sharing one content_hash — the
// cheap v1 of duplicate detection (exact bytes only; near-duplicates and
// true conflicts need embeddings/LLM and are intentionally out of scope).
type DuplicateCluster struct {
	ContentHash string         `json:"content_hash"`
	Docs        []DuplicateDoc `json:"docs"`
}

// ListDuplicateClusters returns content hashes shared by ≥2 active
// documents, biggest clusters first. Callers filter by manage permission;
// a cluster with <2 manageable docs is dropped by the API layer.
func (s *Store) ListDuplicateClusters(ctx context.Context, limit int) ([]DuplicateCluster, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.Pool.Query(ctx, `
		select d.content_hash, d.id::text, d.title, d.owner_type, d.owner_id,
		       d.source_connection_id::text, d.updated_at
		from documents d
		join (
		  select content_hash from documents
		  where status='active' and content_hash is not null and content_hash <> ''
		  group by content_hash having count(*) > 1
		  order by count(*) desc limit $1
		) dup on dup.content_hash = d.content_hash
		where d.status='active'
		order by d.content_hash, d.updated_at desc`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byHash := make(map[string]int)
	out := make([]DuplicateCluster, 0)
	for rows.Next() {
		var hash string
		var doc DuplicateDoc
		if err := rows.Scan(&hash, &doc.DocID, &doc.Title, &doc.OwnerType, &doc.OwnerID,
			&doc.SourceID, &doc.UpdatedAt); err != nil {
			return nil, err
		}
		if i, ok := byHash[hash]; ok {
			out[i].Docs = append(out[i].Docs, doc)
			continue
		}
		byHash[hash] = len(out)
		out = append(out, DuplicateCluster{ContentHash: hash, Docs: []DuplicateDoc{doc}})
	}
	return out, rows.Err()
}

// OwnerlessDoc is an active document nobody can manage: user owner gone or
// deactivated, or group owner with zero members.
type OwnerlessDoc struct {
	DocID     string    `json:"doc_id"`
	Title     string    `json:"title"`
	OwnerType string    `json:"owner_type"`
	OwnerID   string    `json:"owner_id"`
	Reason    string    `json:"reason"` // user_inactive | group_empty
	UpdatedAt time.Time `json:"updated_at"`
}

// ListOwnerlessDocs returns active documents whose owner cannot manage
// them. Admin-only queue (surfaced in /workspace for admins).
func (s *Store) ListOwnerlessDocs(ctx context.Context, limit int) ([]OwnerlessDoc, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, `
		select d.id::text, d.title, d.owner_type, d.owner_id, d.updated_at,
		       case when d.owner_type='user' then 'user_inactive' else 'group_empty' end
		from documents d
		where d.status='active' and (
		  (d.owner_type='user' and not exists
		    (select 1 from users u where u.id = d.owner_id and u.active))
		  or
		  (d.owner_type='group' and not exists
		    (select 1 from kb_group_members m
		     join kb_groups g on g.id = m.kb_group_id
		     where g.id::text = d.owner_id or g.name = d.owner_id))
		)
		order by d.updated_at desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]OwnerlessDoc, 0)
	for rows.Next() {
		var d OwnerlessDoc
		if err := rows.Scan(&d.DocID, &d.Title, &d.OwnerType, &d.OwnerID, &d.UpdatedAt, &d.Reason); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
