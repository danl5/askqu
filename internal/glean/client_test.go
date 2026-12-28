package glean

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchUsesActAsAndNormalSearchEndpoint(t *testing.T) {
	var sawPath, sawAuth, sawActAs string
	var pageSize int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawPath = r.URL.Path
		sawAuth = r.Header.Get("Authorization")
		sawActAs = r.Header.Get("X-Glean-ActAs")
		var req searchRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		pageSize = req.PageSize
		_, _ = w.Write([]byte(`{"results":[{"title":"Quarterly planning","url":"https://glean.example/q4","snippets":[{"text":"plan text"}],"metadata":{"datasource":"gdrive","documentId":"doc-9"}}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: "secret", GlobalToken: true, HTTP: srv.Client()}
	got, err := c.Search(context.Background(), "alice@example.com", "quarterly planning", 7)
	if err != nil {
		t.Fatal(err)
	}
	if sawPath != "/rest/api/v1/search" || sawActAs != "alice@example.com" || sawAuth != "Bearer secret" || pageSize != 7 {
		t.Fatalf("bad request: path=%q auth=%q actAs=%q pageSize=%d", sawPath, sawAuth, sawActAs, pageSize)
	}
	if len(got) != 1 || got[0].Title != "Quarterly planning" || got[0].Snippet != "plan text" || got[0].Datasource != "gdrive" {
		t.Fatalf("bad parse: %+v", got)
	}
}

func TestSearchRejectsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: "x", GlobalToken: true, HTTP: srv.Client()}
	if _, err := c.Search(context.Background(), "a@b.c", "q", 1); err == nil {
		t.Fatal("HTTP 403 must produce an error")
	}
}
