package store

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

func normalizeTags(names []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || seen[name] {
			continue
		}
		if utf8.RuneCountInString(name) > 64 {
			return nil, errors.New("tag name is longer than 64 characters")
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}

// SetDocumentTags replaces a document's accepted tags. The tag namespace is
// currently a single generic vocabulary; structured metadata such as domain
// remains separate from tags. source is "human" or "import".
func (s *Store) SetDocumentTags(ctx context.Context, docID string, names []string, source, actor string) error {
	if source != "human" && source != "import" {
		return errors.New("tag source must be human or import")
	}
	tags, err := normalizeTags(names)
	if err != nil {
		return err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `delete from document_tags where doc_id=$1::uuid`, docID); err != nil {
		return err
	}
	for _, name := range tags {
		var tagID string
		if err := tx.QueryRow(ctx, `
			insert into tags (namespace, name) values ('generic', $1)
			on conflict (namespace, name) do update set active=true
			returning id::text`, name).Scan(&tagID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			insert into document_tags (doc_id, tag_id, source, state, confirmed_by, confirmed_at)
			values ($1::uuid, $2::uuid, $3, 'accepted', $4, now())`,
			docID, tagID, source, actor); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		insert into audit_events (actor_user_id, action, resource_type, resource_id, after)
		values ($1, 'document.set_tags', 'document', $2, jsonb_build_object('tags', $3::text[]))`,
		actor, docID, tags); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}

func (s *Store) DocumentTags(ctx context.Context, docID string) ([]string, error) {
	var tags []string
	rows, err := s.Pool.Query(ctx, `
		select t.name from document_tags dt join tags t on t.id=dt.tag_id
		where dt.doc_id=$1::uuid and dt.state='accepted' order by t.name`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}
