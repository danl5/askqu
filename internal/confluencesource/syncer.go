package confluencesource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

// SyncStats reports one space sync.
type SyncStats struct {
	SpaceKey  string   `json:"space_key"`
	Pages     int      `json:"pages"`
	Created   int      `json:"created"`
	Updated   int      `json:"updated"`
	Deleted   int      `json:"deleted"`
	Unchanged int      `json:"unchanged"`
	Errors    []string `json:"errors"`
}

// Syncer imports Confluence spaces. It mirrors the GitHub syncer's document
// lifecycle: content-hash skip, draft→publish on first index, revive from
// source_deleted, control-plane metadata preserved on update.
type Syncer struct {
	Store   *store.Store
	Indexer *indexing.Indexer
	Logger  *slog.Logger
	// MaxDocsPerSource caps live documents per source (0 = unlimited); new
	// pages over the cap become per-page errors, updates still apply.
	MaxDocsPerSource int

	mu sync.Mutex // one sync at a time per process
}

// SyncAllWith syncs stored sources, resolving a per-source client (its own
// credential from source_secrets, else the shared fallback).
func (s *Syncer) SyncAllWith(ctx context.Context, stored []StoredSpaceConfig,
	clientFor func(ctx context.Context, sourceID string) (*Client, error),
) []SyncStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SyncStats, 0, len(stored))
	for _, sc := range stored {
		client, err := s.resolveClient(ctx, sc, clientFor)
		if err != nil {
			out = append(out, SyncStats{SpaceKey: sc.Config.SpaceKey, Errors: []string{err.Error()}})
			continue
		}
		st, err := s.syncSpace(ctx, sc.Config, client)
		if err != nil {
			s.log().Error("confluence sync failed", "space", sc.Config.SpaceKey, "err", err)
		}
		out = append(out, st)
	}
	return out
}

// SyncSpaceWith syncs one space with an explicit client (manual trigger).
func (s *Syncer) SyncSpaceWith(ctx context.Context, cfg SpaceConfig, client *Client) (SyncStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncSpace(ctx, cfg, client)
}

func (s *Syncer) resolveClient(ctx context.Context, sc StoredSpaceConfig,
	clientFor func(ctx context.Context, sourceID string) (*Client, error),
) (*Client, error) {
	if clientFor != nil {
		c, err := clientFor(ctx, sc.ID)
		if err != nil {
			return nil, fmt.Errorf("resolve confluence client for %s: %w", sc.Config.SpaceKey, err)
		}
		if c != nil {
			c.BaseURL = sc.Config.BaseURL // the instance is always per-source
			return c, nil
		}
	}
	return &Client{BaseURL: sc.Config.BaseURL}, nil
}

func (s *Syncer) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Syncer) syncSpace(ctx context.Context, cfg SpaceConfig, client *Client) (SyncStats, error) {
	var stat SyncStats
	if err := cfg.Normalize(); err != nil {
		return stat, err
	}
	if s.Indexer == nil || client == nil || s.Store == nil {
		return stat, fmt.Errorf("confluence syncer is not fully configured")
	}
	stat.SpaceKey = cfg.SpaceKey

	connID, spaceID, ownerGroupID, readerGroupID, err := s.ensureSource(ctx, cfg)
	if err != nil {
		return stat, err
	}
	runID, runErr := s.Store.CreateSyncRun(ctx, connID)
	if runErr == nil {
		defer func() {
			status := "success"
			if len(stat.Errors) > 0 {
				status = "error"
			}
			var ferr error
			if status == "error" {
				ferr = fmt.Errorf("%s", stat.Errors[0])
			}
			_ = s.Store.FinishSyncRun(context.WithoutCancel(ctx), runID, status,
				stat.Created, stat.Updated, stat.Deleted, stat.Unchanged, ferr)
		}()
	}

	scope := "confluence:" + cfg.SpaceKey
	var since time.Time
	var rawSince string
	err = s.Store.Pool.QueryRow(ctx, `
		select coalesce(cursor->>'lastmodified','') from source_cursors
		where source_connection_id=$1::uuid and scope=$2`, connID, scope).Scan(&rawSince)
	if err == nil && rawSince != "" {
		if t, perr := time.Parse(time.RFC3339, rawSince); perr == nil {
			since = t
		}
	}

	pages, err := client.ChangedPages(ctx, cfg.SpaceKey, since)
	if err != nil {
		return stat, err
	}
	stat.Pages = len(pages)
	// Document quota: one count per run, then a shared countdown; creations
	// over the cap fail per page while updates to existing docs proceed.
	var quota *int
	if s.MaxDocsPerSource > 0 {
		if n, qerr := s.Store.CountDocumentsBySource(ctx, connID); qerr != nil {
			return stat, qerr
		} else {
			remaining := s.MaxDocsPerSource - n
			quota = &remaining
		}
	}
	maxModified := since
	for _, p := range pages {
		created, updated, err := s.upsertPage(ctx, cfg, connID, spaceID, ownerGroupID, readerGroupID, p, quota)
		if err != nil {
			stat.Errors = append(stat.Errors, fmt.Sprintf("page %s: %v", p.ID, err))
			continue
		}
		switch {
		case created:
			stat.Created++
		case updated:
			stat.Updated++
		default:
			stat.Unchanged++
		}
		if p.Modified.After(maxModified) {
			maxModified = p.Modified
		}
	}

	// Deletion sweep: pages gone from the space retire their documents. Only
	// when the page listing succeeded and no page failed — never mass-delete
	// on a partial read.
	if len(stat.Errors) == 0 {
		ids, lerr := client.ListPageIDs(ctx, cfg.SpaceKey)
		if lerr != nil {
			stat.Errors = append(stat.Errors, "list page ids: "+lerr.Error())
		} else {
			current := make(map[string]struct{}, len(ids))
			for _, id := range ids {
				current[id] = struct{}{}
			}
			deleted, derr := s.markDeleted(ctx, connID, current)
			if derr != nil {
				stat.Errors = append(stat.Errors, derr.Error())
			} else {
				stat.Deleted = deleted
			}
		}
	}

	_, _ = s.Store.Pool.Exec(ctx, `
		update source_connections
		set last_synced_at=now(), last_acl_synced_at=now(), status=case when $2::int = 0 then 'active' else 'error' end, updated_at=now()
		where id=$1::uuid`, connID, len(stat.Errors))
	if len(stat.Errors) > 0 {
		return stat, fmt.Errorf("confluence sync had %d page errors (first: %s)", len(stat.Errors), stat.Errors[0])
	}
	if maxModified.After(since) {
		if _, err := s.Store.Pool.Exec(ctx, `
			insert into source_cursors (source_connection_id, scope, cursor, updated_at)
			values ($1::uuid, $2, jsonb_build_object('lastmodified', $3::text), now())
			on conflict (source_connection_id, scope)
			do update set cursor=excluded.cursor, updated_at=now()`,
			connID, scope, maxModified.UTC().Format(time.RFC3339)); err != nil {
			return stat, err
		}
	}
	return stat, nil
}

func (s *Syncer) ensureSource(ctx context.Context, cfg SpaceConfig) (
	connID, spaceID, ownerGroupID, readerGroupID string, err error,
) {
	ownerGroupID, err = s.Store.EnsureGroup(ctx, cfg.OwnerGroup, "confluence document owner team")
	if err != nil {
		return
	}
	defaultGroupID, err := s.Store.EnsureGroup(ctx, cfg.DefaultGroup, "confluence space default ACL")
	if err != nil {
		return
	}
	if cfg.ReaderGroup != "" {
		readerGroupID, err = s.Store.EnsureGroup(ctx, cfg.ReaderGroup, "confluence source readers")
		if err != nil {
			return
		}
	}
	rawCfg, _ := json.Marshal(cfg)
	displayName := DisplayName(cfg.BaseURL, cfg.SpaceKey)
	if err = s.Store.Pool.QueryRow(ctx, `
		insert into source_connections (kind, display_name, config, status, last_acl_synced_at, updated_at)
		values ('confluence', $1, $2::jsonb, 'active', now(), now())
		on conflict (kind, display_name)
		do update set config=excluded.config, status='active', last_acl_synced_at=now(), updated_at=now()
		returning id::text`, displayName, string(rawCfg)).Scan(&connID); err != nil {
		err = fmt.Errorf("ensure confluence source: %w", err)
		return
	}
	spaceID, err = s.Store.EnsureSpace(ctx, "confluence:"+cfg.SpaceKey, connID, defaultGroupID)
	return
}

// upsertPage returns (created, updated, error). quota is a shared countdown
// of remaining document slots (nil = unlimited).
func (s *Syncer) upsertPage(ctx context.Context, cfg SpaceConfig, connID, spaceID, ownerGroupID,
	readerGroupID string, p Page, quota *int,
) (created, updated bool, err error) {
	markdown := StorageToMarkdown(p.Storage)
	sum := sha256.Sum256([]byte(markdown))
	hash := hex.EncodeToString(sum[:])
	srcURL := p.URL
	if srcURL == "" {
		srcURL = "confluence:" + p.ID
	}
	srcVersion := strconv.Itoa(p.Version)
	creator := "confluence:" + cfg.SpaceKey

	var id, curHash, indexedVersion, status string
	err = s.Store.Pool.QueryRow(ctx, `
		select id::text, coalesce(content_hash,''), coalesce(indexed_version,''), status
		from documents where source_connection_id=$1::uuid and external_id=$2`,
		connID, p.ID).Scan(&id, &curHash, &indexedVersion, &status)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, false, err
	}
	if err != nil { // new page
		if quota != nil {
			if *quota <= 0 {
				return false, false, fmt.Errorf("document quota exceeded (%d) for this source", s.MaxDocsPerSource)
			}
			*quota--
		}
		tx, txerr := s.Store.Pool.Begin(ctx)
		if txerr != nil {
			return false, false, txerr
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := tx.QueryRow(ctx, `select gen_random_uuid()::text`).Scan(&id); err != nil {
			return false, false, err
		}
		if _, err := tx.Exec(ctx, `
			insert into documents
			  (id, space_id, source_connection_id, external_id, source_url, source_version, source_updated_at,
			   title, summary, doc_type, domain, audience, applies_to,
			   owner_type, owner_id, creator_id, status, acl_mode, freshness_policy, content_hash)
			values ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7,
			        $8, '', 'reference', $9, '{}', '{}',
			        'group', $10, $11, 'draft', 'inherit', 'evergreen', $12)`,
			id, spaceID, connID, p.ID, srcURL, srcVersion, p.Modified,
			p.Title, []string{cfg.Domain},
			ownerGroupID, creator, hash); err != nil {
			return false, false, err
		}
		if _, err := tx.Exec(ctx, `
			insert into document_versions (doc_id, source_version, content_markdown, content_hash, created_by)
			values ($1::uuid, $2, $3, $4, $5)`, id, srcVersion, markdown, hash, creator); err != nil {
			return false, false, err
		}
		if err := store.SetSourceACL(ctx, tx, id, readerGroupID, cfg.AllowedUsers); err != nil {
			return false, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return false, false, err
		}
		if tags := mergeTags(cfg.DefaultTags, p.Labels); len(tags) > 0 {
			if err := s.Store.SetDocumentTags(ctx, id, tags, "import", creator); err != nil {
				return false, false, fmt.Errorf("seed tags: %w", err)
			}
		}
		if err := s.Indexer.IndexDocument(ctx, id); err != nil {
			return false, false, fmt.Errorf("index new document: %w", err)
		}
		if err := s.Store.PublishNativeDocument(ctx, id, creator); err != nil {
			return false, false, fmt.Errorf("publish imported document: %w", err)
		}
		return true, false, nil
	}

	// Existing document: title follows Confluence; control-plane metadata
	// edits are intentionally not overwritten.
	needsReindex := curHash != hash || indexedVersion != srcVersion || status == "draft" || status == "source_deleted"
	if curHash != hash {
		if _, err := s.Store.Pool.Exec(ctx, `
			insert into document_versions (doc_id, source_version, content_markdown, content_hash, created_by)
			values ($1::uuid, $2, $3, $4, $5)`, id, srcVersion, markdown, hash, creator); err != nil {
			return false, false, err
		}
	}
	if _, err := s.Store.Pool.Exec(ctx, `
		update documents set source_url=$2, source_version=$3, source_updated_at=$4,
		       title=$5, content_hash=$6, updated_at=now()
		where id=$1::uuid`, id, srcURL, srcVersion, p.Modified, p.Title, hash); err != nil {
		return false, false, err
	}
	if err := store.SetSourceACL(ctx, s.Store.Pool, id, readerGroupID, cfg.AllowedUsers); err != nil {
		return false, false, err
	}
	if status == "draft" {
		if tags := mergeTags(cfg.DefaultTags, p.Labels); len(tags) > 0 {
			if err := s.Store.SetDocumentTags(ctx, id, tags, "import", creator); err != nil {
				return false, false, fmt.Errorf("seed tags: %w", err)
			}
		}
	}
	if !needsReindex {
		return false, false, nil
	}
	if err := s.Indexer.IndexDocument(ctx, id); err != nil {
		return false, false, fmt.Errorf("reindex changed document: %w", err)
	}
	if status == "draft" {
		if err := s.Store.PublishNativeDocument(ctx, id, creator); err != nil {
			return false, false, err
		}
	}
	if status == "source_deleted" {
		if _, err := s.Store.Pool.Exec(ctx, `update documents set status='active', updated_at=now() where id=$1::uuid`, id); err != nil {
			return false, false, err
		}
	}
	return false, true, nil
}

func (s *Syncer) markDeleted(ctx context.Context, connID string, current map[string]struct{}) (int, error) {
	rows, err := s.Store.Pool.Query(ctx, `
		select id::text, external_id from documents
		where source_connection_id=$1::uuid and status <> 'source_deleted'`, connID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type doc struct{ id, externalID string }
	var stale []doc
	for rows.Next() {
		var d doc
		if err := rows.Scan(&d.id, &d.externalID); err != nil {
			return 0, err
		}
		if _, ok := current[d.externalID]; !ok {
			stale = append(stale, d)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, d := range stale {
		tx, err := s.Store.Pool.Begin(ctx)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `delete from chunks where doc_id=$1::uuid`, d.id); err != nil {
			_ = tx.Rollback(ctx)
			return 0, err
		}
		if _, err := tx.Exec(ctx, `update documents set status='source_deleted', updated_at=now() where id=$1::uuid`, d.id); err != nil {
			_ = tx.Rollback(ctx)
			return 0, err
		}
		if err := tx.Commit(ctx); err != nil {
			return 0, err
		}
	}
	return len(stale), nil
}

// mergeTags unions default tags and page labels, order-stable, deduped.
func mergeTags(base, extra []string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, t := range append(append([]string{}, base...), extra...) {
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
