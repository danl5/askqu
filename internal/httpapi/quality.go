package httpapi

import (
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"teamkb/internal/domain"
)

// Search quality dashboard + audit export (docs/askqu-design.md §11).
// Admin-only: query logs carry user ids and raw query text.

func (s *Server) handleAdminQuality(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	stats, err := s.Store.QualityStats(r.Context())
	if err != nil {
		s.serverError(w, "quality stats", err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// handleAdminAuditExport streams audit_events as CSV (format=csv) or JSON.
// ?since=YYYY-MM-DD (default: 30 days back).
func (s *Server) handleAdminAuditExport(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	if !s.requireAdmin(w, p) {
		return
	}
	since := time.Now().AddDate(0, 0, -30)
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		t, err := time.Parse("2006-01-02", raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_since", "since must be YYYY-MM-DD")
			return
		}
		since = t
	}
	events, err := s.Store.ListAuditEvents(r.Context(), since, 10000)
	if err != nil {
		s.serverError(w, "list audit events", err)
		return
	}
	if r.URL.Query().Get("format") != "csv" {
		writeJSON(w, http.StatusOK, map[string]any{"events": events, "since": since})
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="audit-`+since.Format("20060102")+`.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"ts", "actor_user_id", "actor_agent", "action",
		"resource_type", "resource_id", "before", "after", "request_id", "reason"})
	for _, e := range events {
		_ = cw.Write([]string{
			e.Ts.UTC().Format(time.RFC3339), e.ActorUserID, e.ActorAgent, e.Action,
			e.ResourceType, e.ResourceID, e.Before, e.After, e.RequestID, e.Reason,
		})
	}
	cw.Flush()
}

// logSearch records one query in query_logs. Best-effort: a logging failure
// is warned about, never surfaced to the searcher.
func (s *Server) logSearch(r *http.Request, p domain.Principal, query string, resultDocIDs []string, latencyMs int) {
	if err := s.Store.LogQuery(r.Context(), string(p.ID), query, resultDocIDs, latencyMs); err != nil {
		s.Logger.Warn("query log write failed", "err", err)
	}
}
