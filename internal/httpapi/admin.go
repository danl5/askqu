package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/domain"
	"teamkb/internal/githubsource"
	"teamkb/internal/store"
)

func (s *Server) handleDeleteDoc(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	id := r.PathValue("id")
	access, _, err := s.Store.GetDocumentAccess(r.Context(), id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	if !domain.CanManage(p, access) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	rec, err := s.Store.GetDocument(r.Context(), id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	if rec.SourceConnectionID != s.Bootstrap.NativeConnectionID {
		writeError(w, http.StatusConflict, "imported_source",
			"imported documents are managed by their source; use lifecycle status or remove the source file")
		return
	}
	err = s.Store.DeleteNativeDocument(r.Context(), id, string(p.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	if errors.Is(err, store.ErrNotNativeDocument) {
		writeError(w, http.StatusConflict, "imported_source", err.Error())
		return
	}
	if err != nil {
		s.serverError(w, "delete document", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminSources(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	sources, err := s.Store.ListGitHubSourceStatuses(r.Context())
	if err != nil {
		s.serverError(w, "list sources", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sources": sources, "can_sync": s.GitHubSync != nil && len(sources) > 0,
		"token_configured": s.GitHubTokenConfigured,
	})
}

type githubSourceRequest struct {
	RepoURL      string                     `json:"repo_url,omitempty"`
	Owner        string                     `json:"owner"`
	Repo         string                     `json:"repo"`
	Branch       string                     `json:"branch"`
	SpaceName    string                     `json:"space_name"`
	Domain       string                     `json:"domain"`
	OwnerGroup   string                     `json:"owner_group"`
	DefaultGroup string                     `json:"default_group"`
	ReaderGroup  string                     `json:"reader_group"`
	Include      []string                   `json:"include"`
	Exclude      []string                   `json:"exclude"`
	DefaultTags  []string                   `json:"default_tags"`
	PathTagRules []githubsource.PathTagRule `json:"path_tag_rules"`
}

func parseGitHubRepoReference(raw string) (string, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", false
	}
	if !strings.Contains(s, "://") {
		parts := strings.Split(strings.Trim(s, "/"), "/")
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			return parts[0], strings.TrimSuffix(parts[1], ".git"), true
		}
		return "", "", false
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], strings.TrimSuffix(parts[1], ".git"), true
}

func (s *Server) handleAdminSaveGitHubSource(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	var req githubSourceRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	owner, repo := strings.TrimSpace(req.Owner), strings.TrimSpace(req.Repo)
	if req.RepoURL != "" && (owner == "" || repo == "") {
		parsedOwner, parsedRepo, ok := parseGitHubRepoReference(req.RepoURL)
		if !ok {
			writeError(w, http.StatusBadRequest, "bad_repo_url", "repo_url must be a github.com repository URL or owner/repo")
			return
		}
		if owner == "" {
			owner = parsedOwner
		}
		if repo == "" {
			repo = parsedRepo
		}
	}
	cfg := githubsource.RepoConfig{
		Owner: owner, Repo: repo, Branch: strings.TrimSpace(req.Branch),
		SpaceName: strings.TrimSpace(req.SpaceName), Domain: strings.TrimSpace(req.Domain),
		OwnerGroup: strings.TrimSpace(req.OwnerGroup), DefaultGroup: strings.TrimSpace(req.DefaultGroup),
		ReaderGroup: strings.TrimSpace(req.ReaderGroup), Include: req.Include, Exclude: req.Exclude,
		DefaultTags: req.DefaultTags, PathTagRules: req.PathTagRules,
	}
	if err := cfg.Normalize(); err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	for _, group := range []string{cfg.OwnerGroup, cfg.DefaultGroup, cfg.ReaderGroup} {
		if group == "" {
			continue
		}
		if _, err := s.Store.EnsureGroup(r.Context(), group, "GitHub source group"); err != nil {
			s.serverError(w, "ensure source group", err)
			return
		}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		s.serverError(w, "encode source config", err)
		return
	}
	id, err := s.Store.UpsertGitHubSource(r.Context(), cfg.Owner+"/"+cfg.Repo, raw)
	if err != nil {
		s.serverError(w, "save GitHub source", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source_id": id, "display_name": cfg.Owner + "/" + cfg.Repo,
	})
}

func (s *Server) handleAdminSync(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	if s.GitHubSync == nil {
		writeError(w, http.StatusBadRequest, "github_not_configured", "no GitHub repos are configured")
		return
	}
	// A sync must outlive the HTTP request: a client disconnect must not
	// interrupt it halfway through a repo (pilot finding, P1).
	results := s.GitHubSync(context.WithoutCancel(r.Context()))
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

type reindexRequest struct {
	DocID string `json:"doc_id"`
}

func (s *Server) handleAdminReindex(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	if s.Indexer == nil {
		writeError(w, http.StatusServiceUnavailable, "indexer_unavailable", "indexer is not configured")
		return
	}
	var req reindexRequest
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &req) {
			return
		}
	}
	if req.DocID != "" {
		if err := s.Indexer.IndexDocument(r.Context(), req.DocID); err != nil {
			writeError(w, http.StatusBadRequest, "reindex_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"reindexed": 1, "failed": 0})
		return
	}
	rows, err := s.Store.Pool.Query(r.Context(), `
		select id::text from documents where status <> 'source_deleted' order by id`)
	if err != nil {
		s.serverError(w, "list documents for reindex", err)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			s.serverError(w, "scan documents for reindex", err)
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		s.serverError(w, "list documents for reindex", err)
		return
	}
	// Same lifecycle rule as sync: a full reindex must not die with the
	// client connection.
	s.reindexIDs(context.WithoutCancel(r.Context()), ids, w)
}

func (s *Server) reindexIDs(ctx context.Context, ids []string, w http.ResponseWriter) {
	var errs []string
	for _, id := range ids {
		if err := s.Indexer.IndexDocument(ctx, id); err != nil {
			errs = append(errs, id+": "+err.Error())
		}
	}
	failed := len(errs)
	sample := errs
	if len(sample) > 20 {
		sample = sample[:20]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reindexed": len(ids) - failed, "failed": failed, "errors": sample,
	})
}

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	users, err := s.Store.ListAdminUsers(r.Context())
	if err != nil {
		s.serverError(w, "list users", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleAdminListGroups(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	groups, err := s.Store.ListAdminGroups(r.Context())
	if err != nil {
		s.serverError(w, "list groups", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

type adminGroupRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Server) handleAdminCreateGroup(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	var req adminGroupRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len([]rune(req.Name)) > 80 {
		writeError(w, http.StatusBadRequest, "bad_group", "group name is required and at most 80 characters")
		return
	}
	id, err := s.Store.EnsureGroup(r.Context(), req.Name, strings.TrimSpace(req.Description))
	if err != nil {
		s.serverError(w, "create group", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"group": store.AdminGroupInfo{ID: id, Name: req.Name, Description: strings.TrimSpace(req.Description), Members: []string{}},
	})
}

type adminGroupMemberRequest struct {
	UserID string `json:"user_id"`
}

func (s *Server) handleAdminAddGroupMember(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	groupID := r.PathValue("id")
	var req adminGroupMemberRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.UserID = strings.TrimSpace(req.UserID)
	if req.UserID == "" {
		writeError(w, http.StatusBadRequest, "bad_member", "user_id is required")
		return
	}
	ok, err := s.Store.GroupExists(r.Context(), groupID)
	if err != nil {
		s.serverError(w, "check group", err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "group_not_found", "group not found")
		return
	}
	ok, err = s.Store.UserExists(r.Context(), req.UserID)
	if err != nil {
		s.serverError(w, "check user", err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "user_not_found", "user does not exist or is inactive")
		return
	}
	if err := s.Store.AddUserToKBGroupByID(r.Context(), groupID, req.UserID); err != nil {
		s.serverError(w, "add group member", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAdminRemoveGroupMember(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	groupID, userID := r.PathValue("id"), r.PathValue("userID")
	err := s.Store.RemoveUserFromKBGroupGuarded(r.Context(), groupID, userID)
	if errors.Is(err, store.ErrLastAdmin) {
		writeError(w, http.StatusConflict, "last_admin", "cannot remove the last platform admin")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "member_not_found", "group membership not found")
		return
	}
	if err != nil {
		s.serverError(w, "remove group member", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
