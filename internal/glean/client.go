// Package glean implements the minimal Glean Client API fallback.
//
// We use the normal Search API (never the privileged admin search) and pass
// the authenticated user's email in X-Glean-ActAs when a global token is
// configured. Glean remains the authority for permissions on its own results.
package glean

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const defaultTimeout = 4 * time.Second

type Client struct {
	BaseURL     string // e.g. https://instance-be.glean.com
	Token       string
	GlobalToken bool
	HTTP        *http.Client
}

type Result struct {
	Title      string `json:"title"`
	URL        string `json:"url"`
	Snippet    string `json:"snippet,omitempty"`
	Datasource string `json:"datasource,omitempty"`
	DocumentID string `json:"document_id,omitempty"`
}

type searchRequest struct {
	Query    string `json:"query"`
	PageSize int    `json:"pageSize"`
}

type searchResponse struct {
	Results []struct {
		Title    string `json:"title"`
		URL      string `json:"url"`
		Snippets []struct {
			Snippet string `json:"snippet"`
			Text    string `json:"text"`
		} `json:"snippets"`
		Metadata struct {
			Datasource string `json:"datasource"`
			DocumentID string `json:"documentId"`
		} `json:"metadata"`
	} `json:"results"`
}

// Search calls POST /rest/api/v1/search with the current user's identity.
// userEmail must come from the authenticated principal, never from a request
// body. For a user-scoped token GlobalToken must be false; for a global token
// GlobalToken must be true and X-Glean-ActAs is mandatory.
func (c *Client) Search(ctx context.Context, userEmail, query string, limit int) ([]Result, error) {
	if c == nil || strings.TrimSpace(c.BaseURL) == "" || c.Token == "" {
		return nil, fmt.Errorf("glean client is not configured")
	}
	if strings.TrimSpace(userEmail) == "" {
		return nil, fmt.Errorf("user email is required for Glean fallback")
	}
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}
	body, err := json.Marshal(searchRequest{Query: query, PageSize: limit})
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(c.BaseURL, "/") + "/rest/api/v1/search"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.GlobalToken {
		req.Header.Set("X-Glean-ActAs", userEmail)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: defaultTimeout}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return nil, fmt.Errorf("glean search: status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var parsed searchResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("glean search: decode: %w", err)
	}
	out := make([]Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		if r.Title == "" && r.URL == "" {
			continue
		}
		snip := ""
		for _, s := range r.Snippets {
			snip = s.Text
			if snip == "" {
				snip = s.Snippet
			}
			if snip != "" {
				break
			}
		}
		out = append(out, Result{
			Title: r.Title, URL: r.URL, Snippet: snip,
			Datasource: r.Metadata.Datasource, DocumentID: r.Metadata.DocumentID,
		})
	}
	return out, nil
}
