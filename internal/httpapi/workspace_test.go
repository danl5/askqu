package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"teamkb/internal/store"
)

// Owner review flow (askqu-design Phase 2): review scheduling + workspace
// queues + tag confirmation, all scoped to documents the caller can manage.

type workspaceResponse struct {
	Reviews          []store.ReviewQueueItem  `json:"reviews"`
	TagConfirmations []store.TagConfirmItem   `json:"tag_confirmations"`
	Feedback         []store.DocFeedback      `json:"feedback"`
	Duplicates       []store.DuplicateCluster `json:"duplicates"`
	Ownerless        []store.OwnerlessDoc     `json:"ownerless"`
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

func TestWorkspaceFeedbackFlow(t *testing.T) {
	e := newSourceAPITestEnv(t)
	docID := e.createNativeDoc("alice", "Flag me", nil)

	// Bad kind rejected; feedback on an unreadable doc is invisible.
	if code, body := e.do("POST", "/api/docs/"+docID+"/feedback", `{"kind":"meh"}`, "bob"); code != 400 {
		t.Fatalf("bad kind = %d, want 400: %s", code, body)
	}
	if code, body := e.do("POST", "/api/docs/00000000-0000-0000-0000-000000000000/feedback",
		`{"kind":"wrong"}`, "bob"); code != 404 {
		t.Fatalf("missing doc = %d, want 404: %s", code, body)
	}

	// Bob (a reader, not a manager) flags the doc.
	code, body := e.do("POST", "/api/docs/"+docID+"/feedback",
		`{"kind":"outdated","comment":"still references v1"}`, "bob")
	if code != 201 {
		t.Fatalf("submit feedback: %d %s", code, body)
	}
	var fb struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &fb); err != nil || fb.ID == "" {
		t.Fatalf("bad feedback response: %s", body)
	}

	// It lands in the owner's queue, not the reporter's.
	ws := e.workspace("alice")
	if len(ws.Feedback) != 1 || ws.Feedback[0].ID != fb.ID ||
		ws.Feedback[0].Kind != "outdated" || ws.Feedback[0].ReporterUserID != "bob" {
		t.Fatalf("alice feedback queue wrong: %+v", ws.Feedback)
	}
	if ws := e.workspace("bob"); len(ws.Feedback) != 0 {
		t.Fatalf("bob sees feedback queue: %+v", ws.Feedback)
	}

	// A non-manager cannot resolve; the owner can; a second resolve 409s.
	if code, body := e.do("POST", "/api/feedback/"+fb.ID+"/resolve", "", "bob"); code != 404 {
		t.Fatalf("bob resolve = %d, want 404: %s", code, body)
	}
	if code, body := e.do("POST", "/api/feedback/"+fb.ID+"/resolve", "", "alice"); code != 200 {
		t.Fatalf("resolve: %d %s", code, body)
	}
	if code, body := e.do("POST", "/api/feedback/"+fb.ID+"/resolve", "", "alice"); code != 409 {
		t.Fatalf("re-resolve = %d, want 409: %s", code, body)
	}
	if ws = e.workspace("alice"); len(ws.Feedback) != 0 {
		t.Fatalf("feedback queue after resolve: %+v", ws.Feedback)
	}
}

func TestWorkspaceDuplicates(t *testing.T) {
	e := newSourceAPITestEnv(t)
	code, body := e.do("POST", "/api/sources/push", `{"name":"dup-source"}`, "alice")
	if code != 200 {
		t.Fatalf("create push source: %d %s", code, body)
	}
	var src struct {
		SourceID string `json:"source_id"`
	}
	if err := json.Unmarshal(body, &src); err != nil {
		t.Fatal(err)
	}
	ingest := func(extID, title, markdown string) {
		e.t.Helper()
		payload, _ := json.Marshal(map[string]string{
			"external_id": extID, "title": title, "markdown": markdown,
		})
		if code, body := e.do("POST", "/api/sources/"+src.SourceID+"/ingest", string(payload), "alice"); code != 200 {
			e.t.Fatalf("ingest %s: %d %s", extID, code, body)
		}
	}
	// Same bytes under two titles → one cluster; a distinct doc stays out.
	ingest("a", "Runbook A", "# same body")
	ingest("b", "Runbook B", "# same body")
	ingest("c", "Runbook C", "# different body")

	ws := e.workspace("alice")
	if len(ws.Duplicates) != 1 || len(ws.Duplicates[0].Docs) != 2 {
		t.Fatalf("alice duplicates wrong: %+v", ws.Duplicates)
	}
	if ws := e.workspace("bob"); len(ws.Duplicates) != 0 {
		t.Fatalf("bob sees duplicates: %+v", ws.Duplicates)
	}
}

func TestWorkspaceOwnerless(t *testing.T) {
	e := newSourceAPITestEnv(t)

	// user_inactive: carol owns a doc, then her account is deactivated.
	docUser := e.createNativeDoc("carol", "Carol doc", nil)
	if _, err := e.st.Pool.Exec(context.Background(),
		`update users set active=false where id='carol'`); err != nil {
		t.Fatal(err)
	}

	// group_empty: alice transfers her doc to a group with zero members.
	code, body := e.do("POST", "/api/admin/groups", `{"name":"empty-team"}`, "root!admin")
	if code != 200 && code != 201 {
		t.Fatalf("create group: %d %s", code, body)
	}
	var grp struct {
		Group struct {
			ID string `json:"id"`
		} `json:"group"`
	}
	if err := json.Unmarshal(body, &grp); err != nil || grp.Group.ID == "" {
		t.Fatalf("bad group response: %s", body)
	}
	docGroup := e.createNativeDoc("alice", "Group doc", nil)
	code, body = e.do("POST", "/api/docs/"+docGroup+"/owner",
		`{"owner_type":"group","owner_id":"`+grp.Group.ID+`"}`, "alice")
	if code != 200 {
		t.Fatalf("transfer to empty group: %d %s", code, body)
	}

	// Admin sees both; a regular user does not get the queue at all.
	ws := e.workspace("root!admin")
	if len(ws.Ownerless) != 2 {
		t.Fatalf("admin ownerless wrong: %+v", ws.Ownerless)
	}
	reasons := map[string]string{}
	for _, d := range ws.Ownerless {
		reasons[d.DocID] = d.Reason
	}
	if reasons[docUser] != "user_inactive" || reasons[docGroup] != "group_empty" {
		t.Fatalf("ownerless reasons wrong: %+v", reasons)
	}
	if ws := e.workspace("alice"); ws.Ownerless != nil {
		t.Fatalf("alice sees ownerless: %+v", ws.Ownerless)
	}
}
