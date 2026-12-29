package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrConflict means an optimistic-lock version did not match the current row.
var ErrConflict = errors.New("document was changed by someone else")

type UpdateDocumentInput struct {
	Title           *string
	Summary         *string
	DocType         *string
	Domain          *[]string
	Audience        *[]string
	AppliesTo       *[]string
	ContentMarkdown *string // native documents only
	LockVersion     int
	Actor           string
}

// UpdateDocument applied after the caller has verified CanManage. It bumps
// lock_version and writes an audit event. Titles are editable only through
// this control-plane field for native docs; imported-title changes are
// rejected by the HTTP layer.
func (s *Store) UpdateDocument(ctx context.Context, docID string, in UpdateDocumentInput) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		lockVersion                int
		title, summary, docType    string
		sourceVersion, contentHash string
	)
	row := tx.QueryRow(ctx, `
		select lock_version, title, coalesce(summary,''), doc_type, coalesce(source_version,''), coalesce(content_hash,'')
		from documents where id=$1::uuid for update`, docID)
	if err := row.Scan(&lockVersion, &title, &summary, &docType, &sourceVersion, &contentHash); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return err
	}
	if in.LockVersion > 0 && in.LockVersion != lockVersion {
		return ErrConflict
	}

	var sets []string
	var args []any
	add := func(expr string, val any) {
		args = append(args, val)
		sets = append(sets, fmt.Sprintf(expr, len(args)))
	}
	if in.Title != nil {
		add("title=$%d", *in.Title)
	}
	if in.Summary != nil {
		add("summary=$%d", *in.Summary)
		sets = append(sets,
			"summary_source='human'", "summary_model=null",
			"summary_generated_at=null", "summary_input_hash=null",
			"summary_prompt_version=null")
	}
	if in.DocType != nil {
		add("doc_type=$%d", *in.DocType)
	}
	if in.Domain != nil {
		add("domain=$%d", nonNilStrings(*in.Domain))
	}
	if in.Audience != nil {
		add("audience=$%d", nonNilStrings(*in.Audience))
	}
	if in.AppliesTo != nil {
		add("applies_to=$%d", nonNilStrings(*in.AppliesTo))
	}
	if in.ContentMarkdown != nil {
		hash := hashMarkdown(*in.ContentMarkdown)
		if hash != contentHash {
			var count int
			if err := tx.QueryRow(ctx, `select count(*) from document_versions where doc_id=$1::uuid`, docID).Scan(&count); err != nil {
				return err
			}
			next := strconv.Itoa(count + 1)
			if _, err := tx.Exec(ctx, `
				insert into document_versions (doc_id, source_version, content_markdown, content_hash, created_by)
				values ($1::uuid, $2, $3, $4, $5)`, docID, next, *in.ContentMarkdown, hash, in.Actor); err != nil {
				return err
			}
			contentHash = hash
			sourceVersion = next
			add("content_hash=$%d", hash)
			add("source_version=$%d", next)
		}
	}
	add("updated_at=$%d", time.Now())
	add("lock_version=$%d", lockVersion+1)
	args = append(args, docID)
	sql := fmt.Sprintf(`update documents set %s where id=$%d::uuid`, strings.Join(sets, ", "), len(args))
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, before, after)
		values ($1, 'document.update', 'document', $2,
		        jsonb_build_object('title',$3::text, 'doc_type',$4::text),
		        jsonb_build_object('lock_version',$5::int, 'title',$6::text, 'doc_type',$7::text))`,
		in.Actor, docID, title, docType, lockVersion, coalesceStr(ptrOrEmpty(in.Title), title),
		coalesceStr(ptrOrEmpty(in.DocType), docType)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func ptrOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func coalesceStr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

type KBGroupInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func (s *Store) ListGroups(ctx context.Context) ([]KBGroupInfo, error) {
	rows, err := s.Pool.Query(ctx, `
		select id::text, name, coalesce(description,'') from kb_groups order by name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KBGroupInfo
	for rows.Next() {
		var g KBGroupInfo
		if err := rows.Scan(&g.ID, &g.Name, &g.Description); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
