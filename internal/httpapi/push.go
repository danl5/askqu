package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/domain"
	"teamkb/internal/store"
)

// Push ingestion API (docs/source-management.md P1): one endpoint covers the
// long tail — Obsidian community plugins, Notion export scripts, CI push
// jobs — without building N connectors. A "push" source carries the same
// sharing config shape as a GitHub source; clients upsert documents by
// external_id with markdown + metadata.

type pushSourceConfig struct {
	OwnerGroup   string   `json:"owner_group"`
	DefaultGroup string   `json:"default_group,omitempty"`
	ReaderGroup  string   `json:"reader_group,omitempty"`
	AllowedUsers []string `json:"allowed_users,omitempty"`
	DefaultTags  []string `json:"default_tags,omitempty"`
	Domain       string   `json:"domain,omitempty"`
}

func (c *pushSourceConfig) normalize() error {
	if strings.TrimSpace(c.OwnerGroup) == "" {
		return errors.New("push source requires owner_group")
	}
	if c.DefaultGroup == "" {
		c.DefaultGroup = "all-employees"
	}
	return nil
}

type pushSourceWriteRequest struct {
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	ReaderGroup  string   `json:"reader_group"`
	AllowedUsers []string `json:"allowed_users"`
	DefaultTags  []string `json:"default_tags"`
	Domain       string   `json:"domain"`
}

// buildPushConfig validates a create/update request. On create the caller's
// defaults apply (per-user owner group, owner-only reading).
func (s *Server) buildPushConfig(ctx context.Context, p domain.Principal, req *pushSourceWriteRequest, create bool) (pushSourceConfig, error) {
	cfg := pushSourceConfig{
		ReaderGroup:  strings.TrimSpace(req.ReaderGroup),
		AllowedUsers: req.AllowedUsers,
		DefaultTags:  req.DefaultTags,
		Domain:       strings.TrimSpace(req.Domain),
	}
	if create {
		cfg.OwnerGroup = "user:" + string(p.ID)
	}
	rg, au, err := s.sharingDefaults(ctx, p, cfg.ReaderGroup, cfg.AllowedUsers)
	if err != nil {
		return pushSourceConfig{}, err
	}
	cfg.ReaderGroup, cfg.AllowedUsers = rg, au
	// normalize happens at the call site: on update owner_group is only
	// inherited from the stored config after this returns.
	return cfg, nil
}

func validPushName(name string) bool {
	if name == "" || len(name) > 120 {
		return false
	}
	// display_name is the dedupe key; keep it free of control characters.
	return !strings.ContainsAny(name, "\x00\r\n")
}

func (s *Server) handleCreatePushSource(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	var req pushSourceWriteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if !validPushName(name) {
		writeError(w, http.StatusBadRequest, "bad_source", "name is required and must be at most 120 bytes without line breaks")
		return
	}
	if !s.checkSourceQuota(w, r, p) {
		return
	}
	cfg, err := s.buildPushConfig(r.Context(), p, &req, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	if err := cfg.normalize(); err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	if err := s.ensureConfigGroups(r.Context(), cfg.OwnerGroup, cfg.DefaultGroup, cfg.ReaderGroup, string(p.ID)); err != nil {
		s.serverError(w, "ensure source groups", err)
		return
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		s.serverError(w, "encode source config", err)
		return
	}
	ownerID := string(p.ID)
	id, revived, err := s.Store.CreateSource(r.Context(), "push", name,
		strings.TrimSpace(req.Description), &ownerID, string(p.ID), raw)
	if errors.Is(err, store.ErrSourceExists) {
		existing, gerr := s.Store.GetSource(r.Context(), id)
		if gerr != nil {
			s.serverError(w, "load existing source", gerr)
			return
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": map[string]any{"code": "source_exists",
				"message": "source already exists; ask its owner or an admin for access"},
			"existing": existing,
		})
		return
	}
	if err != nil {
		s.serverError(w, "create source", err)
		return
	}
	if _, err := s.ensurePushSpace(r.Context(), id, name, cfg); err != nil {
		s.serverError(w, "ensure push space", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source_id": id, "display_name": name, "revived": revived,
		"ingest_url": "/api/sources/" + id + "/ingest",
	})
}

func (s *Server) updatePushSource(w http.ResponseWriter, r *http.Request, p domain.Principal, src *store.Source) {
	var req pushSourceWriteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	// owner_group / default_group are creation-time machinery; inherit them.
	var prev pushSourceConfig
	if err := json.Unmarshal(src.Config, &prev); err != nil {
		s.serverError(w, "parse existing config", err)
		return
	}
	cfg, err := s.buildPushConfig(r.Context(), p, &req, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	cfg.OwnerGroup, cfg.DefaultGroup = prev.OwnerGroup, prev.DefaultGroup
	if err := cfg.normalize(); err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	if err := s.ensureConfigGroups(r.Context(), cfg.OwnerGroup, cfg.DefaultGroup, cfg.ReaderGroup, string(p.ID)); err != nil {
		s.serverError(w, "ensure source groups", err)
		return
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		s.serverError(w, "encode source config", err)
		return
	}
	if err := s.Store.UpdateSource(r.Context(), src.ID, strings.TrimSpace(req.Description), raw); err != nil {
		s.serverError(w, "update source", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"source_id": src.ID})
}

// ensurePushSpace upserts the space backing a push source (idempotent, so it
// also self-heals sources created before the space existed).
func (s *Server) ensurePushSpace(ctx context.Context, sourceID, name string, cfg pushSourceConfig) (string, error) {
	defaultGroupID, err := s.Store.EnsureGroup(ctx, cfg.DefaultGroup, "push space default ACL")
	if err != nil {
		return "", err
	}
	return s.Store.EnsureSpace(ctx, "push:"+name, sourceID, defaultGroupID)
}

type ingestRequest struct {
	ExternalID string   `json:"external_id"`
	Title      string   `json:"title"`
	Markdown   string   `json:"markdown"`
	SourceURL  string   `json:"source_url,omitempty"`
	DocType    string   `json:"doc_type,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Summary    string   `json:"summary,omitempty"`
	Deleted    bool     `json:"deleted,omitempty"`
}

func (s *Server) handleIngestPushDocument(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	src := s.loadManageableSource(w, r, p)
	if src == nil {
		return
	}
	if src.Kind != "push" {
		writeError(w, http.StatusBadRequest, "bad_kind", "only push sources accept ingested documents")
		return
	}
	if src.Status == "paused" {
		writeError(w, http.StatusConflict, "source_paused", "source is paused; resume it before ingesting")
		return
	}
	if s.Indexer == nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable", "indexing is not configured on this server")
		return
	}
	// Payload guard: markdown bodies can be large, but not unbounded.
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	var req ingestRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.ExternalID = strings.TrimSpace(req.ExternalID)
	req.Title = strings.TrimSpace(req.Title)
	if req.ExternalID == "" || len(req.ExternalID) > 500 {
		writeError(w, http.StatusBadRequest, "bad_document", "external_id is required and must be at most 500 bytes")
		return
	}
	if !req.Deleted {
		if req.Title == "" || len(req.Title) > 300 {
			writeError(w, http.StatusBadRequest, "bad_document", "title is required and must be at most 300 bytes")
			return
		}
		if strings.TrimSpace(req.Markdown) == "" || len(req.Markdown) > 2<<20 {
			writeError(w, http.StatusBadRequest, "bad_document", "markdown is required and must be at most 2 MiB")
			return
		}
	}
	if req.DocType == "" {
		req.DocType = "note"
	}
	if !knownDocTypes[req.DocType] {
		writeError(w, http.StatusBadRequest, "bad_document", "doc_type must be one of reference, howto, runbook, adr, faq, postmortem, note")
		return
	}
	var cfg pushSourceConfig
	if err := json.Unmarshal(src.Config, &cfg); err != nil {
		s.serverError(w, "parse source config", err)
		return
	}
	if err := cfg.normalize(); err != nil {
		s.serverError(w, "source config invalid", err)
		return
	}
	ownerGroupID, err := s.Store.EnsureGroup(r.Context(), cfg.OwnerGroup, "push document owner team")
	if err != nil {
		s.serverError(w, "ensure owner group", err)
		return
	}
	readerGroupID := ""
	if cfg.ReaderGroup != "" {
		if readerGroupID, err = s.Store.EnsureGroup(r.Context(), cfg.ReaderGroup, "push source readers"); err != nil {
			s.serverError(w, "ensure reader group", err)
			return
		}
	}
	spaceID, err := s.ensurePushSpace(r.Context(), src.ID, src.DisplayName, cfg)
	if err != nil {
		s.serverError(w, "ensure push space", err)
		return
	}
	status, docID, err := s.upsertPushedDocument(r.Context(), p, src, cfg, spaceID, ownerGroupID, readerGroupID, &req)
	if errors.Is(err, errDocQuotaExceeded) {
		writeError(w, http.StatusTooManyRequests, "quota_exceeded", err.Error())
		return
	}
	if err != nil {
		s.serverError(w, "ingest document", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"doc_id": docID, "status": status})
}

// errDocQuotaExceeded rejects a new document when the source is at its
// document quota; updates to existing documents stay allowed.
var errDocQuotaExceeded = errors.New("document quota exceeded")

// upsertPushedDocument applies one ingest request and returns
// created/updated/unchanged/deleted. Mirrors the GitHub syncer's document
// lifecycle: content-hash skip, draft→publish on first index, revive from
// source_deleted, control-plane metadata edits preserved on update.
func (s *Server) upsertPushedDocument(ctx context.Context, p domain.Principal, src *store.Source,
	cfg pushSourceConfig, spaceID, ownerGroupID, readerGroupID string, req *ingestRequest,
) (status, docID string, err error) {
	actor := string(p.ID)
	var curHash, indexedVersion, curStatus string
	qerr := s.Store.Pool.QueryRow(ctx, `
		select id::text, coalesce(content_hash,''), coalesce(indexed_version,''), status
		from documents where source_connection_id=$1::uuid and external_id=$2`,
		src.ID, req.ExternalID).Scan(&docID, &curHash, &indexedVersion, &curStatus)
	if qerr != nil && !errors.Is(qerr, pgx.ErrNoRows) {
		return "", "", qerr
	}
	exists := qerr == nil

	if req.Deleted {
		if !exists {
			return "unchanged", "", nil
		}
		tx, txerr := s.Store.Pool.Begin(ctx)
		if txerr != nil {
			return "", "", txerr
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `delete from chunks where doc_id=$1::uuid`, docID); err != nil {
			return "", "", err
		}
		if _, err := tx.Exec(ctx, `update documents set status='source_deleted', updated_at=now() where id=$1::uuid`, docID); err != nil {
			return "", "", err
		}
		if err := tx.Commit(ctx); err != nil {
			return "", "", err
		}
		return "deleted", docID, nil
	}

	sum := sha256.Sum256([]byte(req.Markdown))
	hash := hex.EncodeToString(sum[:])
	srcURL := strings.TrimSpace(req.SourceURL)
	if srcURL == "" {
		srcURL = "push:" + req.ExternalID
	}

	if !exists {
		if s.MaxDocsPerSource > 0 {
			n, qerr := s.Store.CountDocumentsBySource(ctx, src.ID)
			if qerr != nil {
				return "", "", qerr
			}
			if n >= s.MaxDocsPerSource {
				return "", "", fmt.Errorf("%w (%d) for this source; ask an admin to raise KB_MAX_DOCUMENTS_PER_SOURCE",
					errDocQuotaExceeded, s.MaxDocsPerSource)
			}
		}
		tx, txerr := s.Store.Pool.Begin(ctx)
		if txerr != nil {
			return "", "", txerr
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := tx.QueryRow(ctx, `select gen_random_uuid()::text`).Scan(&docID); err != nil {
			return "", "", err
		}
		if _, err := tx.Exec(ctx, `
			insert into documents
			  (id, space_id, source_connection_id, external_id, source_url, source_version, source_updated_at,
			   title, summary, doc_type, domain, audience, applies_to,
			   owner_type, owner_id, creator_id, status, acl_mode, freshness_policy, content_hash)
			values ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, now(),
			        $7, $8, $9, '{}', '{}', '{}',
			        'group', $10, $11, 'draft', 'inherit', 'evergreen', $12)`,
			docID, spaceID, src.ID, req.ExternalID, srcURL, hash,
			req.Title, req.Summary, req.DocType,
			ownerGroupID, actor, hash); err != nil {
			return "", "", err
		}
		if _, err := tx.Exec(ctx, `
			insert into document_versions (doc_id, source_version, content_markdown, content_hash, created_by)
			values ($1::uuid, $2, $3, $4, $5)`, docID, hash, req.Markdown, hash, actor); err != nil {
			return "", "", err
		}
		if req.Summary != "" {
			// ponytail: client-supplied summaries reuse the 'frontmatter'
			// marker (imported with the content); a new summary_source enum
			// value would be a schema change for no behavioral gain.
			if _, err := tx.Exec(ctx, `
				update documents set summary_source='frontmatter' where id=$1::uuid`, docID); err != nil {
				return "", "", err
			}
		}
		if err := store.SetSourceACL(ctx, tx, docID, readerGroupID, cfg.AllowedUsers); err != nil {
			return "", "", err
		}
		if err := tx.Commit(ctx); err != nil {
			return "", "", err
		}
		if tags := mergeTags(cfg.DefaultTags, req.Tags); len(tags) > 0 {
			if err := s.Store.SetDocumentTags(ctx, docID, tags, "import", actor); err != nil {
				return "", "", fmt.Errorf("seed tags: %w", err)
			}
		}
		if err := s.Indexer.IndexDocument(ctx, docID); err != nil {
			return "", "", fmt.Errorf("index new document: %w", err)
		}
		if err := s.Store.PublishNativeDocument(ctx, docID, actor); err != nil {
			return "", "", fmt.Errorf("publish ingested document: %w", err)
		}
		return "created", docID, nil
	}

	// Existing document: the push client owns title/doc_type/summary; tags
	// are only seeded while the document is still a draft (control-plane
	// edits win afterwards), same as the GitHub syncer.
	needsReindex := curHash != hash || indexedVersion != hash || curStatus == "draft" || curStatus == "source_deleted"
	if curHash != hash {
		if _, err := s.Store.Pool.Exec(ctx, `
			insert into document_versions (doc_id, source_version, content_markdown, content_hash, created_by)
			values ($1::uuid, $2, $3, $4, $5)`, docID, hash, req.Markdown, hash, actor); err != nil {
			return "", "", err
		}
	}
	if req.Summary != "" {
		if _, err := s.Store.Pool.Exec(ctx, `
			update documents set source_url=$2, source_version=$3, source_updated_at=now(),
			       title=$4, doc_type=$5, summary=$6, summary_source='frontmatter',
			       content_hash=$7, updated_at=now()
			where id=$1::uuid`, docID, srcURL, hash, req.Title, req.DocType, req.Summary, hash); err != nil {
			return "", "", err
		}
	} else {
		if _, err := s.Store.Pool.Exec(ctx, `
			update documents set source_url=$2, source_version=$3, source_updated_at=now(),
			       title=$4, doc_type=$5, content_hash=$6, updated_at=now()
			where id=$1::uuid`, docID, srcURL, hash, req.Title, req.DocType, hash); err != nil {
			return "", "", err
		}
	}
	if err := store.SetSourceACL(ctx, s.Store.Pool, docID, readerGroupID, cfg.AllowedUsers); err != nil {
		return "", "", err
	}
	if curStatus == "draft" {
		if tags := mergeTags(cfg.DefaultTags, req.Tags); len(tags) > 0 {
			if err := s.Store.SetDocumentTags(ctx, docID, tags, "import", actor); err != nil {
				return "", "", fmt.Errorf("seed tags: %w", err)
			}
		}
	}
	if !needsReindex {
		return "unchanged", docID, nil
	}
	if err := s.Indexer.IndexDocument(ctx, docID); err != nil {
		return "", "", fmt.Errorf("reindex changed document: %w", err)
	}
	if curStatus == "draft" {
		if err := s.Store.PublishNativeDocument(ctx, docID, actor); err != nil {
			return "", "", fmt.Errorf("publish ingested document: %w", err)
		}
	}
	if curStatus == "source_deleted" {
		if _, err := s.Store.Pool.Exec(ctx, `update documents set status='active', updated_at=now() where id=$1::uuid`, docID); err != nil {
			return "", "", err
		}
	}
	return "updated", docID, nil
}

// mergeTags unions default and per-document tags, order-stable, deduped.
func mergeTags(base, extra []string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, t := range append(append([]string{}, base...), extra...) {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}
