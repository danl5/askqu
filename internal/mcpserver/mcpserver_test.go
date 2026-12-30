package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"teamkb/internal/indexing"
	"teamkb/internal/retrieval"
	"teamkb/internal/store"
)

type headerRT struct {
	base   http.RoundTripper
	header http.Header
}

func (h *headerRT) RoundTrip(req *http.Request) (*http.Response, error) {
	r2 := req.Clone(req.Context())
	for k, vv := range h.header {
		for _, v := range vv {
			r2.Header.Add(k, v)
		}
	}
	base := h.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(r2)
}

func TestMCPToolsEndToEnd(t *testing.T) {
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
	if err := st.UpsertUser(ctx, "alice", "alice@example.test", "Alice"); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUserToKBGroup(ctx, "alice", "all-employees"); err != nil {
		t.Fatal(err)
	}
	rec, _, err := st.CreateNativeDocument(ctx, store.CreateNativeInput{
		SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
		Title: "MCP Retry Guide", Summary: "How retries work",
		DocType: "howto", ContentMarkdown: "# Retry Guide\n\nUse `retry_after`.\n\n## Backoff\n\nUse exponential backoff with jitter.",
		Domain: []string{"compute"}, OwnerType: "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	idx := indexing.NewIndexer(st, nil)
	if err := idx.IndexDocument(ctx, rec.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.PublishNativeDocument(ctx, rec.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	ret := &retrieval.Service{Store: st}
	srv := NewServer(st, ret, true, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mux := http.NewServeMux()
	mux.Handle("/mcp", srv.Handler())
	ts := httptest.NewServer(mux)
	defer ts.Close()

	hc := &http.Client{Transport: &headerRT{header: http.Header{"X-Kb-Dev-User": {"alice"}}}}
	client := mcp.NewClient(&mcp.Implementation{Name: "mcptest", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: ts.URL + "/mcp", HTTPClient: hc, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tl := range tools.Tools {
		names[tl.Name] = true
	}
	for _, want := range []string{"kb_search", "kb_outline", "kb_read", "kb_list"} {
		if !names[want] {
			t.Fatalf("missing tool %s (have %v)", want, names)
		}
	}
	searchRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "kb_search", Arguments: map[string]any{"query": "retry_after"}})
	if err != nil {
		t.Fatalf("kb_search: %v", err)
	}
	if searchRes.IsError {
		t.Fatalf("kb_search tool error: %s", firstText(searchRes))
	}
	var sr retrieval.Response
	if err := decodeStructured(searchRes, &sr); err != nil {
		t.Fatalf("decode kb_search: %v (text=%s)", err, firstText(searchRes))
	}
	if len(sr.Results) == 0 || sr.Results[0].Document.ID != rec.ID {
		t.Fatalf("unexpected search result: %+v", sr)
	}
	// Filters pass through to retrieval: a non-matching doc_type excludes the
	// doc; a matching domain keeps it.
	filtered, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "kb_search", Arguments: map[string]any{"query": "retry_after", "doc_type": "runbook"}})
	if err != nil || filtered.IsError {
		t.Fatalf("kb_search with filter: %v %s", err, firstText(filtered))
	}
	var fr retrieval.Response
	if err := decodeStructured(filtered, &fr); err != nil {
		t.Fatalf("decode filtered kb_search: %v", err)
	}
	if len(fr.Results) != 0 {
		t.Fatalf("non-matching doc_type filter must exclude all results, got %+v", fr.Results)
	}
	kept, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "kb_search", Arguments: map[string]any{"query": "retry_after", "domain": "compute"}})
	if err != nil || kept.IsError {
		t.Fatalf("kb_search with domain filter: %v %s", err, firstText(kept))
	}
	if !containsText(kept, "MCP Retry Guide") {
		t.Fatalf("matching domain filter should keep the doc: %s", firstText(kept))
	}
	anchor := sr.Results[0].Sections[0].Anchor
	outRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "kb_outline", Arguments: map[string]any{"doc_id": rec.ID}})
	if err != nil || outRes.IsError {
		t.Fatalf("kb_outline: %v %s", err, firstText(outRes))
	}
	readRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "kb_read", Arguments: map[string]any{"doc_id": rec.ID, "anchor": anchor}})
	if err != nil || readRes.IsError {
		t.Fatalf("kb_read: %v %s", err, firstText(readRes))
	}
	if !containsText(readRes, "retry_after") {
		t.Fatalf("kb_read did not return section body: %s", firstText(readRes))
	}
	listRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "kb_list", Arguments: map[string]any{"domain": "compute"}})
	if err != nil || listRes.IsError {
		t.Fatalf("kb_list: %v %s", err, firstText(listRes))
	}
	if !containsText(listRes, "MCP Retry Guide") {
		t.Fatalf("kb_list missing document: %s", firstText(listRes))
	}
	// Permission still gates reads: bob has only all-employees access, but the
	// doc is all-employees too, so use a nonexistent/invalid id for a safe
	// negative check.
	badRes, _ := session.CallTool(ctx, &mcp.CallToolParams{Name: "kb_read", Arguments: map[string]any{"doc_id": "00000000-0000-0000-0000-000000000000", "anchor": "x"}})
	if badRes != nil && !badRes.IsError {
		t.Fatal("unknown doc id must be a tool error")
	}
	// Personal access token is accepted as the per-user credential for MCP.
	rawToken, _, err := st.CreateAPIToken(ctx, "alice", "mcp-test", 30)
	if err != nil {
		t.Fatalf("create API token: %v", err)
	}
	tokenHC := &http.Client{Transport: &headerRT{header: http.Header{"Authorization": {"Bearer " + rawToken}}}}
	tokenClient := mcp.NewClient(&mcp.Implementation{Name: "mcptest-token", Version: "0.1.0"}, nil)
	tokenSession, err := tokenClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: ts.URL + "/mcp", HTTPClient: tokenHC, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect with bearer token: %v", err)
	}
	defer tokenSession.Close()
	tokenSearch, err := tokenSession.CallTool(ctx, &mcp.CallToolParams{Name: "kb_search", Arguments: map[string]any{"query": "retry_after"}})
	if err != nil || tokenSearch.IsError {
		t.Fatalf("bearer kb_search failed: %v %s", err, firstText(tokenSearch))
	}
}

func firstText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}

func decodeStructured(res *mcp.CallToolResult, dst any) error {
	if res.StructuredContent != nil {
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, dst); err == nil {
			return nil
		}
	}
	return json.Unmarshal([]byte(firstText(res)), dst)
}

func containsText(res *mcp.CallToolResult, sub string) bool {
	if res == nil {
		return false
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok && strings.Contains(tc.Text, sub) {
			return true
		}
	}
	return false
}
