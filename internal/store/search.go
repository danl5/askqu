package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"teamkb/internal/domain"
)

// SearchHit is a chunk-level candidate returned by one retrieval channel.
// Rank order is the order of the slice; Score is diagnostic only and should
// not be mixed with another channel's score.
type SearchHit struct {
	ChunkID     string
	DocID       string
	Anchor      string
	HeadingPath []string
	Snippet     string
	Score       float64
}

type SearchFilters struct {
	DocType   string
	Domain    string
	Audience  string
	AppliesTo string
	Tag       string
}

// FilterDocIDs narrows the already-authorized candidate set by controlled
// metadata. These filters can never widen access.
func (s *Store) FilterDocIDs(ctx context.Context, allowed []string, f SearchFilters) ([]string, error) {
	if len(allowed) == 0 {
		return []string{}, nil
	}
	rows, err := s.Pool.Query(ctx, `
		select d.id::text from documents d
		where d.id = any($1::uuid[])
		  and ($2::text = '' or d.doc_type = $2)
		  and ($3::text = '' or $3::text = any(d.domain))
		  and ($4::text = '' or $4::text = any(d.audience))
		  and ($5::text = '' or $5::text = any(d.applies_to))
		  and ($6::text = '' or exists (
		      select 1 from document_tags dt join tags t on t.id=dt.tag_id
		      where dt.doc_id=d.id and dt.state='accepted' and t.name=$6::text
		  ))
		order by d.id`, allowed, f.DocType, f.Domain, f.Audience, f.AppliesTo, f.Tag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SearchableDocIDs applies the same authorization and default-search rules as
// domain.EvaluateSearch, but in one SQL query so a request does not issue an
// N+1 set of permission queries. It deliberately mirrors the lifecycle and
// fail-closed source ACL rules:
//   - only active documents;
//   - invalid/missing source snapshot denies non-admin;
//   - source allow-all/user/group is required;
//   - inherit uses the space's explicit default group;
//   - restricted uses only its document allow-list (never unioned with default);
//   - admin is a superuser for existing active documents.
func (s *Store) SearchableDocIDs(ctx context.Context, p domain.Principal) ([]string, error) {
	groups := make([]string, 0, len(p.GroupIDs))
	for _, g := range p.GroupIDs {
		groups = append(groups, string(g))
	}
	rows, err := s.Pool.Query(ctx, `
		select d.id::text
		from documents d
		join spaces s on s.id = d.space_id
		left join source_acl_snapshots a on a.doc_id = d.id
		where d.status = 'active'
		  and (
		    $1::boolean
		    or (
		      coalesce(a.valid, false)
		      and (a.allow_all or $2::text = any(a.allowed_users) or a.allowed_groups && $3::text[])
		      and (
		        (d.acl_mode = 'inherit' and s.default_acl_group_id::text = any($3::text[]))
		        or (d.acl_mode = 'restricted' and exists (
		          select 1 from document_acl_entries e
		          where e.doc_id = d.id and (
		            (e.principal_type = 'group' and e.principal_id = any($3::text[]))
		            or (e.principal_type = 'user' and e.principal_id = $2::text)
		          )
		        ))
		      )
		    )
		  )`, p.IsAdmin, string(p.ID), groups)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// lexicalLooseQuery converts natural language into OR-ed lexemes for the
// simple text-search configuration. The original query is still passed to
// websearch_to_tsquery as a strict (AND / phrase) query and gets a boost.
// Lexeme text comes only from letters/numbers, so to_tsquery cannot be
// injected with operators.
func lexicalLooseQuery(raw string) string {
	var terms []string
	seen := map[string]bool{}
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		t := strings.ToLower(b.String())
		b.Reset()
		// Single-character terms (a stray digit like "5" in "GPT-5") match
		// nearly every chunk with ts_rank_cd and swamp the ranking; multi-char
		// ticket numbers like "3675" stay.
		if len([]rune(t)) < 2 {
			return
		}
		if !englishStopwords[t] && !seen[t] {
			seen[t] = true
			terms = append(terms, "'"+t+"'")
		}
	}
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return strings.Join(terms, " | ")
}

// englishStopwords keeps natural-language glue words from turning an OR query
// into "match almost every English document". This is essential for honest
// lexical recall: without it, "what is the ..." would match any doc containing
// "the" or "a". Negations are intentionally retained.
var englishStopwords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "been": true, "but": true, "by": true, "can": true, "could": true,
	"did": true, "do": true, "does": true, "doing": true, "for": true, "from": true,
	"had": true, "has": true, "have": true, "he": true, "her": true, "here": true,
	"him": true, "his": true, "how": true, "i": true, "in": true, "into": true,
	"is": true, "it": true, "its": true, "me": true, "more": true, "most": true,
	"my": true, "of": true, "on": true, "only": true, "or": true, "other": true,
	"our": true, "out": true, "over": true, "own": true, "same": true, "she": true,
	"should": true, "so": true, "some": true, "such": true, "than": true,
	"that": true, "the": true, "their": true, "them": true, "then": true,
	"there": true, "these": true, "they": true, "this": true, "those": true,
	"through": true, "to": true, "too": true, "under": true, "until": true,
	"up": true, "very": true, "was": true, "we": true, "were": true, "what": true,
	"when": true, "where": true, "which": true, "while": true, "who": true,
	"whom": true, "why": true, "will": true, "with": true, "would": true,
	"you": true, "your": true, "yours": true,
}

// SearchLexical returns top chunks by full-text rank. allowedDocIDs should
// come from SearchableDocIDs; the caller must not pass an unrestricted list.
func (s *Store) SearchLexical(ctx context.Context, rawQuery string, allowedDocIDs []string, limit int) ([]SearchHit, error) {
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
		select c.id::text, c.doc_id::text, c.anchor, c.heading_path,
		       left(c.body, 600),
		       ts_rank_cd(c.tsv, q.loose)
		         + case when c.tsv @@ q.strict then 0.5::float4 else 0 end as score
		from chunks c, q
		where c.doc_id = any($3::uuid[])
		  and c.tsv @@ q.loose
		order by score desc, c.id
		limit $4`, rawQuery, loose, allowedDocIDs, limit)
	if err != nil {
		return nil, fmt.Errorf("lexical search: %w", err)
	}
	defer rows.Close()
	out := make([]SearchHit, 0)
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.ChunkID, &h.DocID, &h.Anchor, &h.HeadingPath, &h.Snippet, &h.Score); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// VectorLiteral serialises a float slice to pgvector's text input form
// ("[0.1,0.2,...]"). The caller must supply the model's dimension; a mismatch
// is reported by PostgreSQL and must fail the index/query, never silently
// truncate.
func VectorLiteral(v []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, f := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(f), 'g', 7, 32))
	}
	b.WriteByte(']')
	return b.String()
}

// SearchDense queries pgvector HNSW by cosine distance. Requires migration
// 0002_embeddings.sql and a populated chunk_embeddings table for the model.
func (s *Store) SearchDense(ctx context.Context, queryVec []float32, model string, allowedDocIDs []string, limit int) ([]SearchHit, error) {
	if len(queryVec) == 0 || len(allowedDocIDs) == 0 || model == "" || limit <= 0 {
		return nil, nil
	}
	if limit > 200 {
		limit = 200
	}
	vec := VectorLiteral(queryVec)
	rows, err := s.Pool.Query(ctx, `
		select c.id::text, c.doc_id::text, c.anchor, c.heading_path,
		       left(c.body, 600),
		       (1.0 - (ce.embedding <=> $1::vector))::float8 as score
		from chunk_embeddings ce
		join chunks c on c.id = ce.chunk_id
		where ce.model = $2
		  and c.doc_id = any($3::uuid[])
		order by ce.embedding <=> $1::vector
		limit $4`, vec, model, allowedDocIDs, limit)
	if err != nil {
		return nil, fmt.Errorf("dense search: %w", err)
	}
	defer rows.Close()
	out := make([]SearchHit, 0)
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.ChunkID, &h.DocID, &h.Anchor, &h.HeadingPath, &h.Snippet, &h.Score); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
