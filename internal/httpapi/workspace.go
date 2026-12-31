package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"teamkb/internal/domain"
	"teamkb/internal/store"
)

// "My workspace" (docs/askqu-design.md Phase 2): to-dos for the documents
// the caller can manage — reviews due and tags no human has confirmed yet.

func (s *Server) handleWorkspace(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	reviews, err := s.Store.ListReviewQueue(ctx)
	if err != nil {
		s.serverError(w, "list review queue", err)
		return
	}
	tags, err := s.Store.ListTagConfirmQueue(ctx, 200)
	if err != nil {
		s.serverError(w, "list tag confirm queue", err)
		return
	}
	// Candidates are few (review dates are opt-in) or capped (tag queue), so
	// the per-document manage check stays cheap — same pattern as list docs.
	outReviews := make([]store.ReviewQueueItem, 0, len(reviews))
	for _, it := range reviews {
		if s.canManageDoc(ctx, p, it.DocID) {
			outReviews = append(outReviews, it)
		}
	}
	outTags := make([]store.TagConfirmItem, 0, len(tags))
	for _, it := range tags {
		if s.canManageDoc(ctx, p, it.DocID) {
			outTags = append(outTags, it)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reviews": outReviews, "tag_confirmations": outTags,
	})
}

func (s *Server) canManageDoc(ctx context.Context, p domain.Principal, docID string) bool {
	access, _, err := s.Store.GetDocumentAccess(ctx, docID)
	if err != nil {
		return false
	}
	return domain.CanManage(p, access)
}

type reviewRequest struct {
	Action          string `json:"action"` // schedule | complete
	FreshnessPolicy string `json:"freshness_policy,omitempty"`
	ReviewDueAt     string `json:"review_due_at,omitempty"` // YYYY-MM-DD or RFC3339; empty clears
}

func parseReviewDate(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return &t, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t, nil
	}
	return nil, errors.New("review_due_at must be YYYY-MM-DD or RFC3339")
}

func (s *Server) handleDocReview(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	var req reviewRequest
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
	switch req.Action {
	case "schedule":
		policy := req.FreshnessPolicy
		if policy == "" {
			policy = "scheduled_review"
		}
		dueAt, perr := parseReviewDate(req.ReviewDueAt)
		if perr != nil {
			writeError(w, http.StatusBadRequest, "bad_review", perr.Error())
			return
		}
		if err := s.Store.SetDocumentReview(ctx, id, policy, dueAt, string(p.ID)); err != nil {
			s.serverError(w, "schedule review", err)
			return
		}
	case "complete":
		if err := s.Store.CompleteDocumentReview(ctx, id, string(p.ID)); err != nil {
			s.serverError(w, "complete review", err)
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "bad_review", "action must be schedule or complete")
		return
	}
	detail, err := s.loadDocumentDetail(ctx, p, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": detail})
}

func (s *Server) handleConfirmTags(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	access, _, err := s.Store.GetDocumentAccess(ctx, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	if !domain.CanManage(p, access) {
		writeError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	if err := s.Store.ConfirmDocumentTags(ctx, id, string(p.ID)); err != nil {
		s.serverError(w, "confirm tags", err)
		return
	}
	detail, err := s.loadDocumentDetail(ctx, p, id)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": detail})
}
