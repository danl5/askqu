package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/domain"
)

// DocumentRecord is the read model for a document row. Permissions are
// deliberately not embedded here; call GetDocumentAccess for authorization.
type DocumentRecord struct {
	ID                   string     `json:"id"`
	SpaceID              string     `json:"space_id"`
	SourceConnectionID   string     `json:"source_connection_id"`
	ExternalID           string     `json:"external_id"`
	SourceURL            string     `json:"source_url"`
	SourceVersion        string     `json:"source_version"`
	SourceUpdatedAt      time.Time  `json:"source_updated_at"`
	Title                string     `json:"title"`
	Summary              string     `json:"summary"`
	SummarySource        string     `json:"summary_source,omitempty"`
	SummaryModel         string     `json:"summary_model,omitempty"`
	SummaryGeneratedAt   *time.Time `json:"summary_generated_at,omitempty"`
	SummaryInputHash     string     `json:"summary_input_hash,omitempty"`
	SummaryPromptVersion string     `json:"summary_prompt_version,omitempty"`
	DocType              string     `json:"doc_type"`
	Domain               []string   `json:"domain"`
	Audience             []string   `json:"audience"`
	AppliesTo            []string   `json:"applies_to"`
	Tags                 []string   `json:"tags"`
	OwnerType            string     `json:"owner_type"`
	OwnerID              string     `json:"owner_id"`
	CreatorID            string     `json:"creator_id"`
	Status               string     `json:"status"`
	ACLMode              string     `json:"acl_mode"`
	FreshnessPolicy      string     `json:"freshness_policy"`
	ContentHash          string     `json:"content_hash"`
	IndexedVersion       string     `json:"indexed_version"`
	UpdatedAt            time.Time  `json:"updated_at"`
	LockVersion          int        `json:"lock_version"`
}

const documentSelect = `
	select id::text, space_id::text, source_connection_id::text, external_id, source_url,
	       coalesce(source_version,''), coalesce(source_updated_at, 'epoch'::timestamptz),
	       title, coalesce(summary,''), coalesce(summary_source,''), coalesce(summary_model,''),
	       summary_generated_at, coalesce(summary_input_hash,''), coalesce(summary_prompt_version,''),
	       doc_type, domain, audience, applies_to,
	       owner_type, owner_id, creator_id, status, acl_mode, freshness_policy,
	       coalesce(content_hash,''), coalesce(indexed_version,''), updated_at, lock_version
	       , coalesce((select array_agg(t.name order by t.name)
	                   from document_tags dt join tags t on t.id=dt.tag_id
	                   where dt.doc_id=documents.id and dt.state='accepted'), '{}') as tags
	from documents`

func scanDocument(row pgx.Row) (DocumentRecord, error) {
	var d DocumentRecord
	err := row.Scan(&d.ID, &d.SpaceID, &d.SourceConnectionID, &d.ExternalID, &d.SourceURL,
		&d.SourceVersion, &d.SourceUpdatedAt, &d.Title, &d.Summary,
		&d.SummarySource, &d.SummaryModel, &d.SummaryGeneratedAt, &d.SummaryInputHash, &d.SummaryPromptVersion,
		&d.DocType,
		&d.Domain, &d.Audience, &d.AppliesTo, &d.OwnerType, &d.OwnerID, &d.CreatorID,
		&d.Status, &d.ACLMode, &d.FreshnessPolicy, &d.ContentHash, &d.IndexedVersion,
		&d.UpdatedAt, &d.LockVersion, &d.Tags)
	return d, err
}

func (s *Store) GetDocument(ctx context.Context, id string) (DocumentRecord, error) {
	d, err := scanDocument(s.Pool.QueryRow(ctx, documentSelect+` where id=$1::uuid`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return d, fmt.Errorf("document not found: %w", err)
		}
		return d, err
	}
	return d, nil
}

func (s *Store) ListDocuments(ctx context.Context, limit int) ([]DocumentRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.Pool.Query(ctx, documentSelect+` order by updated_at desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DocumentRecord, 0)
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDocumentAccess returns the two independent permission inputs for a
// document. The domain evaluator combines them; no caller should skip it.
func (s *Store) GetDocumentAccess(ctx context.Context, docID string) (domain.DocumentAccess, domain.SourceACL, error) {
	var (
		status, aclMode, ownerType, ownerID, creatorID, spaceID string
	)
	err := s.Pool.QueryRow(ctx, `
		select status, acl_mode, owner_type, owner_id, creator_id, space_id::text
		from documents where id=$1::uuid`, docID).Scan(
		&status, &aclMode, &ownerType, &ownerID, &creatorID, &spaceID)
	if err != nil {
		return domain.DocumentAccess{}, domain.SourceACL{}, err
	}
	var defaultGroup string
	if err := s.Pool.QueryRow(ctx,
		`select default_acl_group_id::text from spaces where id=$1::uuid`, spaceID).Scan(&defaultGroup); err != nil {
		return domain.DocumentAccess{}, domain.SourceACL{}, err
	}
	d := domain.DocumentAccess{
		ID:              domain.DocumentID(docID),
		Status:          domain.Status(status),
		ACLMode:         domain.ACLMode(aclMode),
		SpaceDefaultACL: []domain.Grant{{Kind: domain.SubjectGroup, ID: defaultGroup}},
		Owner:           domain.Grant{Kind: domain.SubjectKind(ownerType), ID: ownerID},
		Creator:         domain.UserID(creatorID),
	}
	rows, err := s.Pool.Query(ctx, `
		select principal_type, principal_id from document_acl_entries where doc_id=$1::uuid`, docID)
	if err != nil {
		return d, domain.SourceACL{}, err
	}
	for rows.Next() {
		var kind, id string
		if err := rows.Scan(&kind, &id); err != nil {
			rows.Close()
			return d, domain.SourceACL{}, err
		}
		d.DocumentACL = append(d.DocumentACL, domain.Grant{Kind: domain.SubjectKind(kind), ID: id})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return d, domain.SourceACL{}, err
	}
	rows.Close()

	src := domain.SourceACL{}
	err = s.Pool.QueryRow(ctx, `
		select valid, allow_all, allowed_users, allowed_groups, computed_at
		from source_acl_snapshots where doc_id=$1::uuid`, docID).Scan(
		&src.Valid, &src.AllowAll, &src.Users, &src.Groups, &src.ComputedAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return d, src, err
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// No snapshot means unknown source permission: evaluator will deny.
		src = domain.SourceACL{}
	}
	return d, src, nil
}

// AuthorizeGet reads a document and returns it only if the principal may read
// its content. Direct-by-id access is a separate entry point from search and
// must be authorized just as strictly.
func (s *Store) AuthorizeGet(ctx context.Context, p domain.Principal, id string) (DocumentRecord, error) {
	rec, err := s.GetDocument(ctx, id)
	if err != nil {
		return rec, err
	}
	access, src, err := s.GetDocumentAccess(ctx, id)
	if err != nil {
		return rec, err
	}
	dec := domain.EvaluateRead(p, access, src)
	if !dec.Allowed {
		return DocumentRecord{}, ErrForbidden
	}
	return rec, nil
}

// ErrForbidden is intentionally indistinguishable from not-found at the HTTP
// boundary. Callers should not reveal whether a restricted document exists.
var ErrForbidden = errors.New("forbidden")
