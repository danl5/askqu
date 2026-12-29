package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"teamkb/internal/indexing"
	"teamkb/internal/retrieval"
	"teamkb/internal/store"
)

func TestPersonalTokenAuthFlow(t *testing.T) {
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "0001_init.sql"); err != nil {
		t.Fatal(err)
	}
	// token migration does not require pgvector
	if err := st.Migrate(ctx, "0003_api_tokens.sql"); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "0005_summary_generation.sql"); err != nil {
		t.Fatal(err)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	api := NewServer(st, boot, true, slog.New(slog.NewTextHandler(io.Discard, nil)))
	api.Indexer = indexing.NewIndexer(st, nil)
	api.Retrieval = &retrieval.Service{Store: st}
	ts := httptest.NewServer(api.Handler())
	defer ts.Close()

	do := func(method, path, body, authHeader, devUser string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, bytes.NewReader([]byte(body)))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		if devUser != "" {
			req.Header.Set("X-KB-Dev-User", devUser)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, b
	}
	resp, body := do("GET", "/api/me", "", "", "alice")
	if resp.StatusCode != 200 {
		t.Fatalf("dev auth: %d %s", resp.StatusCode, body)
	}
	resp, body = do("POST", "/api/tokens", `{"name":"mcp-laptop","expires_in_days":30}`, "", "alice")
	if resp.StatusCode != 201 {
		t.Fatalf("create token: %d %s", resp.StatusCode, body)
	}
	var created struct {
		Token string `json:"token"`
		Info  struct {
			ID string `json:"id"`
		} `json:"api_token"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.Token == "" || created.Info.ID == "" {
		t.Fatalf("bad token response: %s", body)
	}
	resp, body = do("GET", "/api/me", "", "Bearer "+created.Token, "")
	if resp.StatusCode != 200 {
		t.Fatalf("bearer auth: %d %s", resp.StatusCode, body)
	}
	var me struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(body, &me)
	if me.ID != "alice" {
		t.Fatalf("token principal = %q", me.ID)
	}
	resp, body = do("DELETE", "/api/tokens/"+created.Info.ID, "", "Bearer "+created.Token, "")
	if resp.StatusCode != 204 {
		t.Fatalf("revoke: %d %s", resp.StatusCode, body)
	}
	resp, _ = do("GET", "/api/me", "", "Bearer "+created.Token, "")
	if resp.StatusCode != 401 {
		t.Fatalf("revoked token still authenticates: %d", resp.StatusCode)
	}
	// A read-only token cannot guess another user's token list.
	resp, _ = do("GET", "/api/tokens", "", "Bearer "+created.Token, "")
	if resp.StatusCode != 401 {
		t.Fatalf("revoked token should fail all endpoints: %d", resp.StatusCode)
	}
}
