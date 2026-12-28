package store

import (
	"context"
	"fmt"
)

type ChunkOutline struct {
	Anchor      string   `json:"anchor"`
	HeadingPath []string `json:"heading_path"`
	TokenCount  int      `json:"token_count"`
	Ordinal     int      `json:"ordinal"`
}

type ChunkContent struct {
	ChunkID     string   `json:"chunk_id"`
	Anchor      string   `json:"anchor"`
	HeadingPath []string `json:"heading_path"`
	Body        string   `json:"body"`
	TokenCount  int      `json:"token_count"`
	ContentHash string   `json:"content_hash"`
	Ordinal     int      `json:"ordinal"`
}

// Outline returns the indexed section outline of a document, in document
// order. Callers must authorize (AuthorizeGet) before calling.
func (s *Store) Outline(ctx context.Context, docID string) ([]ChunkOutline, error) {
	rows, err := s.Pool.Query(ctx, `
		select anchor, heading_path, coalesce(token_count,0), ordinal
		from chunks where doc_id=$1::uuid order by ordinal`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ChunkOutline, 0)
	for rows.Next() {
		var c ChunkOutline
		if err := rows.Scan(&c.Anchor, &c.HeadingPath, &c.TokenCount, &c.Ordinal); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ReadChunk returns one indexed section. Callers must authorize first.
func (s *Store) ReadChunk(ctx context.Context, docID, anchor string) (ChunkContent, error) {
	var c ChunkContent
	err := s.Pool.QueryRow(ctx, `
		select id::text, anchor, heading_path, body, coalesce(token_count,0), content_hash, ordinal
		from chunks where doc_id=$1::uuid and anchor=$2
		order by ordinal limit 1`, docID, anchor).Scan(
		&c.ChunkID, &c.Anchor, &c.HeadingPath, &c.Body, &c.TokenCount, &c.ContentHash, &c.Ordinal)
	if err != nil {
		return c, fmt.Errorf("read section %q: %w", anchor, err)
	}
	return c, nil
}
