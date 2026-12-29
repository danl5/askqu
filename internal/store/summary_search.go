package store

import (
	"context"
	"fmt"
)

// SummaryHit is one document-level L0 recall candidate. It has no chunk
// anchor: its purpose is to nominate a document, after which the normal
// chunk-level channels provide evidence and anchors.
type SummaryHit struct {
	DocID   string
	Summary string
	Score   float64
}

func (s *Store) SearchSummaryLexical(ctx context.Context, rawQuery string, allowedDocIDs []string, limit int) ([]SummaryHit, error) {
	loose := lexicalLooseQuery(rawQuery)
	if loose == "" || len(allowedDocIDs) == 0 || limit <= 0 {
		return nil, nil
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.Pool.Query(ctx, `
		with q as (
		  select websearch_to_tsquery('simple', $1) as strict,
		         to_tsquery('simple', $2) as loose
		)
		select si.doc_id::text, si.summary_text,
		       ts_rank_cd(si.tsv, q.loose)
		         + case when si.tsv @@ q.strict then 0.5::float4 else 0 end as score
		from document_summary_index si, q
		where si.doc_id = any($3::uuid[])
		  and si.tsv @@ q.loose
		order by score desc, si.doc_id
		limit $4`, rawQuery, loose, allowedDocIDs, limit)
	if err != nil {
		return nil, fmt.Errorf("summary lexical search: %w", err)
	}
	defer rows.Close()
	out := make([]SummaryHit, 0)
	for rows.Next() {
		var h SummaryHit
		if err := rows.Scan(&h.DocID, &h.Summary, &h.Score); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) SearchSummaryDense(ctx context.Context, queryVec []float32, model string, allowedDocIDs []string, limit int) ([]SummaryHit, error) {
	if len(queryVec) == 0 || len(allowedDocIDs) == 0 || model == "" || limit <= 0 {
		return nil, nil
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.Pool.Query(ctx, `
		select si.doc_id::text, si.summary_text,
		       (1.0 - (si.embedding <=> $1::vector))::float8 as score
		from document_summary_index si
		where si.embedding_model = $2
		  and si.embedding is not null
		  and si.doc_id = any($3::uuid[])
		order by si.embedding <=> $1::vector
		limit $4`, VectorLiteral(queryVec), model, allowedDocIDs, limit)
	if err != nil {
		return nil, fmt.Errorf("summary dense search: %w", err)
	}
	defer rows.Close()
	out := make([]SummaryHit, 0)
	for rows.Next() {
		var h SummaryHit
		if err := rows.Scan(&h.DocID, &h.Summary, &h.Score); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
