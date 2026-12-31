package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/confluencesource"
	"teamkb/internal/domain"
	"teamkb/internal/githubsource"
	"teamkb/internal/store"
)

// User-managed sources (docs/source-management.md). Three permission tiers:
// manage = owner + admin; discover = every authenticated user sees
// name/description/owner only; read content = shared via reader_group /
// allowed_users (or allow_all sources).

func canManageSource(p domain.Principal, src *store.Source) bool {
	return p.IsAdmin || (src.OwnerUserID != nil && *src.OwnerUserID == string(p.ID))
}

// sourceReadable mirrors the syncer's ACL snapshot rule: allow_all when no
// reader group and no allowed users are configured.
func (s *Server) sourceReadable(ctx context.Context, p domain.Principal, sw store.SourceWithStats) bool {
	if p.IsAdmin {
		return true
	}
	var readerGroup string
	var allowedUsers []string
	switch sw.Kind {
	case "github":
		var cfg githubsource.RepoConfig
		if err := json.Unmarshal(sw.Config, &cfg); err != nil {
			return false
		}
		readerGroup, allowedUsers = cfg.ReaderGroup, cfg.AllowedUsers
	case "push":
		var cfg pushSourceConfig
		if err := json.Unmarshal(sw.Config, &cfg); err != nil {
			return false
		}
		readerGroup, allowedUsers = cfg.ReaderGroup, cfg.AllowedUsers
	case "confluence":
		var cfg confluencesource.SpaceConfig
		if err := json.Unmarshal(sw.Config, &cfg); err != nil {
			return false
		}
		readerGroup, allowedUsers = cfg.ReaderGroup, cfg.AllowedUsers
	default:
		return false
	}
	for _, u := range allowedUsers {
		if u == string(p.ID) {
			return true
		}
	}
	if readerGroup != "" {
		if gid, err := s.Store.GroupIDByName(ctx, readerGroup); err == nil && p.HasGroup(domain.GroupID(gid)) {
			return true
		}
		return false
	}
	return len(allowedUsers) == 0 // allow_all
}

type discoverSource struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	DisplayName string  `json:"display_name"`
	Description string  `json:"description"`
	OwnerUserID *string `json:"owner_user_id,omitempty"`
	Status      string  `json:"status"`
}

func (s *Server) handleListSources(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	all, err := s.Store.ListSourcesWithStats(r.Context())
	if err != nil {
		s.serverError(w, "list sources", err)
		return
	}
	managed := make([]store.SourceWithStats, 0)
	shared := make([]store.SourceWithStats, 0)
	discover := make([]discoverSource, 0)
	for _, sw := range all {
		if sw.Kind == "native" {
			continue // the built-in KB-native connection is not a user source
		}
		isManaged := p.IsAdmin || (sw.OwnerUserID != nil && *sw.OwnerUserID == string(p.ID))
		switch {
		case isManaged:
			managed = append(managed, sw)
		case s.sourceReadable(r.Context(), p, sw):
			shared = append(shared, sw)
		default:
			discover = append(discover, discoverSource{
				ID: sw.ID, Kind: sw.Kind, DisplayName: sw.DisplayName,
				Description: sw.Description, OwnerUserID: sw.OwnerUserID, Status: sw.Status,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"managed": managed, "shared": shared, "discover": discover,
		"secrets_enabled":  s.Secrets != nil,
		"token_configured": s.GitHubTokenConfigured,
	})
}

type gitHubSourceWriteRequest struct {
	RepoURL      string                     `json:"repo_url,omitempty"`
	Owner        string                     `json:"owner"`
	Repo         string                     `json:"repo"`
	Branch       string                     `json:"branch"`
	Description  string                     `json:"description"`
	SpaceName    string                     `json:"space_name"`
	Domain       string                     `json:"domain"`
	OwnerGroup   string                     `json:"owner_group"`
	DefaultGroup string                     `json:"default_group"`
	ReaderGroup  string                     `json:"reader_group"`
	AllowedUsers []string                   `json:"allowed_users"`
	Include      []string                   `json:"include"`
	Exclude      []string                   `json:"exclude"`
	DefaultTags  []string                   `json:"default_tags"`
	PathTagRules []githubsource.PathTagRule `json:"path_tag_rules"`
	Token        string                     `json:"token,omitempty"` // optional per-source PAT, write-only
}

// buildSourceConfig validates and normalizes a create/update request. The
// caller's defaults apply on create (owner-only reading, per-user owner
// group); on update the request carries the full desired config.
func (s *Server) buildSourceConfig(ctx context.Context, p domain.Principal, req *gitHubSourceWriteRequest, create bool) (githubsource.RepoConfig, error) {
	owner, repo := strings.TrimSpace(req.Owner), strings.TrimSpace(req.Repo)
	if req.RepoURL != "" && (owner == "" || repo == "") {
		po, pr, ok := parseGitHubRepoReference(req.RepoURL)
		if !ok {
			return githubsource.RepoConfig{}, errors.New("repo_url must be a github.com repository URL or owner/repo")
		}
		if owner == "" {
			owner = po
		}
		if repo == "" {
			repo = pr
		}
	}
	cfg := githubsource.RepoConfig{
		Owner: owner, Repo: repo, Branch: strings.TrimSpace(req.Branch),
		SpaceName: strings.TrimSpace(req.SpaceName), Domain: strings.TrimSpace(req.Domain),
		OwnerGroup: strings.TrimSpace(req.OwnerGroup), DefaultGroup: strings.TrimSpace(req.DefaultGroup),
		ReaderGroup: strings.TrimSpace(req.ReaderGroup), AllowedUsers: req.AllowedUsers,
		Include: req.Include, Exclude: req.Exclude,
		DefaultTags: req.DefaultTags, PathTagRules: req.PathTagRules,
	}
	if create && cfg.OwnerGroup == "" {
		// Documents need a KBGroup owner; a per-user group keeps user sources
		// inside the existing ownership machinery.
		cfg.OwnerGroup = "user:" + string(p.ID)
	}
	if err := cfg.Normalize(); err != nil {
		return githubsource.RepoConfig{}, err
	}
	rg, au, err := s.sharingDefaults(ctx, p, cfg.ReaderGroup, cfg.AllowedUsers)
	if err != nil {
		return githubsource.RepoConfig{}, err
	}
	cfg.ReaderGroup, cfg.AllowedUsers = rg, au
	return cfg, nil
}

// sharingDefaults applies the user-source sharing rules: with no reader
// group and no explicit users the source is readable by its owner only, and
// a non-admin may only share to a group they belong to.
func (s *Server) sharingDefaults(ctx context.Context, p domain.Principal,
	readerGroup string, allowedUsers []string,
) (string, []string, error) {
	if readerGroup == "" && len(allowedUsers) == 0 {
		allowedUsers = []string{string(p.ID)}
	}
	if readerGroup != "" && !p.IsAdmin {
		gid, err := s.Store.GroupIDByName(ctx, readerGroup)
		if err != nil {
			return "", nil, errors.New("reader_group is not a known group")
		}
		if !p.HasGroup(domain.GroupID(gid)) {
			return "", nil, errors.New("reader_group must be a group you belong to")
		}
	}
	return readerGroup, allowedUsers, nil
}

func (s *Server) ensureConfigGroups(ctx context.Context, ownerGroup, defaultGroup, readerGroup, creatorID string) error {
	for _, group := range []string{ownerGroup, defaultGroup, readerGroup} {
		if group == "" {
			continue
		}
		gid, err := s.Store.EnsureGroup(ctx, group, "source group")
		if err != nil {
			return err
		}
		// Keep the per-user owner group membership implicit and current.
		if group == "user:"+creatorID {
			if err := s.Store.AddUserToKBGroupByID(ctx, gid, creatorID); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkSourceQuota enforces MaxSourcesPerUser on source creation. Admins are
// exempt: the quota exists so one user cannot saturate the pipeline.
func (s *Server) checkSourceQuota(w http.ResponseWriter, r *http.Request, p domain.Principal) bool {
	if p.IsAdmin || s.MaxSourcesPerUser <= 0 {
		return true
	}
	n, err := s.Store.CountSourcesByOwner(r.Context(), string(p.ID))
	if err != nil {
		s.serverError(w, "count user sources", err)
		return false
	}
	if n >= s.MaxSourcesPerUser {
		writeError(w, http.StatusTooManyRequests, "quota_exceeded",
			fmt.Sprintf("source quota reached (%d); delete a source or ask an admin to raise KB_MAX_SOURCES_PER_USER", s.MaxSourcesPerUser))
		return false
	}
	return true
}

func (s *Server) handleCreateGitHubSource(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	var req gitHubSourceWriteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !s.checkSourceQuota(w, r, p) {
		return
	}
	cfg, err := s.buildSourceConfig(r.Context(), p, &req, true)
	if err != nil {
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
	displayName := cfg.Owner + "/" + cfg.Repo
	// The user API always assigns the caller as owner; system (globally
	// owned) sources stay with the admin console.
	ownerID := string(p.ID)
	id, revived, err := s.Store.CreateSource(r.Context(), "github", displayName,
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
	if strings.TrimSpace(req.Token) != "" {
		if err := s.storeSourceSecret(r.Context(), id, "github_pat", req.Token); err != nil {
			s.serverError(w, "store source credential", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source_id": id, "display_name": displayName, "revived": revived,
	})
}

func (s *Server) loadManageableSource(w http.ResponseWriter, r *http.Request, p domain.Principal) *store.Source {
	id := r.PathValue("id")
	src, err := s.Store.GetSource(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "source not found")
		return nil
	}
	if err != nil {
		s.serverError(w, "load source", err)
		return nil
	}
	if !canManageSource(p, src) {
		writeError(w, http.StatusForbidden, "forbidden", "only the source owner or an admin can manage this source")
		return nil
	}
	return src
}

func (s *Server) handleUpdateSource(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	src := s.loadManageableSource(w, r, p)
	if src == nil {
		return
	}
	switch src.Kind {
	case "github":
		s.updateGitHubSource(w, r, p, src)
	case "push":
		s.updatePushSource(w, r, p, src)
	case "confluence":
		s.updateConfluenceSource(w, r, p, src)
	default:
		writeError(w, http.StatusBadRequest, "bad_kind", "this source kind is not editable")
	}
}

func (s *Server) updateGitHubSource(w http.ResponseWriter, r *http.Request, p domain.Principal, src *store.Source) {
	var req gitHubSourceWriteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.OwnerGroup) == "" {
		// owner_group is ownership machinery (user:<id> for user sources), not
		// something the editor should have to echo back; inherit it.
		var prev githubsource.RepoConfig
		if err := json.Unmarshal(src.Config, &prev); err == nil {
			req.OwnerGroup = prev.OwnerGroup
		}
	}
	cfg, err := s.buildSourceConfig(r.Context(), p, &req, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	if cfg.Owner+"/"+cfg.Repo != src.DisplayName {
		writeError(w, http.StatusBadRequest, "bad_source", "repo identity cannot change; delete and re-create the source")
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

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	src := s.loadManageableSource(w, r, p)
	if src == nil {
		return
	}
	if err := s.Store.SoftDeleteSource(r.Context(), src.ID); err != nil {
		s.serverError(w, "delete source", err)
		return
	}
	// The credential must not outlive the source it unlocked.
	_ = s.Store.DeleteSourceSecret(r.Context(), src.ID)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": src.ID})
}

// handleSetSourceStatus pauses or resumes a source. Pausing stops syncing
// (the loaders skip paused sources) and push ingestion; retrieval of the
// already-imported documents keeps working.
func (s *Server) handleSetSourceStatus(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	src := s.loadManageableSource(w, r, p)
	if src == nil {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status != "active" && req.Status != "paused" {
		writeError(w, http.StatusBadRequest, "bad_status", "status must be active or paused")
		return
	}
	if err := s.Store.SetSourceStatus(r.Context(), src.ID, req.Status); err != nil {
		s.serverError(w, "set source status", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"source_id": src.ID, "status": req.Status})
}

func (s *Server) storeSourceSecret(ctx context.Context, sourceID, kind, value string) error {
	if s.Secrets == nil {
		return errors.New("per-source credentials are disabled: set KB_SECRET_KEY on the server")
	}
	blob, err := s.Secrets.Encrypt(value)
	if err != nil {
		return err
	}
	return s.Store.SetSourceSecret(ctx, sourceID, kind, blob)
}

func (s *Server) handleSetSourceSecret(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	src := s.loadManageableSource(w, r, p)
	if src == nil {
		return
	}
	var req struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Kind == "" {
		req.Kind = "github_pat"
	}
	if err := s.storeSourceSecret(r.Context(), src.ID, req.Kind, req.Value); err != nil {
		s.serverError(w, "store source credential", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"source_id": src.ID, "kind": req.Kind})
}

func (s *Server) handleDeleteSourceSecret(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	src := s.loadManageableSource(w, r, p)
	if src == nil {
		return
	}
	if err := s.Store.DeleteSourceSecret(r.Context(), src.ID); err != nil {
		s.serverError(w, "delete source credential", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"source_id": src.ID})
}

func (s *Server) handleSyncSource(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	src := s.loadManageableSource(w, r, p)
	if src == nil {
		return
	}
	if src.Status == "paused" {
		writeError(w, http.StatusConflict, "source_paused", "source is paused; resume it before syncing")
		return
	}
	// Sync outlives the request connection (pilot lesson: a disconnected
	// client must not abort an in-flight sync).
	ctx := context.WithoutCancel(r.Context())
	switch src.Kind {
	case "github":
		if s.GitHubSyncOne == nil {
			writeError(w, http.StatusServiceUnavailable, "sync_unavailable", "GitHub sync is not configured on this server")
			return
		}
		stats, err := s.GitHubSyncOne(ctx, src.ID)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"stats": stats, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"stats": stats})
	case "confluence":
		if s.ConfluenceSyncOne == nil {
			writeError(w, http.StatusServiceUnavailable, "sync_unavailable", "Confluence sync is not configured on this server")
			return
		}
		stats, err := s.ConfluenceSyncOne(ctx, src.ID)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"stats": stats, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"stats": stats})
	default:
		writeError(w, http.StatusBadRequest, "bad_kind", "this source kind cannot sync")
	}
}

func (s *Server) handleSourceRuns(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	id := r.PathValue("id")
	src, err := s.Store.GetSource(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "source not found")
		return
	}
	if err != nil {
		s.serverError(w, "load source", err)
		return
	}
	readable := canManageSource(p, src)
	if !readable {
		// Readers may inspect runs too; discover-only users may not.
		all, lerr := s.Store.ListSourcesWithStats(r.Context())
		if lerr != nil {
			s.serverError(w, "list sources", lerr)
			return
		}
		for _, sw := range all {
			if sw.ID == src.ID {
				readable = s.sourceReadable(r.Context(), p, sw)
				break
			}
		}
	}
	if !readable {
		writeError(w, http.StatusForbidden, "forbidden", "no access to this source")
		return
	}
	runs, err := s.Store.ListSyncRuns(r.Context(), src.ID, 50)
	if err != nil {
		s.serverError(w, "list sync runs", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}
