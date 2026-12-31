package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"teamkb/internal/githubsource"
	"teamkb/internal/indexing"
	"teamkb/internal/secrets"
	"teamkb/internal/store"
)

type sourceAPITestEnv struct {
	t  *testing.T
	ts *httptest.Server
	st *store.Store
	api *Server
}

func newSourceAPITestEnv(t *testing.T) *sourceAPITestEnv {
	t.Helper()
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if _, err := st.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "0008_feedback_access.sql"); err != nil {
		t.Fatal(err)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	api := NewServer(st, boot, true, slog.New(slog.NewTextHandler(io.Discard, nil)))
	api.Indexer = indexing.NewIndexer(st, nil)
	t.Setenv("KB_SECRET_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	cipher, err := secrets.FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	api.Secrets = cipher
	ts := httptest.NewServer(api.Handler())
	t.Cleanup(ts.Close)
	env := &sourceAPITestEnv{t: t, ts: ts, st: st, api: api}
	return env
}

// do issues a request as the given dev user ("!admin" suffix marks admin).
func (e *sourceAPITestEnv) do(method, path, body, user string) (int, []byte) {
	e.t.Helper()
	req, err := http.NewRequest(method, e.ts.URL+path, bytes.NewReader([]byte(body)))
	if err != nil {
		e.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.HasSuffix(user, "!admin") {
		req.Header.Set("X-KB-Dev-User", strings.TrimSuffix(user, "!admin"))
		req.Header.Set("X-KB-Dev-Admin", "1")
	} else if user != "" {
		req.Header.Set("X-KB-Dev-User", user)
	}
	resp, err := e.ts.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp.StatusCode, b
}

type listSourcesResponse struct {
	Managed  []store.SourceWithStats `json:"managed"`
	Shared   []store.SourceWithStats `json:"shared"`
	Discover []struct {
		ID          string  `json:"id"`
		DisplayName string  `json:"display_name"`
		Description string  `json:"description"`
		OwnerUserID *string `json:"owner_user_id"`
	} `json:"discover"`
	SecretsEnabled bool `json:"secrets_enabled"`
}

func (e *sourceAPITestEnv) list(user string) listSourcesResponse {
	e.t.Helper()
	code, body := e.do("GET", "/api/sources", "", user)
	if code != 200 {
		e.t.Fatalf("list sources as %s: %d %s", user, code, body)
	}
	var out listSourcesResponse
	if err := json.Unmarshal(body, &out); err != nil {
		e.t.Fatalf("decode list: %v %s", err, body)
	}
	return out
}

func TestSourceAPIPermissionMatrix(t *testing.T) {
	e := newSourceAPITestEnv(t)

	// Alice creates a source; the owner defaults apply.
	code, body := e.do("POST", "/api/sources/github",
		`{"repo_url":"https://github.com/octo/hello","branch":"main","description":"alice repo"}`, "alice")
	if code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	var created struct {
		SourceID string `json:"source_id"`
		Revived  bool   `json:"revived"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.SourceID == "" || created.Revived {
		t.Fatalf("bad create response: %s", body)
	}
	srcID := created.SourceID

	// Owner sees it under managed with full stats and config.
	asAlice := e.list("alice")
	if len(asAlice.Managed) != 1 || len(asAlice.Shared) != 0 || len(asAlice.Discover) != 0 {
		t.Fatalf("owner partition wrong: %+v", asAlice)
	}
	if !asAlice.SecretsEnabled {
		t.Fatal("secrets_enabled must be true when KB_SECRET_KEY is set")
	}
	var cfg githubsource.RepoConfig
	if err := json.Unmarshal(asAlice.Managed[0].Config, &cfg); err != nil {
		t.Fatalf("managed entry must carry config: %v", err)
	}
	if cfg.OwnerGroup != "user:alice" || len(cfg.AllowedUsers) != 1 || cfg.AllowedUsers[0] != "alice" {
		t.Fatalf("owner defaults wrong: %+v", cfg)
	}

	// Another user sees discover-only metadata: no config, no stats.
	asBob := e.list("bob")
	if len(asBob.Managed) != 0 || len(asBob.Shared) != 0 || len(asBob.Discover) != 1 {
		t.Fatalf("stranger partition wrong: %+v", asBob)
	}
	if asBob.Discover[0].Description != "alice repo" || asBob.Discover[0].OwnerUserID == nil ||
		*asBob.Discover[0].OwnerUserID != "alice" {
		t.Fatalf("discover entry wrong: %+v", asBob.Discover[0])
	}

	// Admin manages everything.
	asAdmin := e.list("carol!admin")
	if len(asAdmin.Managed) != 1 {
		t.Fatalf("admin partition wrong: %+v", asAdmin)
	}

	// Dedupe: the same repo from bob conflicts and names the existing source.
	code, body = e.do("POST", "/api/sources/github",
		`{"owner":"octo","repo":"hello","branch":"main"}`, "bob")
	if code != 409 {
		t.Fatalf("dedupe must conflict: %d %s", code, body)
	}
	var conflict struct {
		Existing struct {
			ID string `json:"id"`
		} `json:"existing"`
	}
	if err := json.Unmarshal(body, &conflict); err != nil || conflict.Existing.ID != srcID {
		t.Fatalf("conflict must carry the existing source: %s", body)
	}

	// Manage endpoints reject non-owners...
	patch := `{"owner":"octo","repo":"hello","branch":"dev","allowed_users":["alice"]}`
	if code, body = e.do("PATCH", "/api/sources/"+srcID, patch, "bob"); code != 403 {
		t.Fatalf("stranger patch must be 403: %d %s", code, body)
	}
	if code, body = e.do("DELETE", "/api/sources/"+srcID, "", "bob"); code != 403 {
		t.Fatalf("stranger delete must be 403: %d %s", code, body)
	}
	if code, body = e.do("PUT", "/api/sources/"+srcID+"/secret", `{"value":"x"}`, "bob"); code != 403 {
		t.Fatalf("stranger secret write must be 403: %d %s", code, body)
	}
	// ...allow the owner...
	if code, body = e.do("PATCH", "/api/sources/"+srcID, patch, "alice"); code != 200 {
		t.Fatalf("owner patch: %d %s", code, body)
	}
	// ...and allow an admin.
	if code, body = e.do("PATCH", "/api/sources/"+srcID, patch, "carol!admin"); code != 200 {
		t.Fatalf("admin patch: %d %s", code, body)
	}
	// Repo identity is immutable through update.
	if code, body = e.do("PATCH", "/api/sources/"+srcID,
		`{"owner":"octo","repo":"other","branch":"main"}`, "alice"); code != 400 {
		t.Fatalf("repo identity change must be 400: %d %s", code, body)
	}

	// Sharing: adding bob to allowed_users moves the source to his shared list
	// and unlocks the runs endpoint.
	share := `{"owner":"octo","repo":"hello","branch":"dev","allowed_users":["alice","bob"]}`
	if code, body = e.do("PATCH", "/api/sources/"+srcID, share, "alice"); code != 200 {
		t.Fatalf("share patch: %d %s", code, body)
	}
	asBob = e.list("bob")
	if len(asBob.Shared) != 1 || len(asBob.Discover) != 0 {
		t.Fatalf("shared partition wrong: %+v", asBob)
	}
	if code, body = e.do("GET", "/api/sources/"+srcID+"/runs", "", "bob"); code != 200 {
		t.Fatalf("reader runs: %d %s", code, body)
	}
	// A discover-only stranger cannot read runs.
	if code, body = e.do("GET", "/api/sources/"+srcID+"/runs", "", "dave"); code != 403 {
		t.Fatalf("stranger runs must be 403: %d %s", code, body)
	}

	// Delete: owner soft-deletes; the source vanishes from every list and a
	// re-create revives the same id.
	if code, body = e.do("DELETE", "/api/sources/"+srcID, "", "alice"); code != 200 {
		t.Fatalf("owner delete: %d %s", code, body)
	}
	if got := len(e.list("alice").Managed); got != 0 {
		t.Fatalf("deleted source still managed: %d", got)
	}
	code, body = e.do("POST", "/api/sources/github",
		`{"owner":"octo","repo":"hello","branch":"main"}`, "alice")
	if code != 200 {
		t.Fatalf("re-create: %d %s", code, body)
	}
	var recreated struct {
		SourceID string `json:"source_id"`
		Revived  bool   `json:"revived"`
	}
	if err := json.Unmarshal(body, &recreated); err != nil || !recreated.Revived || recreated.SourceID != srcID {
		t.Fatalf("re-create must revive the same id: %s", body)
	}
}

func TestSourceAPISecretAndSync(t *testing.T) {
	e := newSourceAPITestEnv(t)

	code, body := e.do("POST", "/api/sources/github",
		`{"owner":"octo","repo":"hello","branch":"main","token":"ghp_alice-token"}`, "alice")
	if code != 200 {
		t.Fatalf("create with token: %d %s", code, body)
	}
	var created struct {
		SourceID string `json:"source_id"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	srcID := created.SourceID

	// The token is stored encrypted and never comes back out.
	kind, blob, err := e.st.GetSourceSecret(context.Background(), srcID)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "github_pat" || strings.Contains(string(blob), "ghp_alice-token") {
		t.Fatalf("secret must be encrypted at rest: %q %q", kind, blob)
	}
	listed := e.list("alice")
	if len(listed.Managed) != 1 || !listed.Managed[0].HasSecret {
		t.Fatalf("has_secret must surface: %+v", listed)
	}
	if strings.Contains(string(listed.Managed[0].Config), "ghp_alice-token") {
		t.Fatal("config must not contain the token")
	}

	// Secret rotation and removal are owner-only (403 covered in the matrix).
	if code, body = e.do("PUT", "/api/sources/"+srcID+"/secret", `{"value":"ghp_rotated"}`, "alice"); code != 200 {
		t.Fatalf("rotate secret: %d %s", code, body)
	}
	if code, body = e.do("DELETE", "/api/sources/"+srcID+"/secret", "", "alice"); code != 200 {
		t.Fatalf("delete secret: %d %s", code, body)
	}
	if _, _, err := e.st.GetSourceSecret(context.Background(), srcID); err == nil {
		t.Fatal("secret must be gone after delete")
	}

	// Sync runs through the wired GitHubSyncOne with the source id.
	var syncedID string
	e.api.GitHubSyncOne = func(_ context.Context, id string) (githubsource.SyncStats, error) {
		syncedID = id
		return githubsource.SyncStats{}, nil
	}
	if code, body = e.do("POST", "/api/sources/"+srcID+"/sync", "", "alice"); code != 200 {
		t.Fatalf("owner sync: %d %s", code, body)
	}
	if syncedID != srcID {
		t.Fatalf("sync called with %q, want %q", syncedID, srcID)
	}
	if code, body = e.do("POST", "/api/sources/"+srcID+"/sync", "", "bob"); code != 403 {
		t.Fatalf("stranger sync must be 403: %d %s", code, body)
	}
}
