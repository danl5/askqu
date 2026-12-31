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
	feedback, err := s.Store.ListOpenFeedback(ctx)
	if err != nil {
		s.serverError(w, "list feedback", err)
		return
	}
	clusters, err := s.Store.ListDuplicateClusters(ctx, 50)
	if err != nil {
		s.serverError(w, "list duplicates", err)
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
	outFeedback := make([]store.DocFeedback, 0, len(feedback))
	for _, f := range feedback {
		if s.canManageDoc(ctx, p, f.DocID) {
			outFeedback = append(outFeedback, f)
		}
	}
	// A duplicate cluster only matters to the caller when they can manage at
	// least two of its documents (one manageable doc = somebody else's job).
	outDuplicates := make([]store.DuplicateCluster, 0, len(clusters))
	for _, c := range clusters {
		manageable := make([]store.DuplicateDoc, 0, len(c.Docs))
		for _, d := range c.Docs {
			if s.canManageDoc(ctx, p, d.DocID) {
				manageable = append(manageable, d)
			}
		}
		if len(manageable) >= 2 {
			c.Docs = manageable
			outDuplicates = append(outDuplicates, c)
		}
	}
	resp := map[string]any{
		"reviews": outReviews, "tag_confirmations": outTags,
		"feedback": outFeedback, "duplicates": outDuplicates,
	}
	if p.IsAdmin {
		ownerless, err := s.Store.ListOwnerlessDocs(ctx, 100)
		if err != nil {
			s.serverError(w, "list ownerless docs", err)
			return
		}
		resp["ownerless"] = ownerless
	}
	writeJSON(w, http.StatusOK, resp)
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

var knownFeedbackKinds = map[string]bool{
	"wrong": true, "outdated": true, "wrong_perspective": true, "duplicate": true,
}

type feedbackRequest struct {
	Kind    string `json:"kind"`
	Comment string `json:"comment"`
}

// handleDocFeedback lets any reader flag a document (design §11.5); the
// report lands in the owner's /workspace queue.
func (s *Server) handleDocFeedback(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	id := r.PathValue("id")
	var req feedbackRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !knownFeedbackKinds[req.Kind] {
		writeError(w, http.StatusBadRequest, "bad_kind",
			"kind must be wrong, outdated, wrong_perspective or duplicate")
		return
	}
	// Read access is the only bar: you cannot report what you cannot see.
	if _, err := s.Store.AuthorizeGet(ctx, p, id); err != nil {
		s.docAccessError(w, err)
		return
	}
	fid, err := s.Store.AddDocFeedback(ctx, id, string(p.ID), req.Kind, strings.TrimSpace(req.Comment))
	if err != nil {
		s.serverError(w, "add feedback", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": fid})
}

// handleResolveFeedback resolves one report; manage-gated on its document.
func (s *Server) handleResolveFeedback(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	ctx := r.Context()
	fid := r.PathValue("id")
	docID, err := s.Store.DocFeedbackDocID(ctx, fid)
	if err != nil {
		s.docAccessError(w, err)
		return
	}
	if !s.canManageDoc(ctx, p, docID) {
		writeError(w, http.StatusNotFound, "not_found", "feedback not found")
		return
	}
	if err := s.Store.ResolveDocFeedback(ctx, fid, string(p.ID)); err != nil {
		if errors.Is(err, store.ErrNoRows) {
			writeError(w, http.StatusConflict, "already_resolved", "feedback is already resolved")
			return
		}
		s.serverError(w, "resolve feedback", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "resolved"})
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
