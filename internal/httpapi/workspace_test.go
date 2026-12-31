package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"teamkb/internal/store"
)

// Owner review flow (askqu-design Phase 2): review scheduling + workspace
// queues + tag confirmation, all scoped to documents the caller can manage.

type workspaceResponse struct {
	Reviews          []store.ReviewQueueItem `json:"reviews"`
	TagConfirmations []store.TagConfirmItem  `json:"tag_confirmations"`
}

func (e *sourceAPITestEnv) workspace(user string) workspaceResponse {
	e.t.Helper()
	code, body := e.do("GET", "/api/workspace", "", user)
	if code != 200 {
		e.t.Fatalf("workspace as %s: %d %s", user, code, body)
	}
	var out workspaceResponse
	if err := json.Unmarshal(body, &out); err != nil {
		e.t.Fatalf("decode workspace: %v %s", err, body)
	}
	return out
}

func (e *sourceAPITestEnv) createNativeDoc(user, title string, tags []string) string {
	e.t.Helper()
	tagJSON, _ := json.Marshal(tags)
	code, body := e.do("POST", "/api/docs",
		`{"title":"`+title+`","content_markdown":"# `+title+`","tags":`+string(tagJSON)+`}`, user)
	if code != 201 {
		e.t.Fatalf("create native doc: %d %s", code, body)
	}
	var out struct {
		Document struct {
			ID string `json:"id"`
		} `json:"document"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Document.ID == "" {
		e.t.Fatalf("bad create response: %s", body)
	}
	code, body = e.do("POST", "/api/docs/"+out.Document.ID+"/publish", "", user)
	if code != 200 {
		e.t.Fatalf("publish: %d %s", code, body)
	}
	return out.Document.ID
}

func TestWorkspaceReviewFlow(t *testing.T) {
	e := newSourceAPITestEnv(t)
	docID := e.createNativeDoc("alice", "Review me", nil)

	// Bad action and bad date are rejected; a non-manager gets 404.
	if code, body := e.do("POST", "/api/docs/"+docID+"/review", `{"action":"nope"}`, "alice"); code != 400 {
		t.Fatalf("bad action = %d, want 400: %s", code, body)
	}
	if code, body := e.do("POST", "/api/docs/"+docID+"/review",
		`{"action":"schedule","review_due_at":"next week"}`, "alice"); code != 400 {
		t.Fatalf("bad date = %d, want 400: %s", code, body)
	}
	if code, body := e.do("POST", "/api/docs/"+docID+"/review",
		`{"action":"schedule","review_due_at":"2020-01-01"}`, "bob"); code != 404 {
		t.Fatalf("bob schedule = %d, want 404: %s", code, body)
	}

	// Schedule an overdue review: it shows up for alice (overdue), not bob.
	code, body := e.do("POST", "/api/docs/"+docID+"/review",
		`{"action":"schedule","review_due_at":"2020-01-01"}`, "alice")
	if code != 200 {
		t.Fatalf("schedule: %d %s", code, body)
	}
	var detailResp struct {
		Document struct {
			FreshnessPolicy string  `json:"freshness_policy"`
			ReviewDueAt     *string `json:"review_due_at"`
		} `json:"document"`
	}
	if err := json.Unmarshal(body, &detailResp); err != nil {
		t.Fatal(err)
	}
	if detailResp.Document.FreshnessPolicy != "scheduled_review" || detailResp.Document.ReviewDueAt == nil {
		t.Fatalf("schedule response wrong: %s", body)
	}
	ws := e.workspace("alice")
	if len(ws.Reviews) != 1 || ws.Reviews[0].DocID != docID || !ws.Reviews[0].Overdue {
		t.Fatalf("alice reviews wrong: %+v", ws.Reviews)
	}
	if ws := e.workspace("bob"); len(ws.Reviews) != 0 {
		t.Fatalf("bob sees reviews: %+v", ws.Reviews)
	}

	// A future due date is queued but not overdue.
	code, body = e.do("POST", "/api/docs/"+docID+"/review",
		`{"action":"schedule","review_due_at":"2999-01-01"}`, "alice")
	if code != 200 {
		t.Fatalf("reschedule: %d %s", code, body)
	}
	if ws = e.workspace("alice"); len(ws.Reviews) != 1 || ws.Reviews[0].Overdue {
		t.Fatalf("future review wrong: %+v", ws.Reviews)
	}

	// Complete: queue empties and the detail carries reviewed_at.
	code, body = e.do("POST", "/api/docs/"+docID+"/review", `{"action":"complete"}`, "alice")
	if code != 200 {
		t.Fatalf("complete: %d %s", code, body)
	}
	var doneResp struct {
		Document struct {
			ReviewedAt  *string `json:"reviewed_at"`
			ReviewDueAt *string `json:"review_due_at"`
		} `json:"document"`
	}
	if err := json.Unmarshal(body, &doneResp); err != nil {
		t.Fatal(err)
	}
	if doneResp.Document.ReviewedAt == nil || doneResp.Document.ReviewDueAt != nil {
		t.Fatalf("complete response wrong: %s", body)
	}
	if ws = e.workspace("alice"); len(ws.Reviews) != 0 {
		t.Fatalf("reviews after complete: %+v", ws.Reviews)
	}
}

func TestWorkspaceTagConfirmation(t *testing.T) {
	e := newSourceAPITestEnv(t)

	// A push-ingested doc carries import-sourced tags → needs confirmation.
	code, body := e.do("POST", "/api/sources/push", `{"name":"tag-queue"}`, "alice")
	if code != 200 {
		t.Fatalf("create push source: %d %s", code, body)
	}
	var src struct {
		SourceID string `json:"source_id"`
	}
	if err := json.Unmarshal(body, &src); err != nil {
		t.Fatal(err)
	}
	code, body = e.do("POST", "/api/sources/"+src.SourceID+"/ingest",
		`{"external_id":"a","title":"Imported","markdown":"# imported","tags":["ops","runbook"]}`, "alice")
	if code != 200 {
		t.Fatalf("ingest: %d %s", code, body)
	}
	var ingested struct {
		DocID string `json:"doc_id"`
	}
	if err := json.Unmarshal(body, &ingested); err != nil || ingested.DocID == "" {
		t.Fatalf("bad ingest response: %s", body)
	}

	// A native doc with human-set tags must NOT be queued.
	e.createNativeDoc("alice", "Human tagged", []string{"ops"})

	ws := e.workspace("alice")
	if len(ws.TagConfirmations) != 1 || ws.TagConfirmations[0].DocID != ingested.DocID {
		t.Fatalf("alice tag queue wrong: %+v", ws.TagConfirmations)
	}
	if got := strings.Join(ws.TagConfirmations[0].Tags, ","); got != "ops,runbook" {
		t.Fatalf("queued tags wrong: %v", got)
	}
	if ws := e.workspace("bob"); len(ws.TagConfirmations) != 0 {
		t.Fatalf("bob sees tag queue: %+v", ws.TagConfirmations)
	}

	// A non-manager cannot confirm.
	if code, body := e.do("POST", "/api/docs/"+ingested.DocID+"/tags/confirm", "", "bob"); code != 404 {
		t.Fatalf("bob confirm = %d, want 404: %s", code, body)
	}
	// Confirm empties the queue.
	code, body = e.do("POST", "/api/docs/"+ingested.DocID+"/tags/confirm", "", "alice")
	if code != 200 {
		t.Fatalf("confirm: %d %s", code, body)
	}
	if ws = e.workspace("alice"); len(ws.TagConfirmations) != 0 {
		t.Fatalf("tag queue after confirm: %+v", ws.TagConfirmations)
	}
}
