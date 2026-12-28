// Package githubsource imports Markdown files from GitHub Cloud repositories.
// It never writes to GitHub.
package githubsource

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.github.com"

// Client is a small read-only GitHub REST API client. Token is optional for
// public repositories but required for private/internal repos.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func NewClient(token string) *Client {
	return &Client{BaseURL: defaultBaseURL, Token: token, HTTP: &http.Client{Timeout: 120 * time.Second}}
}

type CommitInfo struct {
	SHA  string
	Date time.Time
}

func (c *Client) do(ctx context.Context, method, path string) (*http.Response, error) {
	if c.HTTP == nil {
		c.HTTP = http.DefaultClient
	}
	base := c.BaseURL
	if base == "" {
		base = defaultBaseURL
	}
	u := strings.TrimRight(base, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "teamkb-github-connector")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	return c.HTTP.Do(req)
}

func (c *Client) getJSON(ctx context.Context, path string, dst any) error {
	resp, err := c.do(ctx, http.MethodGet, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("github GET %s: status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// DefaultBranch returns the repository's default branch.
func (c *Client) DefaultBranch(ctx context.Context, owner, repo string) (string, error) {
	var out struct {
		DefaultBranch string `json:"default_branch"`
	}
	path := fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo))
	if err := c.getJSON(ctx, path, &out); err != nil {
		return "", err
	}
	if out.DefaultBranch == "" {
		return "", fmt.Errorf("github repo %s/%s has no default_branch", owner, repo)
	}
	return out.DefaultBranch, nil
}

// Commit returns the SHA and committer date for a branch, tag, or SHA.
func (c *Client) Commit(ctx context.Context, owner, repo, ref string) (CommitInfo, error) {
	var out struct {
		SHA    string `json:"sha"`
		Commit struct {
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
			Author struct {
				Date time.Time `json:"date"`
			} `json:"author"`
		} `json:"commit"`
	}
	path := fmt.Sprintf("/repos/%s/%s/commits/%s",
		url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(ref))
	if err := c.getJSON(ctx, path, &out); err != nil {
		return CommitInfo{}, err
	}
	if out.SHA == "" {
		return CommitInfo{}, fmt.Errorf("github commit has no sha for %s/%s@%s", owner, repo, ref)
	}
	date := out.Commit.Committer.Date
	if date.IsZero() {
		date = out.Commit.Author.Date
	}
	return CommitInfo{SHA: out.SHA, Date: date}, nil
}

// Tarball opens the repository tarball at ref. Caller must close the reader.
func (c *Client) Tarball(ctx context.Context, owner, repo, ref string) (io.ReadCloser, error) {
	path := fmt.Sprintf("/repos/%s/%s/tarball/%s",
		url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(ref))
	resp, err := c.do(ctx, http.MethodGet, path)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		return nil, fmt.Errorf("github tarball %s/%s@%s: status %d: %s",
			owner, repo, ref, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return resp.Body, nil
}
