package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"teamkb/internal/confluencesource"
	"teamkb/internal/domain"
	"teamkb/internal/store"
)

// Confluence connector API (docs/source-management.md P1). Credentials are
// email + API token (basic auth), stored encrypted as one "email:token"
// secret of kind confluence_basic — never in source_connections.config.

type confluenceSourceWriteRequest struct {
	BaseURL      string   `json:"base_url"`
	SpaceKey     string   `json:"space_key"`
	Description  string   `json:"description"`
	ReaderGroup  string   `json:"reader_group"`
	AllowedUsers []string `json:"allowed_users"`
	DefaultTags  []string `json:"default_tags"`
	Domain       string   `json:"domain"`
	Email        string   `json:"email,omitempty"`     // write-only, paired with api_token
	APIToken     string   `json:"api_token,omitempty"` // write-only
}

func (s *Server) buildConfluenceConfig(ctx context.Context, p domain.Principal,
	req *confluenceSourceWriteRequest, create bool,
) (confluencesource.SpaceConfig, error) {
	cfg := confluencesource.SpaceConfig{
		BaseURL:      req.BaseURL,
		SpaceKey:     req.SpaceKey,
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
		return confluencesource.SpaceConfig{}, err
	}
	cfg.ReaderGroup, cfg.AllowedUsers = rg, au
	// normalize at the call site: on update owner_group is inherited after.
	return cfg, nil
}

func confluenceSecretPairValid(email, token string) bool {
	return (strings.TrimSpace(email) == "") == (strings.TrimSpace(token) == "")
}

func (s *Server) handleCreateConfluenceSource(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	var req confluenceSourceWriteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !confluenceSecretPairValid(req.Email, req.APIToken) {
		writeError(w, http.StatusBadRequest, "bad_source", "confluence credential needs both email and api_token")
		return
	}
	if !s.checkSourceQuota(w, r, p) {
		return
	}
	cfg, err := s.buildConfluenceConfig(r.Context(), p, &req, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	if err := cfg.Normalize(); err != nil {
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
	displayName := confluencesource.DisplayName(cfg.BaseURL, cfg.SpaceKey)
	ownerID := string(p.ID)
	id, revived, err := s.Store.CreateSource(r.Context(), "confluence", displayName,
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
	if err := s.storeConfluenceSecret(r.Context(), id, req.Email, req.APIToken); err != nil {
		s.serverError(w, "store source credential", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source_id": id, "display_name": displayName, "revived": revived,
	})
}

// storeConfluenceSecret validates and stores the basic-auth credential; both
// fields empty = no per-source credential (global env fallback applies).
func (s *Server) storeConfluenceSecret(ctx context.Context, sourceID, email, token string) error {
	email, token = strings.TrimSpace(email), strings.TrimSpace(token)
	if email == "" && token == "" {
		return nil
	}
	if email == "" || token == "" {
		return errors.New("confluence credential needs both email and api_token")
	}
	return s.storeSourceSecret(ctx, sourceID, "confluence_basic", email+":"+token)
}

func (s *Server) updateConfluenceSource(w http.ResponseWriter, r *http.Request, p domain.Principal, src *store.Source) {
	var req confluenceSourceWriteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !confluenceSecretPairValid(req.Email, req.APIToken) {
		writeError(w, http.StatusBadRequest, "bad_source", "confluence credential needs both email and api_token")
		return
	}
	cfg, err := s.buildConfluenceConfig(r.Context(), p, &req, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	var prev confluencesource.SpaceConfig
	if err := json.Unmarshal(src.Config, &prev); err != nil {
		s.serverError(w, "parse existing config", err)
		return
	}
	cfg.OwnerGroup, cfg.DefaultGroup = prev.OwnerGroup, prev.DefaultGroup
	if err := cfg.Normalize(); err != nil {
		writeError(w, http.StatusBadRequest, "bad_source", err.Error())
		return
	}
	if confluencesource.DisplayName(cfg.BaseURL, cfg.SpaceKey) != src.DisplayName {
		writeError(w, http.StatusBadRequest, "bad_source", "space identity cannot change; delete and re-create the source")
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
	if err := s.storeConfluenceSecret(r.Context(), src.ID, req.Email, req.APIToken); err != nil {
		s.serverError(w, "store source credential", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"source_id": src.ID})
}
