package httpapi

import (
	"encoding/json"
	"testing"

	"teamkb/internal/store"
)

// Source access requests (askqu-design Phase 3): discover → request →
// owner approves → requester reads immediately (ACL snapshot backfill).

func (e *sourceAPITestEnv) createPushSource(t *testing.T, user, name string) string {
	t.Helper()
	code, body := e.do("POST", "/api/sources/push", `{"name":"`+name+`"}`, user)
	if code != 200 {
		t.Fatalf("create push source: %d %s", code, body)
	}
	var out struct {
		SourceID string `json:"source_id"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.SourceID == "" {
		t.Fatalf("bad create response: %s", body)
	}
	return out.SourceID
}

func (e *sourceAPITestEnv) ingestDoc(t *testing.T, user, sourceID, extID, title string) string {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{
		"external_id": extID, "title": title, "markdown": "# " + title,
	})
	code, body := e.do("POST", "/api/sources/"+sourceID+"/ingest", string(payload), user)
	if code != 200 {
		t.Fatalf("ingest: %d %s", code, body)
	}
	var out struct {
		DocID string `json:"doc_id"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.DocID == "" {
		t.Fatalf("bad ingest response: %s", body)
	}
	return out.DocID
}

type sourcesWithRequests struct {
	Shared   []store.SourceWithStats `json:"shared"`
	Discover []struct {
		ID string `json:"id"`
	} `json:"discover"`
	AccessRequests []store.AccessRequest `json:"access_requests"`
	MyRequests     []store.AccessRequest `json:"my_requests"`
}

func (e *sourceAPITestEnv) listWithRequests(t *testing.T, user string) sourcesWithRequests {
	t.Helper()
	code, body := e.do("GET", "/api/sources", "", user)
	if code != 200 {
		t.Fatalf("list sources as %s: %d %s", user, code, body)
	}
	var out sourcesWithRequests
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode list: %v %s", err, body)
	}
	return out
}

func TestAccessRequestFlow(t *testing.T) {
	e := newSourceAPITestEnv(t)
	srcID := e.createPushSource(t, "alice", "team-runbooks")
	docID := e.ingestDoc(t, "alice", srcID, "rb-1", "Deploy runbook")

	// Bob cannot read the doc yet (user-managed source defaults to owner-only).
	if code, _ := e.do("GET", "/api/docs/"+docID, "", "bob"); code != 404 {
		t.Fatalf("bob reads doc before grant = %d, want 404", code)
	}

	// The owner and an already-privileged reader cannot request access.
	if code, body := e.do("POST", "/api/sources/"+srcID+"/access-requests", `{}`, "alice"); code != 400 {
		t.Fatalf("owner request = %d, want 400: %s", code, body)
	}

	// Bob requests; a duplicate pending request 409s.
	code, body := e.do("POST", "/api/sources/"+srcID+"/access-requests",
		`{"message":"on-call next week"}`, "bob")
	if code != 201 {
		t.Fatalf("request access: %d %s", code, body)
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || req.ID == "" {
		t.Fatalf("bad request response: %s", body)
	}
	if code, body := e.do("POST", "/api/sources/"+srcID+"/access-requests", `{}`, "bob"); code != 409 {
		t.Fatalf("dup request = %d, want 409: %s", code, body)
	}

	// List folding: alice sees it in her approval queue, bob in my_requests.
	lst := e.listWithRequests(t, "alice")
	if len(lst.AccessRequests) != 1 || lst.AccessRequests[0].ID != req.ID ||
		lst.AccessRequests[0].RequesterUserID != "bob" || lst.AccessRequests[0].Message != "on-call next week" {
		t.Fatalf("alice access_requests wrong: %+v", lst.AccessRequests)
	}
	lst = e.listWithRequests(t, "bob")
	if len(lst.MyRequests) != 1 || lst.MyRequests[0].Status != "pending" {
		t.Fatalf("bob my_requests wrong: %+v", lst.MyRequests)
	}
	if len(lst.AccessRequests) != 0 {
		t.Fatalf("bob sees approval queue: %+v", lst.AccessRequests)
	}

	// A non-manager cannot approve.
	if code, body := e.do("POST", "/api/access-requests/"+req.ID+"/approve", "", "carol"); code != 404 {
		t.Fatalf("carol approve = %d, want 404: %s", code, body)
	}

	// Bob cancels, re-requests, alice denies, bob re-requests again.
	if code, body := e.do("DELETE", "/api/access-requests/"+req.ID, "", "carol"); code != 404 {
		t.Fatalf("carol cancel = %d, want 404: %s", code, body)
	}
	if code, body := e.do("DELETE", "/api/access-requests/"+req.ID, "", "bob"); code != 200 {
		t.Fatalf("cancel: %d %s", code, body)
	}
	code, body = e.do("POST", "/api/sources/"+srcID+"/access-requests", `{}`, "bob")
	if code != 201 {
		t.Fatalf("re-request after cancel: %d %s", code, body)
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	if code, body := e.do("POST", "/api/access-requests/"+req.ID+"/deny", "", "alice"); code != 200 {
		t.Fatalf("deny: %d %s", code, body)
	}
	if code, body := e.do("POST", "/api/access-requests/"+req.ID+"/deny", "", "alice"); code != 409 {
		t.Fatalf("re-deny = %d, want 409: %s", code, body)
	}
	code, body = e.do("POST", "/api/sources/"+srcID+"/access-requests", `{}`, "bob")
	if code != 201 {
		t.Fatalf("re-request after deny: %d %s", code, body)
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}

	// Approve: bob reads the doc immediately (snapshot backfill), the source
	// moves from discover to shared, and re-requesting is rejected.
	if code, body := e.do("POST", "/api/access-requests/"+req.ID+"/approve", "", "alice"); code != 200 {
		t.Fatalf("approve: %d %s", code, body)
	}
	if code, body := e.do("GET", "/api/docs/"+docID, "", "bob"); code != 200 {
		t.Fatalf("bob reads doc after grant = %d, want 200: %s", code, body)
	}
	lst = e.listWithRequests(t, "bob")
	for _, d := range lst.Discover {
		if d.ID == srcID {
			t.Fatalf("source still in bob discover after grant: %+v", lst.Discover)
		}
	}
	found := false
	for _, sw := range lst.Shared {
		if sw.ID == srcID {
			found = true
		}
	}
	if !found {
		t.Fatalf("source not in bob shared after grant: %+v", lst.Shared)
	}
	if code, body := e.do("POST", "/api/sources/"+srcID+"/access-requests", `{}`, "bob"); code != 400 {
		t.Fatalf("request after grant = %d, want 400: %s", code, body)
	}
	if lst := e.listWithRequests(t, "alice"); len(lst.AccessRequests) != 0 {
		t.Fatalf("alice queue after approve: %+v", lst.AccessRequests)
	}
}
