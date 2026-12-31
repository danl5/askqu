package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Source governance (docs/source-management.md §5): per-user source quota,
// per-source document quota, and pause/resume.

func TestSourceQuotaEnforced(t *testing.T) {
	e := newSourceAPITestEnv(t)
	e.api.MaxSourcesPerUser = 1

	// First source succeeds.
	code, body := e.do("POST", "/api/sources/push",
		`{"name":"notes-one"}`, "alice")
	if code != 200 {
		t.Fatalf("first create: %d %s", code, body)
	}
	// Second one hits the quota, regardless of kind.
	code, body = e.do("POST", "/api/sources/push",
		`{"name":"notes-two"}`, "alice")
	if code != 429 || !strings.Contains(string(body), "quota_exceeded") {
		t.Fatalf("second create = %d, want 429 quota_exceeded: %s", code, body)
	}
	code, body = e.do("POST", "/api/sources/github",
		`{"owner":"octo","repo":"hello"}`, "alice")
	if code != 429 {
		t.Fatalf("github create over quota = %d, want 429: %s", code, body)
	}
	// Admins are exempt (a separate user: dev-admin membership persists).
	code, body = e.do("POST", "/api/sources/push",
		`{"name":"notes-admin"}`, "root!admin")
	if code != 200 {
		t.Fatalf("admin create: %d %s", code, body)
	}
	// Another user has their own budget.
	code, body = e.do("POST", "/api/sources/push",
		`{"name":"notes-bob"}`, "bob")
	if code != 200 {
		t.Fatalf("bob create: %d %s", code, body)
	}
	// Deleting frees the slot.
	code, body = e.do("POST", "/api/sources/push", `{"name":"notes-three"}`, "alice")
	if code != 429 {
		t.Fatalf("alice still at quota: %d %s", code, body)
	}
	list := e.list("alice")
	if len(list.Managed) != 1 {
		t.Fatalf("alice managed = %d, want 1", len(list.Managed))
	}
	code, body = e.do("DELETE", "/api/sources/"+list.Managed[0].ID, "", "alice")
	if code != 200 {
		t.Fatalf("delete: %d %s", code, body)
	}
	code, body = e.do("POST", "/api/sources/push", `{"name":"notes-three"}`, "alice")
	if code != 200 {
		t.Fatalf("create after delete: %d %s", code, body)
	}
}

func TestPushDocQuotaEnforced(t *testing.T) {
	e := newSourceAPITestEnv(t)
	e.api.MaxDocsPerSource = 1

	code, body := e.do("POST", "/api/sources/push", `{"name":"limited"}`, "alice")
	if code != 200 {
		t.Fatalf("create source: %d %s", code, body)
	}
	var src struct {
		SourceID string `json:"source_id"`
	}
	if err := json.Unmarshal(body, &src); err != nil || src.SourceID == "" {
		t.Fatalf("bad create response: %s", body)
	}

	ingest := func(externalID string) (int, []byte) {
		return e.do("POST", "/api/sources/"+src.SourceID+"/ingest",
			`{"external_id":"`+externalID+`","title":"Doc `+externalID+`","markdown":"# body `+externalID+`"}`, "alice")
	}
	if code, body = ingest("a"); code != 200 {
		t.Fatalf("first ingest: %d %s", code, body)
	}
	// A second, new document exceeds the per-source document quota.
	if code, body = ingest("b"); code != 429 || !strings.Contains(string(body), "quota_exceeded") {
		t.Fatalf("second ingest = %d, want 429 quota_exceeded: %s", code, body)
	}
	// Updating the existing document stays allowed.
	if code, body = ingest("a"); code != 200 {
		t.Fatalf("update existing: %d %s", code, body)
	}
}

func TestSourcePauseResume(t *testing.T) {
	e := newSourceAPITestEnv(t)

	code, body := e.do("POST", "/api/sources/push", `{"name":"pausable"}`, "alice")
	if code != 200 {
		t.Fatalf("create source: %d %s", code, body)
	}
	var src struct {
		SourceID string `json:"source_id"`
	}
	if err := json.Unmarshal(body, &src); err != nil || src.SourceID == "" {
		t.Fatalf("bad create response: %s", body)
	}

	// A non-owner cannot pause.
	code, body = e.do("POST", "/api/sources/"+src.SourceID+"/status", `{"status":"paused"}`, "bob")
	if code != 403 {
		t.Fatalf("bob pause = %d, want 403: %s", code, body)
	}
	// Bad status values are rejected.
	code, body = e.do("POST", "/api/sources/"+src.SourceID+"/status", `{"status":"archived"}`, "alice")
	if code != 400 {
		t.Fatalf("bad status = %d, want 400: %s", code, body)
	}
	// Pause: ingestion and manual sync stop.
	code, body = e.do("POST", "/api/sources/"+src.SourceID+"/status", `{"status":"paused"}`, "alice")
	if code != 200 {
		t.Fatalf("pause: %d %s", code, body)
	}
	code, body = e.do("POST", "/api/sources/"+src.SourceID+"/ingest",
		`{"external_id":"x","title":"X","markdown":"# x"}`, "alice")
	if code != 409 || !strings.Contains(string(body), "source_paused") {
		t.Fatalf("ingest while paused = %d, want 409 source_paused: %s", code, body)
	}
	code, body = e.do("POST", "/api/sources/"+src.SourceID+"/sync", "", "alice")
	if code != 409 || !strings.Contains(string(body), "source_paused") {
		t.Fatalf("sync while paused = %d, want 409 source_paused: %s", code, body)
	}
	// The status is visible in the list.
	list := e.list("alice")
	if len(list.Managed) != 1 || list.Managed[0].Status != "paused" {
		t.Fatalf("managed status wrong: %+v", list.Managed)
	}
	// Resume: ingestion works again.
	code, body = e.do("POST", "/api/sources/"+src.SourceID+"/status", `{"status":"active"}`, "alice")
	if code != 200 {
		t.Fatalf("resume: %d %s", code, body)
	}
	code, body = e.do("POST", "/api/sources/"+src.SourceID+"/ingest",
		`{"external_id":"x","title":"X","markdown":"# x"}`, "alice")
	if code != 200 {
		t.Fatalf("ingest after resume: %d %s", code, body)
	}
	// Store-level status round trip.
	got, err := e.st.GetSource(context.Background(), src.SourceID)
	if err != nil || got.Status != "active" {
		t.Fatalf("store status = %q (%v)", got.Status, err)
	}
}
