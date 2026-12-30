// Package indexing derives chunks and embeddings from immutable document
// versions and replaces the searchable representation atomically.
package indexing

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"teamkb/internal/chunker"
	"teamkb/internal/embedding"
	"teamkb/internal/store"
)

type Indexer struct {
	Store    *store.Store
	Embedder embedding.Embedder // nil means lexical-only (dev fallback)
}

func NewIndexer(st *store.Store, emb embedding.Embedder) *Indexer {
	return &Indexer{Store: st, Embedder: emb}
}

// IndexDocument rebuilds all chunks and embeddings for the latest version of
// a document. It is idempotent and safe to retry.
//
// It does not require the document to be active: indexing a draft first lets
// /publish make the document searchable atomically from the caller's point of
// view. SearchableDocIDs only returns active documents, so draft chunks are
// never visible in normal search.
func (ix *Indexer) IndexDocument(ctx context.Context, docID string) error {
	rec, err := ix.Store.GetDocument(ctx, docID)
	if err != nil {
		return err
	}
	ver, err := ix.Store.LatestVersion(ctx, docID)
	if err != nil {
		return fmt.Errorf("latest version: %w", err)
	}
	chunkSummary := rec.Summary
	if rec.SummarySource == "llm" {
		chunkSummary = ""
	}
	chunks := chunker.SplitWithSummary(rec.Title, chunkSummary, ver.ContentMarkdown)

	var embs [][]float32
	model := ""
	if ix.Embedder != nil && len(chunks) > 0 {
		texts := make([]string, len(chunks))
		for i := range chunks {
			texts[i] = chunks[i].SearchText
		}
		embs, err = ix.Embedder.Embed(ctx, texts)
		if err != nil {
			return fmt.Errorf("embed %d chunks: %w", len(chunks), err)
		}
		if len(embs) != len(chunks) {
			return fmt.Errorf("embedder returned %d vectors for %d chunks", len(embs), len(chunks))
		}
		model = ix.Embedder.Model()
		for i := range embs {
			if len(embs[i]) != ix.Embedder.Dimension() {
				return fmt.Errorf("embedding %d has dimension %d, want %d", i, len(embs[i]), ix.Embedder.Dimension())
			}
		}
	}

	tx, err := ix.Store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var latestID int64
	if err := tx.QueryRow(ctx, `
		select id from document_versions where doc_id=$1::uuid order by id desc limit 1`, docID).Scan(&latestID); err != nil {
		return err
	}
	if latestID != ver.ID {
		return errors.New("document version changed while indexing; retry")
	}
	if _, err := tx.Exec(ctx, `delete from chunks where doc_id=$1::uuid`, docID); err != nil {
		return err
	}
	for i, c := range chunks {
		var chunkID string
		if err := tx.QueryRow(ctx, `
			insert into chunks
			  (doc_id, version_id, anchor, heading_path, ordinal, body, search_text, token_count, content_hash)
			values ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9)
			returning id::text`,
			docID, ver.ID, c.Anchor, c.HeadingPath, c.Ordinal, c.Body, c.SearchText, c.TokenCount, c.ContentHash).Scan(&chunkID); err != nil {
			return fmt.Errorf("insert chunk %d: %w", i, err)
		}
		if ix.Embedder != nil {
			if _, err := tx.Exec(ctx, `
				insert into chunk_embeddings (chunk_id, model, embedding)
				values ($1::uuid, $2, $3::vector)`, chunkID, model, store.VectorLiteral(embs[i])); err != nil {
				return fmt.Errorf("insert embedding %d: %w", i, err)
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		update documents
		set indexed_version=$2, indexed_at=now(), content_hash=$3
		where id=$1::uuid`, docID, rec.SourceVersion, ver.ContentHash); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into outbox (aggregate_type, aggregate_id, event_type, payload)
		values ('document', $1, 'document.indexed',
		        jsonb_build_object('doc_id', $1::text, 'version_id', $2::bigint, 'chunks', $3::int))`,
		docID, ver.ID, len(chunks)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if err := ix.IndexSummary(ctx, docID); err != nil {
		return fmt.Errorf("index summary: %w", err)
	}
	return nil
}

// IndexSummary maintains the independent document-level L0 summary record.
// LLM-generated summaries are never injected into chunk SearchText; author /
// human summary text may still be kept there for prior-vector compatibility.
func (ix *Indexer) IndexSummary(ctx context.Context, docID string) error {
	rec, err := ix.Store.GetDocument(ctx, docID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(rec.Summary) == "" {
		_, err := ix.Store.Pool.Exec(ctx, `delete from document_summary_index where doc_id=$1::uuid`, docID)
		return err
	}
	ver, err := ix.Store.LatestVersion(ctx, docID)
	if err != nil {
		return err
	}
	searchText := store.SummarySearchText(rec.Title, rec.Summary)
	currentHash := store.SummaryInputHash(rec.Title, ver.ContentMarkdown)
	inputHash := rec.SummaryInputHash
	if inputHash == "" {
		// Human/frontmatter summaries carry no input hash: the author owns
		// their currency, so they are always treated as fresh.
		inputHash = currentHash
	}
	if inputHash != currentHash {
		// Stale generated summary: it describes an older title/content
		// snapshot and must not masquerade as current retrieval evidence.
		// Drop the L0 record; the summary text itself stays on the document.
		_, err := ix.Store.Pool.Exec(ctx, `delete from document_summary_index where doc_id=$1::uuid`, docID)
		return err
	}
	var vec []float32
	embeddingModel := ""
	if ix.Embedder != nil {
		vecs, err := ix.Embedder.Embed(ctx, []string{searchText})
		if err != nil {
			return fmt.Errorf("embed summary: %w", err)
		}
		if len(vecs) != 1 || len(vecs[0]) != ix.Embedder.Dimension() {
			return fmt.Errorf("embedder returned invalid summary vector")
		}
		vec = vecs[0]
		embeddingModel = ix.Embedder.Model()
	}
	if len(vec) > 0 {
		_, err = ix.Store.Pool.Exec(ctx, `
			insert into document_summary_index
			  (doc_id, search_text, summary_text, source_hash, embedding, embedding_model, updated_at)
			values ($1::uuid, $2, $3, $4, $5::vector, $6, now())
			on conflict (doc_id) do update
			  set search_text=excluded.search_text, summary_text=excluded.summary_text,
			      source_hash=excluded.source_hash, embedding=excluded.embedding,
			      embedding_model=excluded.embedding_model, updated_at=now()`,
			docID, searchText, rec.Summary, inputHash, store.VectorLiteral(vec), embeddingModel)
		return err
	}
	_, err = ix.Store.Pool.Exec(ctx, `
		insert into document_summary_index
		  (doc_id, search_text, summary_text, source_hash, embedding_model, updated_at)
		values ($1::uuid, $2, $3, $4, '', now())
		on conflict (doc_id) do update
		  set search_text=excluded.search_text, summary_text=excluded.summary_text,
		      source_hash=excluded.source_hash, embedding=null,
		      embedding_model='', updated_at=now()`,
		docID, searchText, rec.Summary, inputHash)
	return err
}
