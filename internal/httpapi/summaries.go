package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/domain"
	"teamkb/internal/store"
)

var uuidLike = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (s *Server) handleAdminSummaries(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	jobs, err := s.Store.ListSummaryJobs(r.Context(), 30)
	if err != nil {
		s.serverError(w, "list summary jobs", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":     s.SummaryConfigured,
		"model":          s.SummaryModel,
		"prompt_version": s.SummaryPromptVersion,
		"jobs":           jobs,
	})
}

type summaryJobRequest struct {
	SourceID string `json:"source_id"`
	Domain   string `json:"domain"`
}

func (s *Server) handleAdminStartSummaryJob(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	if !s.SummaryConfigured {
		writeError(w, http.StatusServiceUnavailable, "summary_disabled",
			"summary generation is not configured (set KB_SUMMARY_LLM_BASE_URL and KB_SUMMARY_LLM_MODEL)")
		return
	}
	var req summaryJobRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.SourceID = strings.TrimSpace(req.SourceID)
	req.Domain = strings.TrimSpace(req.Domain)
	if req.SourceID != "" && !uuidLike.MatchString(req.SourceID) {
		writeError(w, http.StatusBadRequest, "bad_source_id", "source_id must be a UUID")
		return
	}
	if len(req.Domain) > 200 {
		writeError(w, http.StatusBadRequest, "bad_domain", "domain is too long")
		return
	}
	job, err := s.Store.CreateSummaryJob(r.Context(), string(p.ID), s.SummaryModel,
		s.SummaryPromptVersion, store.SummaryScope{SourceID: req.SourceID, Domain: req.Domain})
	if err != nil {
		s.serverError(w, "create summary job", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) handleAdminGetSummaryJob(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	id := r.PathValue("id")
	if !uuidLike.MatchString(id) {
		writeError(w, http.StatusNotFound, "not_found", "summary job not found")
		return
	}
	job, err := s.Store.GetSummaryJob(r.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "summary job not found")
			return
		}
		s.serverError(w, "get summary job", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job})
}

func (s *Server) handleAdminCancelSummaryJob(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	id := r.PathValue("id")
	if !uuidLike.MatchString(id) {
		writeError(w, http.StatusNotFound, "not_found", "summary job not found")
		return
	}
	if err := s.Store.CancelSummaryJob(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "job_not_running", "summary job is not running")
			return
		}
		s.serverError(w, "cancel summary job", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

func (s *Server) handleAdminRetrySummaryJob(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	id := r.PathValue("id")
	if !uuidLike.MatchString(id) {
		writeError(w, http.StatusNotFound, "not_found", "summary job not found")
		return
	}
	if err := s.Store.RetryFailedSummaryJob(r.Context(), id); err != nil {
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			writeError(w, http.StatusConflict, "job_not_retryable", "summary job is not partial/failed")
		case errors.Is(err, store.ErrConflict):
			writeError(w, http.StatusConflict, "retry_conflict", err.Error())
		default:
			s.serverError(w, "retry summary job", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"retried": true})
}
