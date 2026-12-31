package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"teamkb/internal/githubsource"
)

// postWebhook signs body with secret and posts it as a GitHub event.
func (e *sourceAPITestEnv) postWebhook(secret, event, body string) (int, []byte) {
	e.t.Helper()
	req, err := http.NewRequest("POST", e.ts.URL+"/api/webhooks/github", bytes.NewReader([]byte(body)))
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Event", event)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp.StatusCode, b
}

const pushPayload = `{
  "ref": "refs/heads/main",
  "repository": {"full_name": "octo/hello", "default_branch": "main"}
}`

func TestGitHubWebhookSync(t *testing.T) {
	e := newSourceAPITestEnv(t)

	// Disabled without a secret.
	if code, body := e.postWebhook("whatever", "push", pushPayload); code != 503 {
		t.Fatalf("disabled webhook = %d, want 503: %s", code, body)
	}

	e.api.GitHubWebhookSecret = "hook-secret"
	synced := make(chan string, 4)
	e.api.GitHubSyncOne = func(_ context.Context, id string) (githubsource.SyncStats, error) {
		synced <- id
		return githubsource.SyncStats{}, nil
	}

	// One source tracking the repo's default branch.
	create := func(branch string) string {
		e.t.Helper()
		req := `{"owner":"octo","repo":"hello"}`
		if branch != "" {
			req = `{"owner":"octo","repo":"hello","branch":"` + branch + `"}`
		}
		code, body := e.do("POST", "/api/sources/github", req, "alice")
		if code != 200 {
			e.t.Fatalf("create source: %d %s", code, body)
		}
		var out struct {
			SourceID string `json:"source_id"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			e.t.Fatal(err)
		}
		return out.SourceID
	}
	mainID := create("")

	// Bad signature is rejected before anything runs.
	if code, _ := e.postWebhook("wrong-secret", "push", pushPayload); code != 401 {
		t.Fatalf("bad signature = %d, want 401", code)
	}
	// ping is acknowledged and ignored.
	if code, body := e.postWebhook("hook-secret", "ping", `{}`); code != 200 {
		t.Fatalf("ping = %d: %s", code, body)
	}
	// A push to main syncs the default-branch source.
	code, body := e.postWebhook("hook-secret", "push", pushPayload)
	if code != 202 {
		t.Fatalf("push = %d, want 202: %s", code, body)
	}
	var ack struct {
		Syncing []string `json:"syncing"`
	}
	if err := json.Unmarshal(body, &ack); err != nil || len(ack.Syncing) != 1 || ack.Syncing[0] != mainID {
		t.Fatalf("ack = %s, want syncing [%s]", body, mainID)
	}
	select {
	case id := <-synced:
		if id != mainID {
			t.Fatalf("synced source = %s, want %s", id, mainID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("GitHubSyncOne was not called")
	}

	// A push to an untracked branch syncs nothing.
	otherBranch := `{"ref":"refs/heads/feature","repository":{"full_name":"octo/hello","default_branch":"main"}}`
	code, body = e.postWebhook("hook-secret", "push", otherBranch)
	if code != 202 {
		t.Fatalf("other branch = %d: %s", code, body)
	}
	if err := json.Unmarshal(body, &ack); err != nil || len(ack.Syncing) != 0 {
		t.Fatalf("other branch ack = %s, want empty syncing", body)
	}
	select {
	case id := <-synced:
		t.Fatalf("unexpected sync for %s", id)
	case <-time.After(300 * time.Millisecond):
	}

	// A paused source is skipped.
	code, body = e.do("POST", "/api/sources/"+mainID+"/status", `{"status":"paused"}`, "alice")
	if code != 200 {
		t.Fatalf("pause: %d %s", code, body)
	}
	code, body = e.postWebhook("hook-secret", "push", pushPayload)
	if code != 202 {
		t.Fatalf("paused push = %d: %s", code, body)
	}
	if err := json.Unmarshal(body, &ack); err != nil || len(ack.Syncing) != 0 {
		t.Fatalf("paused ack = %s, want empty syncing", body)
	}

	// Unknown repo: 202 with nothing to sync (GitHub must not retry).
	unknown := `{"ref":"refs/heads/main","repository":{"full_name":"octo/unknown","default_branch":"main"}}`
	code, body = e.postWebhook("hook-secret", "push", unknown)
	if code != 202 {
		t.Fatalf("unknown repo = %d: %s", code, body)
	}
	if err := json.Unmarshal(body, &ack); err != nil || len(ack.Syncing) != 0 {
		t.Fatalf("unknown ack = %s, want empty syncing", body)
	}
}
