package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"teamkb/internal/domain"
	"teamkb/internal/store"
)

// Source access requests (docs/askqu-design.md Phase 3): a discover-tier
// user asks the owner for read access; approval appends the requester to
// the source's allowed_users and backfills existing document ACL snapshots.

// sourceSharing extracts the reader_group / allowed_users pair every source
// kind shares, without committing to one per-kind config struct.
func sourceSharing(rawCfg json.RawMessage) (readerGroup string, allowedUsers []string) {
	var cfg map[string]any
	if err := json.Unmarshal(rawCfg, &cfg); err != nil {
		return "", nil
	}
	if v, ok := cfg["reader_group"].(string); ok {
		readerGroup = v
	}
	if arr, ok := cfg["allowed_users"].([]any); ok {
		for _, u := range arr {
			if s, ok := u.(string); ok {
				allowedUsers = append(allowedUsers, s)
			}
		}
	}
	return readerGroup, allowedUsers
}

// appendAllowedUser returns the config with user added to allowed_users
// (no-op when already present).
func appendAllowedUser(rawCfg json.RawMessage, user string) (json.RawMessage, error) {
	var cfg map[string]any
	if err := json.Unmarshal(rawCfg, &cfg); err != nil {
		return nil, err
	}
	_, allowedUsers := sourceSharing(rawCfg)
	for _, u := range allowedUsers {
		if u == user {
			return rawCfg, nil
		}
	}
	cfg["allowed_users"] = append(allowedUsers, user)
	return json.Marshal(cfg)
}

// sourceConfigReadable mirrors the syncer's ACL snapshot rule against a raw
// source config: allow_all when no reader group and no allowed users.
func (s *Server) sourceConfigReadable(ctx context.Context, p domain.Principal, kind string, rawCfg json.RawMessage) bool {
	if p.IsAdmin {
		return true
	}
	if kind != "github" && kind != "push" && kind != "confluence" {
		return false
	}
	readerGroup, allowedUsers := sourceSharing(rawCfg)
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

type accessRequestCreate struct {
	Message string `json:"message"`
}

func (s *Server) handleCreateAccessRequest(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	src, err := s.Store.GetSource(ctx, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "source not found")
		return
	}
	var req accessRequestCreate
	if !decodeJSON(w, r, &req) {
		return
	}
	if canManageSource(p, src) {
		writeError(w, http.StatusBadRequest, "already_has_access", "you already manage this source")
		return
	}
	if s.sourceConfigReadable(ctx, p, src.Kind, src.Config) {
		writeError(w, http.StatusBadRequest, "already_has_access", "you already have access to this source")
		return
	}
	id, err := s.Store.CreateAccessRequest(ctx, src.ID, string(p.ID), strings.TrimSpace(req.Message))
	if err != nil {
		if errors.Is(err, store.ErrAccessRequestPending) {
			writeError(w, http.StatusConflict, "request_pending", "an access request is already pending for this source")
			return
		}
		s.serverError(w, "create access request", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

// loadManageableRequest loads the request and its source and manage-gates
// the caller on the source (owner + admin), like loadManageableSource.
func (s *Server) loadManageableRequest(ctx context.Context, w http.ResponseWriter, id string, p domain.Principal) (*store.AccessRequest, *store.Source, bool) {
	ar, err := s.Store.GetAccessRequest(ctx, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "access request not found")
		return nil, nil, false
	}
	src, err := s.Store.GetSource(ctx, ar.SourceID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "access request not found")
		return nil, nil, false
	}
	if !canManageSource(p, src) {
		writeError(w, http.StatusNotFound, "not_found", "access request not found")
		return nil, nil, false
	}
	return ar, src, true
}

func (s *Server) handleApproveAccessRequest(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	ar, src, ok := s.loadManageableRequest(ctx, w, r.PathValue("id"), p)
	if !ok {
		return
	}
	newCfg, err := appendAllowedUser(src.Config, ar.RequesterUserID)
	if err != nil {
		s.serverError(w, "update source config", err)
		return
	}
	if err := s.Store.ApproveAccessRequest(ctx, ar.ID, string(p.ID), src.ID, ar.RequesterUserID, newCfg); err != nil {
		if errors.Is(err, store.ErrNoRows) {
			writeError(w, http.StatusConflict, "already_decided", "access request is not pending")
			return
		}
		s.serverError(w, "approve access request", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "approved"})
}

func (s *Server) handleDenyAccessRequest(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	ar, _, ok := s.loadManageableRequest(ctx, w, r.PathValue("id"), p)
	if !ok {
		return
	}
	if err := s.Store.DenyAccessRequest(ctx, ar.ID, string(p.ID)); err != nil {
		if errors.Is(err, store.ErrNoRows) {
			writeError(w, http.StatusConflict, "already_decided", "access request is not pending")
			return
		}
		s.serverError(w, "deny access request", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "denied"})
}

// handleCancelAccessRequest lets the requester withdraw their own pending
// request.
func (s *Server) handleCancelAccessRequest(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if err := s.Store.CancelAccessRequest(r.Context(), r.PathValue("id"), string(p.ID)); err != nil {
		if errors.Is(err, store.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "no pending access request found")
			return
		}
		s.serverError(w, "cancel access request", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "cancelled"})
}
