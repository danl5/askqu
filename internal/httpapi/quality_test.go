package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"teamkb/internal/retrieval"
	"teamkb/internal/store"
)

// Search quality dashboard + audit export (askqu-design §11): searches are
// logged to query_logs; admins read aggregates and export the audit trail.

func TestQualityDashboard(t *testing.T) {
	e := newSourceAPITestEnv(t)
	e.api.Retrieval = &retrieval.Service{Store: e.st}

	docID := e.createNativeDoc("alice", "Retry policy", nil)

	// Two no-result searches through the API (the test retrieval service has
	// no embedder, so even a matching query comes back empty in degraded
	// mode) plus one logged hit straight through the store method the
	// handler calls.
	if code, body := e.do("GET", "/api/search?q=retry", "", "alice"); code != 200 {
		t.Fatalf("search: %d %s", code, body)
	}
	if code, body := e.do("GET", "/api/search?q=zzz-no-such-thing", "", "bob"); code != 200 {
		t.Fatalf("empty search: %d %s", code, body)
	}
	if err := e.st.LogQuery(context.Background(), "carol", "retry", []string{docID}, 3); err != nil {
		t.Fatalf("log hit query: %v", err)
	}

	// Non-admin is rejected.
	if code, _ := e.do("GET", "/api/admin/quality", "", "bob"); code != 403 {
		t.Fatalf("bob quality = %d, want 403", code)
	}

	code, body := e.do("GET", "/api/admin/quality", "", "root!admin")
	if code != 200 {
		t.Fatalf("quality: %d %s", code, body)
	}
	var stats store.QualityStats
	if err := json.Unmarshal(body, &stats); err != nil {
		t.Fatalf("decode quality: %v %s", err, body)
	}
	if len(stats.Windows) != 2 || stats.Windows[0].Days != 7 || stats.Windows[1].Days != 30 {
		t.Fatalf("windows wrong: %+v", stats.Windows)
	}
	w7 := stats.Windows[0]
	if w7.Queries != 3 || w7.NoResults != 2 {
		t.Fatalf("7d window wrong: %+v", w7)
	}
	if rate := float64(w7.NoResults) / float64(w7.Queries); w7.NoResultRate != rate {
		t.Fatalf("7d rate wrong: %+v", w7)
	}
	if len(stats.NoResults) != 2 || stats.NoResults[0].Query != "zzz-no-such-thing" ||
		stats.NoResults[0].PrincipalID != "bob" {
		t.Fatalf("no-result samples wrong: %+v", stats.NoResults)
	}
	// The hit query shows up in top queries without the no-result flag.
	found := false
	for _, q := range stats.Top {
		if q.Query == "retry" {
			found = true
			if q.NoResult {
				t.Fatalf("retry flagged no-result: %+v", q)
			}
		}
	}
	if !found {
		t.Fatalf("top queries missing retry: %+v", stats.Top)
	}
	_ = docID
}

func TestAuditExport(t *testing.T) {
	e := newSourceAPITestEnv(t)

	// Generate one audited action.
	docID := e.createNativeDoc("alice", "Audited doc", nil)
	if code, body := e.do("POST", "/api/docs/"+docID+"/review",
		`{"action":"schedule","review_due_at":"2030-01-01"}`, "alice"); code != 200 {
		t.Fatalf("schedule review: %d %s", code, body)
	}

	// Non-admin is rejected on both formats.
	if code, _ := e.do("GET", "/api/admin/audit", "", "bob"); code != 403 {
		t.Fatalf("bob audit = %d, want 403", code)
	}
	if code, _ := e.do("GET", "/api/admin/audit?format=csv", "", "bob"); code != 403 {
		t.Fatalf("bob audit csv = %d, want 403", code)
	}
	if code, _ := e.do("GET", "/api/admin/audit?since=last-week", "", "root!admin"); code != 400 {
		t.Fatalf("bad since = %d, want 400", code)
	}

	// JSON default.
	code, body := e.do("GET", "/api/admin/audit", "", "root!admin")
	if code != 200 {
		t.Fatalf("audit json: %d %s", code, body)
	}
	var out struct {
		Events []store.AuditEvent `json:"events"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode audit: %v %s", err, body)
	}
	found := false
	for _, ev := range out.Events {
		if ev.Action == "document.review_schedule" && ev.ActorUserID == "alice" && ev.ResourceID == docID {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit events missing review_schedule: %+v", out.Events)
	}

	// CSV.
	code, body = e.do("GET", "/api/admin/audit?format=csv&since=2020-01-01", "", "root!admin")
	if code != 200 {
		t.Fatalf("audit csv: %d %s", code, body)
	}
	text := string(body)
	if !strings.HasPrefix(text, "ts,actor_user_id,") {
		t.Fatalf("csv header wrong: %.80s", text)
	}
	if !strings.Contains(text, "document.review_schedule") || !strings.Contains(text, docID) {
		t.Fatalf("csv missing event: %.200s", text)
	}
}
