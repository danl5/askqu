// Package httpapi provides the control-plane JSON API and, in later phases,
// the MCP and UI HTTP surfaces. Every document endpoint authenticates a
// concrete principal and calls the shared authorization evaluator.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"teamkb/internal/confluencesource"
	"teamkb/internal/domain"
	"teamkb/internal/githubsource"
	"teamkb/internal/indexing"
	"teamkb/internal/retrieval"
	"teamkb/internal/secrets"
	"teamkb/internal/store"
	webui "teamkb/web"
)

type Server struct {
	Store     *store.Store
	Bootstrap store.BootstrapInfo
	// DevAuth enables a header-based development identity
	// (X-KB-Dev-User / X-KB-Dev-Admin). It must be false in production until
	// an Okta OIDC adapter is wired in.
	DevAuth    bool
	Logger     *slog.Logger
	Indexer    *indexing.Indexer
	Retrieval  *retrieval.Service
	MCPHandler http.Handler
	// GitHubSync triggers an immediate read-only sync when GitHub repos are
	// configured. It is nil otherwise (e.g. a native-only deployment).
	GitHubSync func(context.Context) []githubsource.SyncStats
	// GitHubSyncOne triggers an immediate sync of one source by id, resolving
	// its per-source credential when present. Nil when GitHub is not wired.
	GitHubSyncOne func(context.Context, string) (githubsource.SyncStats, error)
	// ConfluenceSyncOne is the Confluence counterpart of GitHubSyncOne.
	ConfluenceSyncOne func(context.Context, string) (confluencesource.SyncStats, error)
	// GitHubTokenConfigured reports whether a server-level read token is set.
	// Tokens are deliberately never stored in source_connections.config.
	GitHubTokenConfigured bool
	// GitHubWebhookSecret verifies X-Hub-Signature-256 on
	// POST /api/webhooks/github (KB_GITHUB_WEBHOOK_SECRET); empty = disabled.
	GitHubWebhookSecret string
	// Secrets encrypts per-source credentials (KB_SECRET_KEY); nil = disabled.
	Secrets *secrets.Cipher
	// MaxSourcesPerUser caps how many live sources one non-admin user may
	// own (KB_MAX_SOURCES_PER_USER); 0 = unlimited.
	MaxSourcesPerUser int
	// MaxDocsPerSource caps live documents per source at ingest/sync time
	// (KB_MAX_DOCUMENTS_PER_SOURCE); 0 = unlimited.
	MaxDocsPerSource int
	// Summary generation is optional; these describe the configured model
	// endpoint (the API key stays in the environment, never in the server).
	SummaryConfigured    bool
	SummaryModel         string
	SummaryPromptVersion string
}

func NewServer(st *store.Store, boot store.BootstrapInfo, devAuth bool, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{Store: st, Bootstrap: boot, DevAuth: devAuth, Logger: logger}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("POST /api/auth/login", s.handlePasswordLogin)
	mux.HandleFunc("POST /api/auth/change-password", s.withAuth(s.handleChangePassword))
	mux.HandleFunc("GET /api/me", s.withAuth(s.handleMe))
	mux.HandleFunc("GET /api/docs", s.withAuth(s.handleListDocs))
	mux.HandleFunc("POST /api/docs", s.withAuth(s.handleCreateNative))
	mux.HandleFunc("GET /api/docs/{id}", s.withAuth(s.handleGetDoc))
	mux.HandleFunc("PATCH /api/docs/{id}", s.withAuth(s.handleUpdateDoc))
	mux.HandleFunc("POST /api/docs/{id}/publish", s.withAuth(s.handlePublish))
	mux.HandleFunc("PUT /api/docs/{id}/visibility", s.withAuth(s.handleVisibility))
	mux.HandleFunc("POST /api/docs/{id}/owner", s.withAuth(s.handleTransferOwner))
	mux.HandleFunc("POST /api/docs/{id}/status", s.withAuth(s.handleSetLifecycle))
	mux.HandleFunc("POST /api/docs/{id}/review", s.withAuth(s.handleDocReview))
	mux.HandleFunc("POST /api/docs/{id}/tags/confirm", s.withAuth(s.handleConfirmTags))
	mux.HandleFunc("POST /api/docs/{id}/feedback", s.withAuth(s.handleDocFeedback))
	mux.HandleFunc("POST /api/feedback/{id}/resolve", s.withAuth(s.handleResolveFeedback))
	mux.HandleFunc("GET /api/workspace", s.withAuth(s.handleWorkspace))
	mux.HandleFunc("DELETE /api/docs/{id}", s.withAuth(s.handleDeleteDoc))
	mux.HandleFunc("GET /api/groups", s.withAuth(s.handleGroups))
	mux.HandleFunc("GET /api/tokens", s.withAuth(s.handleListTokens))
	mux.HandleFunc("POST /api/tokens", s.withAuth(s.handleCreateToken))
	mux.HandleFunc("DELETE /api/tokens/{id}", s.withAuth(s.handleRevokeToken))
	mux.HandleFunc("POST /api/admin/users", s.withAuth(s.handleAdminCreateUser))
	mux.HandleFunc("POST /api/admin/users/{id}/tokens", s.withAuth(s.handleAdminCreateToken))
	mux.HandleFunc("GET /api/admin/users", s.withAuth(s.handleAdminListUsers))
	mux.HandleFunc("GET /api/admin/groups", s.withAuth(s.handleAdminListGroups))
	mux.HandleFunc("POST /api/admin/groups", s.withAuth(s.handleAdminCreateGroup))
	mux.HandleFunc("POST /api/admin/groups/{id}/members", s.withAuth(s.handleAdminAddGroupMember))
	mux.HandleFunc("DELETE /api/admin/groups/{id}/members/{userID}", s.withAuth(s.handleAdminRemoveGroupMember))
	mux.HandleFunc("GET /api/admin/sources", s.withAuth(s.handleAdminSources))
	mux.HandleFunc("POST /api/admin/sync", s.withAuth(s.handleAdminSync))
	mux.HandleFunc("POST /api/admin/reindex", s.withAuth(s.handleAdminReindex))
	mux.HandleFunc("POST /api/admin/sources/github", s.withAuth(s.handleAdminSaveGitHubSource))
	// User-facing source management (docs/source-management.md P0).
	mux.HandleFunc("GET /api/sources", s.withAuth(s.handleListSources))
	mux.HandleFunc("POST /api/sources/github", s.withAuth(s.handleCreateGitHubSource))
	mux.HandleFunc("POST /api/sources/push", s.withAuth(s.handleCreatePushSource))
	mux.HandleFunc("POST /api/sources/confluence", s.withAuth(s.handleCreateConfluenceSource))
	mux.HandleFunc("POST /api/sources/{id}/ingest", s.withAuth(s.handleIngestPushDocument))
	mux.HandleFunc("PATCH /api/sources/{id}", s.withAuth(s.handleUpdateSource))
	mux.HandleFunc("DELETE /api/sources/{id}", s.withAuth(s.handleDeleteSource))
	mux.HandleFunc("PUT /api/sources/{id}/secret", s.withAuth(s.handleSetSourceSecret))
	mux.HandleFunc("DELETE /api/sources/{id}/secret", s.withAuth(s.handleDeleteSourceSecret))
	mux.HandleFunc("POST /api/sources/{id}/sync", s.withAuth(s.handleSyncSource))
	mux.HandleFunc("POST /api/sources/{id}/status", s.withAuth(s.handleSetSourceStatus))
	mux.HandleFunc("GET /api/sources/{id}/runs", s.withAuth(s.handleSourceRuns))
	mux.HandleFunc("POST /api/sources/{id}/access-requests", s.withAuth(s.handleCreateAccessRequest))
	mux.HandleFunc("POST /api/access-requests/{id}/approve", s.withAuth(s.handleApproveAccessRequest))
	mux.HandleFunc("POST /api/access-requests/{id}/deny", s.withAuth(s.handleDenyAccessRequest))
	mux.HandleFunc("DELETE /api/access-requests/{id}", s.withAuth(s.handleCancelAccessRequest))
	// GitHub push webhook: unauthenticated (HMAC signature is the credential).
	mux.HandleFunc("POST /api/webhooks/github", s.handleGitHubWebhook)
	mux.HandleFunc("GET /api/admin/quality", s.withAuth(s.handleAdminQuality))
	mux.HandleFunc("GET /api/admin/audit", s.withAuth(s.handleAdminAuditExport))
	mux.HandleFunc("GET /api/admin/summaries", s.withAuth(s.handleAdminSummaries))
	mux.HandleFunc("POST /api/admin/summaries/jobs", s.withAuth(s.handleAdminStartSummaryJob))
	mux.HandleFunc("GET /api/admin/summaries/jobs/{id}", s.withAuth(s.handleAdminGetSummaryJob))
	mux.HandleFunc("POST /api/admin/summaries/jobs/{id}/cancel", s.withAuth(s.handleAdminCancelSummaryJob))
	mux.HandleFunc("POST /api/admin/summaries/jobs/{id}/retry-failed", s.withAuth(s.handleAdminRetrySummaryJob))
	mux.HandleFunc("POST /api/search", s.withAuth(s.handleSearch))
	mux.HandleFunc("GET /api/search", s.withAuth(s.handleSearch))
	if s.MCPHandler != nil {
		mux.Handle("/mcp", s.MCPHandler)
	}
	mux.Handle("/", s.uiHandler())
	return mux
}

// uiHandler serves the embedded React SPA and falls back to index.html for
// client-side routes such as /docs/<id>. Unknown API paths are not rewritten
// to HTML (they remain 404s).
func (s *Server) uiHandler() http.Handler {
	sub, err := fs.Sub(webui.Dist, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		p := path.Clean(r.URL.Path)
		if p == "/api" || strings.HasPrefix(p, "/api/") || p == "/mcp" || strings.HasPrefix(p, "/mcp/") {
			http.NotFound(w, r)
			return
		}
		clean := strings.TrimPrefix(p, "/")
		if clean == "" {
			clean = "index.html"
		}
		if info, err := fs.Stat(sub, clean); err == nil && !info.IsDir() {
			if clean == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			files.ServeHTTP(w, r)
			return
		}
		// A missing asset with an extension is a 404, not the SPA shell.
		if path.Ext(clean) != "" {
			http.NotFound(w, r)
			return
		}
		clone := r.Clone(r.Context())
		clone.URL.Path = "/"
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, clone)
	})
}

var errUnauthenticated = errors.New("unauthenticated")

func (s *Server) withAuth(next func(http.ResponseWriter, *http.Request, domain.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := s.principal(r)
		if err != nil {
			if errors.Is(err, errUnauthenticated) {
				writeError(w, http.StatusUnauthorized, "unauthenticated", "a user identity is required")
			} else {
				s.Logger.Error("authenticate request", "err", err)
				writeError(w, http.StatusInternalServerError, "auth_failed", "could not resolve identity")
			}
			return
		}
		if p.MustChangePassword && !passwordChangeAllowed(r.URL.Path) {
			writeError(w, http.StatusForbidden, "password_change_required", "change the initial password before continuing")
			return
		}
		next(w, r, p)
	}
}

func passwordChangeAllowed(path string) bool {
	return path == "/api/me" || path == "/api/auth/change-password"
}

// principal resolves the caller. In development the header value is the user
// id; it is upserted into the local users table and added to all-employees
// on first use so a local instance is directly usable. This path is enabled
// ONLY when DevAuth is true (KB_DEV_AUTH=1).
func (s *Server) principal(r *http.Request) (domain.Principal, error) {
	ctx := r.Context()
	if raw := bearerToken(r); raw != "" {
		p, err := s.Store.ResolveAPIToken(ctx, raw)
		if err != nil {
			return domain.Principal{}, errUnauthenticated
		}
		return p, nil
	}
	if !s.DevAuth {
		return domain.Principal{}, errUnauthenticated
	}
	userID := strings.TrimSpace(r.Header.Get("X-KB-Dev-User"))
	if userID == "" || len(userID) > 200 {
		return domain.Principal{}, errUnauthenticated
	}
	email := userID
	if !strings.Contains(email, "@") {
		email = userID + "@dev.local"
	}
	if err := s.Store.UpsertUser(ctx, userID, email, userID); err != nil {
		return domain.Principal{}, err
	}
	if err := s.Store.AddUserToKBGroup(ctx, userID, "all-employees"); err != nil {
		return domain.Principal{}, err
	}
	if r.Header.Get("X-KB-Dev-Admin") == "1" {
		if err := s.Store.AddUserToKBGroup(ctx, userID, "kb-admins"); err != nil {
			return domain.Principal{}, err
		}
	}
	return s.Store.ResolvePrincipal(ctx, domain.UserID(userID))
}

func bearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now().UTC().Format(time.RFC3339)})
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, p domain.Principal) {
	groups := make([]string, len(p.GroupIDs))
	for i, g := range p.GroupIDs {
		groups[i] = string(g)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": string(p.ID), "email": p.Email, "group_ids": groups, "is_admin": p.IsAdmin,
		"must_change_password": p.MustChangePassword,
	})
}

func (s *Server) handleListDocs(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 || n > 500 {
			writeError(w, http.StatusBadRequest, "bad_limit", "limit must be between 1 and 500")
			return
		}
		limit = n
	}
	ctx := r.Context()
	recs, err := s.Store.ListDocuments(ctx, limit)
	if err != nil {
		s.serverError(w, "list documents", err)
		return
	}
	out := make([]store.DocumentRecord, 0, len(recs))
	for _, rec := range recs {
		access, src, err := s.Store.GetDocumentAccess(ctx, rec.ID)
		if err != nil {
			s.Logger.Error("list documents access", "doc", rec.ID, "err", err)
			continue
		}
		if domain.EvaluateRead(p, access, src).Allowed {
			out = append(out, rec)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": out, "count": len(out)})
}

type documentDetail struct {
	store.DocumentRecord
	ContentMarkdown    string     `json:"content_markdown,omitempty"`
	CurrentVersion     int64      `json:"current_version,omitempty"`
	CanManage          bool       `json:"can_manage"`
	IsNative           bool       `json:"is_native"`
	AllowedGroups      []string   `json:"allowed_groups,omitempty"`
	AllowedUsers       []string   `json:"allowed_users,omitempty"`
	SpaceDefaultGroups []string   `json:"space_default_groups,omitempty"`
	ReviewedAt         *time.Time `json:"reviewed_at,omitempty"`
	ReviewDueAt        *time.Time `json:"review_due_at,omitempty"`
}

func (s *Server) loadDocumentDetail(ctx context.Context, p domain.Principal, id string) (documentDetail, error) {
	var detail documentDetail
	rec, err := s.Store.AuthorizeGet(ctx, p, id)
	if err != nil {
		return detail, err
	}
	detail = documentDetail{DocumentRecord: rec}
	detail.IsNative = rec.SourceConnectionID == s.Bootstrap.NativeConnectionID
	if v, err := s.Store.LatestVersion(ctx, id); err == nil {
		detail.ContentMarkdown = v.ContentMarkdown
		detail.CurrentVersion = v.ID
	} else if !errors.Is(err, store.ErrNoRows) {
		return detail, err
	}
	if reviewedAt, reviewDueAt, err := s.Store.DocumentReviewState(ctx, id); err == nil {
		detail.ReviewedAt, detail.ReviewDueAt = reviewedAt, reviewDueAt
	} else if !errors.Is(err, store.ErrNoRows) {
		return detail, err
	}
	if access, _, err := s.Store.GetDocumentAccess(ctx, id); err == nil {
		detail.CanManage = domain.CanManage(p, access)
		if detail.CanManage {
			for _, g := range access.DocumentACL {
				switch g.Kind {
				case domain.SubjectGroup:
					detail.AllowedGroups = append(detail.AllowedGroups, g.ID)
				case domain.SubjectUser:
					detail.AllowedUsers = append(detail.AllowedUsers, g.ID)
				}
			}
			for _, g := range access.SpaceDefaultACL {
				if g.Kind == domain.SubjectGroup {
					detail.SpaceDefaultGroups = append(detail.SpaceDefaultGroups, g.ID)
				}
			}
		}
	} else {
		return detail, err
	}
	return detail, nil
}

func (s *Server) handleGetDoc(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	detail, err := s.loadDocumentDetail(r.Context(), p, r.PathValue("id"))
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": detail})
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request, _ domain.Principal) {
	groups, err := s.Store.ListGroups(r.Context())
	if err != nil {
		s.serverError(w, "list groups", err)
		return
	}
	if groups == nil {
		groups = []store.KBGroupInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

type transferOwnerRequest struct {
	OwnerType string `json:"owner_type"`
	OwnerID   string `json:"owner_id"`
}

func (s *Server) handleTransferOwner(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	var req transferOwnerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.OwnerType != "group" && req.OwnerType != "user" {
		writeError(w, http.StatusBadRequest, "bad_owner", "owner_type must be group or user")
		return
	}
	if req.OwnerID == "" {
		writeError(w, http.StatusBadRequest, "bad_owner", "owner_id is required")
		return
	}
	if req.OwnerType == "group" {
		ok, err := s.Store.GroupExists(ctx, req.OwnerID)
		if err != nil {
			s.serverError(w, "check owner group", err)
			return
		}
		if !ok {
			writeError(w, http.StatusBadRequest, "unknown_owner_group", "owner group does not exist")
			return
		}
	} else {
		ok, err := s.Store.UserExists(ctx, req.OwnerID)
		if err != nil {
			s.serverError(w, "check owner user", err)
			return
		}
		if !ok {
			writeError(w, http.StatusBadRequest, "unknown_owner_user", "owner user does not exist")
			return
		}
	}
	access, _, err := s.Store.GetDocumentAccess(ctx, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	if !domain.CanManage(p, access) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	if err := s.Store.TransferOwner(ctx, id, req.OwnerType, req.OwnerID, string(p.ID)); err != nil {
		if errors.Is(err, store.ErrInvalidOwner) {
			writeError(w, http.StatusBadRequest, "invalid_owner", "invalid owner")
			return
		}
		s.serverError(w, "transfer owner", err)
		return
	}
	detail, err := s.loadDocumentDetail(ctx, p, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": detail})
}

type lifecycleRequest struct {
	Status       string `json:"status"`
	SupersededBy string `json:"superseded_by"`
}

func (s *Server) handleSetLifecycle(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	var req lifecycleRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	access, _, err := s.Store.GetDocumentAccess(ctx, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	if !domain.CanManage(p, access) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	if err := s.Store.SetLifecycle(ctx, id, req.Status, req.SupersededBy, string(p.ID)); err != nil {
		if errors.Is(err, store.ErrInvalidTransition) {
			writeError(w, http.StatusConflict, "invalid_transition", err.Error())
			return
		}
		s.serverError(w, "set lifecycle", err)
		return
	}
	detail, err := s.loadDocumentDetail(ctx, p, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": detail})
}

type createTokenRequest struct {
	Name          string `json:"name"`
	ExpiresInDays int    `json:"expires_in_days"`
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	tokens, err := s.Store.ListAPITokens(r.Context(), string(p.ID))
	if err != nil {
		s.serverError(w, "list API tokens", err)
		return
	}
	if tokens == nil {
		tokens = []store.APITokenInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	var req createTokenRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	raw, info, err := s.Store.CreateAPIToken(r.Context(), string(p.ID), req.Name, req.ExpiresInDays)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_token_request", err.Error())
		return
	}
	// The raw token is returned exactly once; only its hash is stored.
	writeJSON(w, http.StatusCreated, map[string]any{"token": raw, "api_token": info})
}

type adminCreateUserRequest struct {
	ID          string   `json:"id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Groups      []string `json:"groups"`
	IsAdmin     bool     `json:"is_admin"`
}

func (s *Server) requireAdmin(w http.ResponseWriter, p domain.Principal) bool {
	if !p.IsAdmin {
		writeError(w, http.StatusForbidden, "admin_required", "platform admin role is required")
		return false
	}
	return true
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	var req adminCreateUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Email = strings.TrimSpace(req.Email)
	if req.ID == "" || req.Email == "" {
		writeError(w, http.StatusBadRequest, "bad_user", "id and email are required")
		return
	}
	if err := s.Store.UpsertUser(r.Context(), req.ID, req.Email, req.DisplayName); err != nil {
		s.serverError(w, "upsert user", err)
		return
	}
	if err := s.Store.AddUserToKBGroup(r.Context(), req.ID, "all-employees"); err != nil {
		s.serverError(w, "add user group", err)
		return
	}
	if req.IsAdmin {
		if err := s.Store.AddUserToKBGroup(r.Context(), req.ID, "kb-admins"); err != nil {
			s.serverError(w, "add admin group", err)
			return
		}
	}
	for _, g := range req.Groups {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if _, err := s.Store.EnsureGroup(r.Context(), g, "group created by admin"); err != nil {
			s.serverError(w, "ensure group", err)
			return
		}
		if err := s.Store.AddUserToKBGroup(r.Context(), req.ID, g); err != nil {
			s.serverError(w, "add user to group", err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"user": map[string]any{"id": req.ID, "email": req.Email, "is_admin": req.IsAdmin, "groups": req.Groups},
	})
}

func (s *Server) handleAdminCreateToken(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	userID := r.PathValue("id")
	var req createTokenRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	exists, err := s.Store.UserExists(r.Context(), userID)
	if err != nil {
		s.serverError(w, "check user", err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "user_not_found", "user does not exist or is inactive")
		return
	}
	raw, info, err := s.Store.CreateAPIToken(r.Context(), userID, req.Name, req.ExpiresInDays)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_token_request", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": raw, "api_token": info})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	err := s.Store.RevokeAPIToken(r.Context(), string(p.ID), r.PathValue("id"))
	if errors.Is(err, store.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "token not found")
		return
	}
	if err != nil {
		s.serverError(w, "revoke API token", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type updateDocRequest struct {
	Title           *string   `json:"title"`
	Summary         *string   `json:"summary"`
	DocType         *string   `json:"doc_type"`
	Domain          *[]string `json:"domain"`
	Audience        *[]string `json:"audience"`
	AppliesTo       *[]string `json:"applies_to"`
	Tags            *[]string `json:"tags"`
	ContentMarkdown *string   `json:"content_markdown"`
	LockVersion     int       `json:"lock_version"`
}

func (s *Server) handleUpdateDoc(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	var req updateDocRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" || len(t) > 300 {
			writeError(w, http.StatusBadRequest, "bad_title", "title must be non-empty and at most 300 bytes")
			return
		}
		req.Title = &t
	}
	if req.DocType != nil {
		if !knownDocTypes[*req.DocType] {
			writeError(w, http.StatusBadRequest, "bad_doc_type", "unsupported doc_type")
			return
		}
	}
	if req.ContentMarkdown != nil && len(*req.ContentMarkdown) > 1<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, "content_too_large", "content_markdown is limited to 1 MiB")
		return
	}
	rec, err := s.Store.GetDocument(ctx, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	access, _, err := s.Store.GetDocumentAccess(ctx, id)
	if err != nil {
		s.serverError(w, "load document access", err)
		return
	}
	if !domain.CanManage(p, access) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	isNative := rec.SourceConnectionID == s.Bootstrap.NativeConnectionID
	if !isNative && (req.ContentMarkdown != nil || req.Title != nil) {
		writeError(w, http.StatusBadRequest, "imported_source_immutable",
			"content and title of an imported document must be edited in its source system")
		return
	}
	if req.LockVersion <= 0 {
		writeError(w, http.StatusBadRequest, "missing_lock_version", "lock_version is required")
		return
	}
	if err := s.Store.UpdateDocument(ctx, id, store.UpdateDocumentInput{
		Title: req.Title, Summary: req.Summary, DocType: req.DocType,
		Domain: req.Domain, Audience: req.Audience, AppliesTo: req.AppliesTo,
		ContentMarkdown: req.ContentMarkdown, LockVersion: req.LockVersion, Actor: string(p.ID),
	}); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, "version_conflict", "document changed; reload it and try again")
			return
		}
		s.serverError(w, "update document", err)
		return
	}
	if req.Tags != nil {
		if err := s.Store.SetDocumentTags(ctx, id, *req.Tags, "human", string(p.ID)); err != nil {
			s.serverError(w, "update document tags", err)
			return
		}
	}
	if s.Indexer != nil {
		if err := s.Indexer.IndexDocument(ctx, id); err != nil {
			s.serverError(w, "reindex updated document", err)
			return
		}
	}
	detail, err := s.loadDocumentDetail(ctx, p, id)
	if err != nil {
		s.serverError(w, "reload document", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": detail})
}

type createNativeRequest struct {
	Title           string   `json:"title"`
	Summary         string   `json:"summary"`
	DocType         string   `json:"doc_type"`
	ContentMarkdown string   `json:"content_markdown"`
	Domain          []string `json:"domain"`
	Audience        []string `json:"audience"`
	AppliesTo       []string `json:"applies_to"`
	Tags            []string `json:"tags"`
	OwnerType       string   `json:"owner_type"`
	OwnerID         string   `json:"owner_id"`
}

var knownDocTypes = map[string]bool{
	"reference": true, "howto": true, "runbook": true, "adr": true,
	"faq": true, "postmortem": true, "note": true,
}

func (s *Server) handleCreateNative(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	var req createNativeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len(req.Title) > 300 {
		writeError(w, http.StatusBadRequest, "bad_title", "title is required and must be at most 300 bytes")
		return
	}
	if req.DocType == "" {
		req.DocType = "note"
	}
	if !knownDocTypes[req.DocType] {
		writeError(w, http.StatusBadRequest, "bad_doc_type", "unsupported doc_type")
		return
	}
	if len(req.ContentMarkdown) > 1<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, "content_too_large", "content_markdown is limited to 1 MiB")
		return
	}

	ownerType, ownerID := req.OwnerType, req.OwnerID
	if (ownerType == "") != (ownerID == "") {
		writeError(w, http.StatusBadRequest, "bad_owner", "owner_type and owner_id must be supplied together")
		return
	}
	if ownerType == "" {
		kind, id, err := s.Store.DefaultOwner(r.Context(), p)
		if err != nil {
			s.serverError(w, "resolve default owner", err)
			return
		}
		ownerType, ownerID = string(kind), id
	} else if !p.IsAdmin {
		switch ownerType {
		case "group":
			if !p.HasGroup(domain.GroupID(ownerID)) {
				writeError(w, http.StatusForbidden, "owner_group_not_member", "you can only assign a group you belong to")
				return
			}
		case "user":
			if ownerID != string(p.ID) {
				writeError(w, http.StatusForbidden, "owner_user_not_self", "you can only assign yourself as owner")
				return
			}
		default:
			writeError(w, http.StatusBadRequest, "bad_owner", "owner_type must be user or group")
			return
		}
	}
	if ownerType == "group" {
		exists, err := s.Store.GroupExists(r.Context(), ownerID)
		if err != nil {
			s.serverError(w, "check owner group", err)
			return
		}
		if !exists {
			writeError(w, http.StatusBadRequest, "unknown_owner_group", "owner group does not exist")
			return
		}
	}
	if ownerType != "group" && ownerType != "user" {
		writeError(w, http.StatusBadRequest, "bad_owner", "owner_type must be user or group")
		return
	}

	rec, _, err := s.Store.CreateNativeDocument(r.Context(), store.CreateNativeInput{
		SpaceID: s.Bootstrap.NativeSpaceID, SourceConnectionID: s.Bootstrap.NativeConnectionID,
		Title: req.Title, Summary: req.Summary, DocType: req.DocType,
		ContentMarkdown: req.ContentMarkdown, Domain: req.Domain, Audience: req.Audience,
		AppliesTo: req.AppliesTo, OwnerType: ownerType, OwnerID: ownerID,
		Creator: string(p.ID), ActorAgent: "",
	})
	if err != nil {
		s.serverError(w, "create native document", err)
		return
	}
	if len(req.Tags) > 0 {
		if err := s.Store.SetDocumentTags(r.Context(), rec.ID, req.Tags, "human", string(p.ID)); err != nil {
			s.serverError(w, "set document tags", err)
			return
		}
		if reloaded, lerr := s.Store.GetDocument(r.Context(), rec.ID); lerr == nil {
			rec = reloaded
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"document": rec})
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	rec, err := s.Store.GetDocument(ctx, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	access, _, err := s.Store.GetDocumentAccess(ctx, id)
	if err != nil {
		s.serverError(w, "load document access", err)
		return
	}
	if !domain.CanManage(p, access) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	if rec.Status != string(domain.StatusDraft) {
		writeError(w, http.StatusConflict, "not_draft", "only a draft can be published")
		return
	}
	// Index while still draft: only active docs are visible to SearchableDocIDs,
	// so failed indexing cannot expose a half-built document. Once successfully
	// indexed, the status flip makes it searchable.
	if s.Indexer != nil {
		if err := s.Indexer.IndexDocument(ctx, id); err != nil {
			s.serverError(w, "index native document", err)
			return
		}
	}
	if err := s.Store.PublishNativeDocument(ctx, id, string(p.ID)); err != nil {
		s.serverError(w, "publish native document", err)
		return
	}
	updated, err := s.Store.GetDocument(ctx, id)
	if err != nil {
		s.serverError(w, "reload document", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": updated})
}

type searchRequest struct {
	Query      string `json:"query"`
	Limit      int    `json:"limit"`
	ForceGlean bool   `json:"glean"`
	DocType    string `json:"doc_type"`
	Domain     string `json:"domain"`
	Audience   string `json:"audience"`
	AppliesTo  string `json:"applies_to"`
	Tag        string `json:"tag"`
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if s.Retrieval == nil {
		writeError(w, http.StatusServiceUnavailable, "retrieval_unavailable", "retrieval service is not configured")
		return
	}
	var req searchRequest
	if r.Method == http.MethodGet {
		req.Query = r.URL.Query().Get("q")
		if req.Query == "" {
			req.Query = r.URL.Query().Get("query")
		}
		if v := r.URL.Query().Get("limit"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				req.Limit = n
			}
		}
		req.ForceGlean = r.URL.Query().Get("glean") == "1"
		req.DocType = strings.TrimSpace(r.URL.Query().Get("doc_type"))
		req.Domain = strings.TrimSpace(r.URL.Query().Get("domain"))
		req.Audience = strings.TrimSpace(r.URL.Query().Get("audience"))
		req.AppliesTo = strings.TrimSpace(r.URL.Query().Get("applies_to"))
		req.Tag = strings.TrimSpace(r.URL.Query().Get("tag"))
	} else if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		writeError(w, http.StatusBadRequest, "missing_query", "query is required")
		return
	}
	start := time.Now()
	resp, err := s.Retrieval.Search(r.Context(), p, retrieval.Request{
		Query: req.Query, Limit: req.Limit, ForceGlean: req.ForceGlean,
		DocType: req.DocType, Domain: req.Domain, Audience: req.Audience,
		AppliesTo: req.AppliesTo, Tag: req.Tag,
	})
	if err != nil {
		s.serverError(w, "search", err)
		return
	}
	docIDs := make([]string, 0, len(resp.Results))
	for _, res := range resp.Results {
		docIDs = append(docIDs, res.Document.ID)
	}
	s.logSearch(r, p, req.Query, docIDs, int(time.Since(start).Milliseconds()))
	writeJSON(w, http.StatusOK, resp)
}

type visibilityRequest struct {
	Mode     string   `json:"mode"`
	GroupIDs []string `json:"group_ids"`
	UserIDs  []string `json:"user_ids"`
}

func (s *Server) handleVisibility(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	var req visibilityRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Mode != "inherit" && req.Mode != "restricted" {
		writeError(w, http.StatusBadRequest, "bad_mode", "mode must be inherit or restricted")
		return
	}
	if req.Mode == "restricted" && len(req.GroupIDs)+len(req.UserIDs) == 0 {
		writeError(w, http.StatusBadRequest, "empty_acl", "restricted mode requires at least one group or user")
		return
	}
	for _, g := range req.GroupIDs {
		exists, err := s.Store.GroupExists(ctx, g)
		if err != nil {
			s.serverError(w, "check group", err)
			return
		}
		if !exists {
			writeError(w, http.StatusBadRequest, "unknown_group", "one or more group ids do not exist")
			return
		}
	}
	access, _, err := s.Store.GetDocumentAccess(ctx, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	if !domain.CanManage(p, access) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	if err := s.Store.UpdateVisibility(ctx, id, req.Mode, req.GroupIDs, req.UserIDs, string(p.ID)); err != nil {
		s.serverError(w, "update visibility", err)
		return
	}
	updated, err := s.Store.GetDocument(ctx, id)
	if err != nil {
		s.serverError(w, "reload document", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": updated})
}

func (s *Server) docAccessError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrForbidden) || errors.Is(err, store.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	s.serverError(w, "load document", err)
}

func (s *Server) serverError(w http.ResponseWriter, what string, err error) {
	s.Logger.Error(what, "err", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "bad_json", "request body must be valid JSON")
		return false
	}
	// Reject trailing garbage (but allow whitespace / EOF).
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "bad_json", "request body must contain one JSON object")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
