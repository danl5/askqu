package githubsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

type Syncer struct {
	Store   *store.Store
	Indexer *indexing.Indexer
	Client  *Client
	Logger  *slog.Logger

	mu sync.Mutex
}

type SyncStats struct {
	Owner     string   `json:"owner"`
	Repo      string   `json:"repo"`
	Branch    string   `json:"branch"`
	Commit    string   `json:"commit"`
	Files     int      `json:"files"`
	Created   int      `json:"created"`
	Updated   int      `json:"updated"`
	Unchanged int      `json:"unchanged"`
	Deleted   int      `json:"deleted"`
	Skipped   bool     `json:"skipped"`
	Errors    []string `json:"errors"`
}

func (s *Syncer) SyncAll(ctx context.Context, cfgs []RepoConfig) []SyncStats {
	stored := make([]StoredRepoConfig, 0, len(cfgs))
	for _, cfg := range cfgs {
		stored = append(stored, StoredRepoConfig{Config: cfg})
	}
	return s.SyncAllWith(ctx, stored, nil)
}

// SyncAllWith syncs stored sources, resolving a per-source client (its own
// credential) through clientFor; a nil clientFor or nil client falls back to
// the syncer's shared client.
func (s *Syncer) SyncAllWith(ctx context.Context, stored []StoredRepoConfig,
	clientFor func(ctx context.Context, sourceID string) (*Client, error),
) []SyncStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SyncStats, 0, len(stored))
	for _, sc := range stored {
		client := s.Client
		if clientFor != nil && sc.ID != "" {
			c, err := clientFor(ctx, sc.ID)
			if err != nil {
				out = append(out, SyncStats{Owner: sc.Config.Owner, Repo: sc.Config.Repo,
					Errors: []string{fmt.Errorf("resolve source credential: %w", err).Error()}})
				continue
			}
			if c != nil {
				client = c
			}
		}
		st, err := s.SyncRepoWith(ctx, sc.Config, client)
		if err != nil {
			st.Errors = append(st.Errors, err.Error())
			if s.Logger != nil {
				s.Logger.Error("github sync", "owner", sc.Config.Owner, "repo", sc.Config.Repo, "err", err)
			}
		}
		out = append(out, st)
	}
	return out
}

// SyncRepo imports the current Markdown snapshot of one repository using the
// syncer's shared client. Cursor advancement is all-or-nothing: if any file
// fails, the commit cursor is not moved so the next run retries it.
func (s *Syncer) SyncRepo(ctx context.Context, cfg RepoConfig) (SyncStats, error) {
	return s.SyncRepoWith(ctx, cfg, s.Client)
}

// SyncRepoWith is SyncRepo with an explicit client, so a source with its own
// credential (source_secrets) syncs under its own token while the shared
// client remains the fallback. Every execution is recorded in
// source_sync_runs.
func (s *Syncer) SyncRepoWith(ctx context.Context, cfg RepoConfig, client *Client) (SyncStats, error) {
	var stat SyncStats
	if err := cfg.Normalize(); err != nil {
		return stat, err
	}
	if s.Indexer == nil || client == nil || s.Store == nil {
		return stat, fmt.Errorf("github syncer is not fully configured")
	}
	stat.Owner, stat.Repo = cfg.Owner, cfg.Repo
	branch := cfg.Branch
	if branch == "" {
		b, err := client.DefaultBranch(ctx, cfg.Owner, cfg.Repo)
		if err != nil {
			return stat, err
		}
		branch = b
	}
	stat.Branch = branch
	commit, err := client.Commit(ctx, cfg.Owner, cfg.Repo, branch)
	if err != nil {
		return stat, err
	}
	stat.Commit = commit.SHA

	connID, spaceID, ownerGroupID, defaultGroupID, readerGroupID, err := s.ensureSource(ctx, cfg, branch)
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
	scope := "github:" + cfg.Owner + "/" + cfg.Repo + ":" + branch
	var prev string
	err = s.Store.Pool.QueryRow(ctx, `
		select coalesce(cursor->>'commit','') from source_cursors
		where source_connection_id=$1::uuid and scope=$2`, connID, scope).Scan(&prev)
	if err == nil && prev == commit.SHA {
		stat.Skipped = true
		return stat, nil
	}

	tarball, err := client.Tarball(ctx, cfg.Owner, cfg.Repo, commit.SHA)
	if err != nil {
		return stat, err
	}
	files, rerr := ReadMarkdownTarball(tarball)
	_ = tarball.Close()
	if rerr != nil {
		return stat, rerr
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	stat.Files = len(files)
	current := make(map[string]struct{}, len(files))
	for _, f := range files {
		if !cfg.includePath(f.Path) || isIgnoredPath(f.Path) {
			continue
		}
		current[f.Path] = struct{}{}
		created, updated, err := s.upsertFile(ctx, cfg, connID, spaceID, ownerGroupID,
			defaultGroupID, readerGroupID, commit, f)
		if err != nil {
			stat.Errors = append(stat.Errors, fmt.Sprintf("%s: %v", f.Path, err))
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
	}
	if len(stat.Errors) == 0 {
		deleted, err := s.markDeleted(ctx, connID, current)
		if err != nil {
			stat.Errors = append(stat.Errors, err.Error())
		} else {
			stat.Deleted = deleted
		}
	}
	_, _ = s.Store.Pool.Exec(ctx, `
		update source_connections
		set last_synced_at=now(), last_acl_synced_at=now(), status=case when $2::int = 0 then 'active' else 'error' end, updated_at=now()
		where id=$1::uuid`, connID, len(stat.Errors))
	if len(stat.Errors) > 0 {
		return stat, fmt.Errorf("github sync had %d file errors (first: %s)", len(stat.Errors), stat.Errors[0])
	}
	if _, err := s.Store.Pool.Exec(ctx, `
		insert into source_cursors (source_connection_id, scope, cursor, updated_at)
		values ($1::uuid, $2, jsonb_build_object('commit', $3::text, 'synced_at', now()::text), now())
		on conflict (source_connection_id, scope)
		do update set cursor=excluded.cursor, updated_at=now()`, connID, scope, commit.SHA); err != nil {
		return stat, err
	}
	return stat, nil
}

func isIgnoredPath(p string) bool {
	low := strings.ToLower(p)
	// Match as a path segment, not only a repo-root prefix: junk trees like
	// MonthlyReports/pipeline/node_modules/ must be ignored too.
	// Keep TestIsIgnoredPath in sync when adding segments.
	for _, seg := range []string{"node_modules/", "vendor/", ".git/"} {
		if strings.HasPrefix(low, seg) || strings.Contains(low, "/"+seg) {
			return true
		}
	}
	return false
}

func (s *Syncer) ensureSource(ctx context.Context, cfg RepoConfig, branch string) (
	connID, spaceID, ownerGroupID, defaultGroupID, readerGroupID string, err error,
) {
	ownerGroupID, err = s.Store.EnsureGroup(ctx, cfg.OwnerGroup, "github document owner team")
	if err != nil {
		return
	}
	defaultGroupID, err = s.Store.EnsureGroup(ctx, cfg.DefaultGroup, "github space default ACL")
	if err != nil {
		return
	}
	if cfg.ReaderGroup != "" {
		readerGroupID, err = s.Store.EnsureGroup(ctx, cfg.ReaderGroup, "github source readers")
		if err != nil {
			return
		}
	}
	storedCfg := cfg
	if storedCfg.Branch == "" {
		storedCfg.Branch = branch
	}
	rawCfg, _ := json.Marshal(storedCfg)
	if err = s.Store.Pool.QueryRow(ctx, `
		insert into source_connections (kind, display_name, config, status, last_acl_synced_at, updated_at)
		values ('github', $1, $2::jsonb, 'active', now(), now())
		on conflict (kind, display_name)
		do update set config=excluded.config, status='active', last_acl_synced_at=now(), updated_at=now()
		returning id::text`, cfg.Owner+"/"+cfg.Repo, string(rawCfg)).Scan(&connID); err != nil {
		err = fmt.Errorf("ensure github source: %w", err)
		return
	}
	if err = s.Store.Pool.QueryRow(ctx, `
		insert into spaces (name, source_connection_id, default_acl_group_id)
		values ($1, $2::uuid, $3::uuid)
		on conflict (name) do update
		  set source_connection_id=excluded.source_connection_id,
		      default_acl_group_id=excluded.default_acl_group_id
		returning id::text`, cfg.SpaceName, connID, defaultGroupID).Scan(&spaceID); err != nil {
		err = fmt.Errorf("ensure github space: %w", err)
	}
	return
}

func fileSourceURL(owner, repo, sha, filePath string) string {
	u := url.URL{Scheme: "https", Host: "github.com",
		Path: path.Join("/", owner, repo, "blob", sha, filePath)}
	return u.String()
}

func fileHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// upsertFile returns (created, updated, error). updated also means "reindexed
// because an earlier indexing attempt did not complete".
func (s *Syncer) upsertFile(ctx context.Context, cfg RepoConfig, connID, spaceID, ownerGroupID,
	defaultGroupID, readerGroupID string, commit CommitInfo, f File) (created, updated bool, err error,
) {
	seed := deriveMetadata(f.Path, f.Data, cfg)
	hash := fileHash(f.Data)
	srcURL := fileSourceURL(cfg.Owner, cfg.Repo, commit.SHA, f.Path)
	srcVersion := commit.SHA

	var id, curHash, indexedVersion, status string
	err = s.Store.Pool.QueryRow(ctx, `
		select id::text, coalesce(content_hash,''), coalesce(indexed_version,''), status
		from documents where source_connection_id=$1::uuid and external_id=$2`,
		connID, f.Path).Scan(&id, &curHash, &indexedVersion, &status)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, false, err
	}
	if err != nil { // new document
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
			        $8, $9, $10, $11, $12, $13,
			        'group', $14, $15, 'draft', 'inherit', 'evergreen', $16)`,
			id, spaceID, connID, f.Path, srcURL, srcVersion, commit.Date,
			seed.Title, seed.Summary, seed.DocType, nonNil(seed.Domain), nonNil(seed.Audience), nonNil(seed.AppliesTo),
			ownerGroupID, "github:"+cfg.Owner+"/"+cfg.Repo, hash); err != nil {
			return false, false, err
		}
		if _, err := tx.Exec(ctx, `
			insert into document_versions (doc_id, source_version, content_markdown, content_hash, created_by)
			values ($1::uuid, $2, $3, $4, $5)`, id, srcVersion, string(f.Data), hash,
			"github:"+cfg.Owner+"/"+cfg.Repo); err != nil {
			return false, false, err
		}
		if seed.Summary != "" {
			if _, err := tx.Exec(ctx, `
				update documents set summary_source='frontmatter' where id=$1::uuid`, id); err != nil {
				return false, false, err
			}
		}
		if err := s.setSourceACL(ctx, tx, id, readerGroupID, cfg.AllowedUsers); err != nil {
			return false, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return false, false, err
		}
		if len(seed.Tags) > 0 {
			if err := s.Store.SetDocumentTags(ctx, id, seed.Tags, "import", "github-sync"); err != nil {
				return false, false, fmt.Errorf("seed tags: %w", err)
			}
		}
		if err := s.Indexer.IndexDocument(ctx, id); err != nil {
			return false, false, fmt.Errorf("index new document: %w", err)
		}
		if err := s.Store.PublishNativeDocument(ctx, id, "github-sync"); err != nil {
			return false, false, fmt.Errorf("publish imported document: %w", err)
		}
		return true, false, nil
	}

	// Existing document: update source fields. Metadata/owner/visibility that
	// was edited in the control plane is intentionally not overwritten.
	needsReindex := curHash != hash || indexedVersion != srcVersion || status == "draft" || status == "source_deleted"
	if curHash != hash {
		if _, err := s.Store.Pool.Exec(ctx, `
			insert into document_versions (doc_id, source_version, content_markdown, content_hash, created_by)
			values ($1::uuid, $2, $3, $4, $5)`,
			id, srcVersion, string(f.Data), hash, "github:"+cfg.Owner+"/"+cfg.Repo); err != nil {
			return false, false, err
		}
	}
	if _, err := s.Store.Pool.Exec(ctx, `
		update documents set source_url=$2, source_version=$3, source_updated_at=$4,
		       title=$5, content_hash=$6, updated_at=now()
		where id=$1::uuid`, id, srcURL, srcVersion, commit.Date, seed.Title, hash); err != nil {
		return false, false, err
	}
	if err := s.setSourceACL(ctx, s.Store.Pool, id, readerGroupID, cfg.AllowedUsers); err != nil {
		return false, false, err
	}
	if status == "draft" && len(seed.Tags) > 0 {
		if err := s.Store.SetDocumentTags(ctx, id, seed.Tags, "import", "github-sync"); err != nil {
			return false, false, fmt.Errorf("seed tags: %w", err)
		}
	}
	if !needsReindex {
		return false, false, nil
	}
	if err := s.Indexer.IndexDocument(ctx, id); err != nil {
		return false, false, fmt.Errorf("reindex changed document: %w", err)
	}
	if status == "draft" {
		if err := s.Store.PublishNativeDocument(ctx, id, "github-sync"); err != nil {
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

type sqlExecer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func (s *Syncer) setSourceACL(ctx context.Context, q sqlExecer, docID, readerGroupID string, allowedUsers []string) error {
	// allow_all only when neither a reader group nor explicit users are set;
	// user-managed sources default AllowedUsers to the owner, so their
	// documents are never world-readable by accident.
	allowAll := readerGroupID == "" && len(allowedUsers) == 0
	groups := []string{}
	if readerGroupID != "" {
		groups = []string{readerGroupID}
	}
	if allowedUsers == nil {
		allowedUsers = []string{}
	}
	_, err := q.Exec(ctx, `
		insert into source_acl_snapshots
		  (doc_id, allow_all, allowed_users, allowed_groups, valid, computed_at, invalid_reason)
		values ($1::uuid, $2, $3::text[], $4::text[], true, now(), null)
		on conflict (doc_id) do update
		  set allow_all=excluded.allow_all, allowed_users=excluded.allowed_users,
		      allowed_groups=excluded.allowed_groups, valid=true,
		      computed_at=now(), invalid_reason=null`,
		docID, allowAll, allowedUsers, groups)
	return err
}

func (s *Syncer) markDeleted(ctx context.Context, connID string, current map[string]struct{}) (int, error) {
	rows, err := s.Store.Pool.Query(ctx, `
		select id::text, external_id from documents
		where source_connection_id=$1::uuid and status <> 'source_deleted'`, connID)
	if err != nil {
		return 0, err
	}
	type docRef struct{ id, path string }
	var gone []docRef
	for rows.Next() {
		var r docRef
		if err := rows.Scan(&r.id, &r.path); err != nil {
			rows.Close()
			return 0, err
		}
		if _, ok := current[r.path]; !ok {
			gone = append(gone, r)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for _, g := range gone {
		if _, err := s.Store.Pool.Exec(ctx, `update documents set status='source_deleted', updated_at=now() where id=$1::uuid`, g.id); err != nil {
			return 0, err
		}
		if _, err := s.Store.Pool.Exec(ctx, `delete from chunks where doc_id=$1::uuid`, g.id); err != nil {
			return 0, err
		}
	}
	return len(gone), nil
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
