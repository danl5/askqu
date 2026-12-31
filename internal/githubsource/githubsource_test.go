package githubsource

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func makeTarball(t *testing.T, prefix string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if prefix == "" {
		prefix = "acme-compute-abc/"
	}
	for name, body := range files {
		h := &tar.Header{Name: prefix + name, Mode: 0644, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadMarkdownTarball(t *testing.T) {
	data := makeTarball(t, "", map[string]string{
		"README.md":        "# Readme",
		"docs/guide.md":    "# Guide",
		"docs/diagram.png": "not markdown",
		"docs/notes.txt":   "skip",
	})
	files, err := ReadMarkdownTarball(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("got %d files, want 2", len(files))
	}
	seen := map[string]string{}
	for _, f := range files {
		seen[f.Path] = string(f.Data)
	}
	if seen["README.md"] != "# Readme" || seen["docs/guide.md"] != "# Guide" {
		t.Fatalf("tar contents wrong: %+v", seen)
	}
}

func TestDeriveMetadata(t *testing.T) {
	cfg := RepoConfig{Domain: "compute"}
	md := "---\ntitle: From FM\ntype: runbook\nsummary: A summary\ndomain: payments\naudience: [sre, eng]\napplies_to: v2\n---\n# Ignored H1\nbody"
	seed := deriveMetadata("docs/a.md", []byte(md), cfg)
	if seed.Title != "From FM" || seed.DocType != "runbook" || seed.Summary != "A summary" {
		t.Fatalf("bad seed: %+v", seed)
	}
	if len(seed.Domain) != 1 || seed.Domain[0] != "payments" || len(seed.Audience) != 2 {
		t.Fatalf("bad list metadata: %+v", seed)
	}
	seed2 := deriveMetadata("docs/retry-guide.md", []byte("# Retry guide\nbody"), cfg)
	if seed2.Title != "Retry guide" || seed2.DocType != "note" || seed2.Domain[0] != "compute" {
		t.Fatalf("fallback seed wrong: %+v", seed2)
	}
}

func TestDefaultTagsAndPathMetadata(t *testing.T) {
	cfg := RepoConfig{Domain: "compute"}
	seed := deriveMetadata("docs/runbooks/payment-retry.md", []byte("# Payment retry runbook\nbody"), cfg)
	if seed.DocType != "runbook" {
		t.Fatalf("path doc type = %q, want runbook", seed.DocType)
	}
	for _, want := range []string{"runbook", "payment", "retry"} {
		found := false
		for _, got := range seed.Tags {
			if got == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("auto tags %v missing %q", seed.Tags, want)
		}
	}

	seed = deriveMetadata("docs/adr/0007-storage.md", []byte("# Storage choices\nbody"), cfg)
	if seed.DocType != "adr" || seed.Tags[0] != "adr" {
		t.Fatalf("ADR path inference: %+v", seed)
	}

	seed = deriveMetadata("docs/runbooks/retry.md", []byte("---\ntype: faq\ntags: [custom]\n---\n# Retry FAQ"), cfg)
	if seed.DocType != "faq" || len(seed.Tags) != 1 || seed.Tags[0] != "custom" {
		t.Fatalf("frontmatter must win: %+v", seed)
	}

	cfg2 := RepoConfig{
		Domain: "compute", DefaultTags: []string{"repo-default"},
		PathTagRules: []PathTagRule{{Prefix: "docs/adr/", Tags: []string{"architecture"}, DocType: "adr"}},
	}
	seed = deriveMetadata("docs/adr/0007-storage.md", []byte("# Storage choices"), cfg2)
	if seed.DocType != "adr" || len(seed.Tags) != 2 || seed.Tags[0] != "repo-default" || seed.Tags[1] != "architecture" {
		t.Fatalf("repo/path defaults: %+v", seed)
	}
}

func TestConfigNormalizeAndParse(t *testing.T) {
	raw := `[{"owner":"acme","repo":"compute","owner_group":"compute","default_group":"all-employees","domain":"compute"}]`
	cfgs, err := ParseRepoConfigs(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfgs) != 1 || cfgs[0].SpaceName != "github:acme/compute" {
		t.Fatalf("bad config normalization: %+v", cfgs)
	}
	if _, err := ParseRepoConfigs(`[{"owner":"acme","repo":"compute"}]`); err == nil {
		t.Fatal("missing owner_group must be rejected")
	}
}

func TestClientMetadata(t *testing.T) {
	tarball := makeTarball(t, "acme-compute-abc/", map[string]string{"README.md": "# Hi"})
	var sawAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer secret" {
			sawAuth = true
		}
		switch r.URL.Path {
		case "/repos/acme/compute":
			_, _ = io.WriteString(w, `{"default_branch":"main"}`)
		case "/repos/acme/compute/commits/main":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sha":    "abc123",
				"commit": map[string]any{"committer": map[string]string{"date": "2026-01-02T03:04:05Z"}},
			})
		case "/repos/acme/compute/tarball/abc123":
			_, _ = w.Write(tarball)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: "secret", HTTP: srv.Client()}
	br, err := c.DefaultBranch(context.Background(), "acme", "compute")
	if err != nil || br != "main" {
		t.Fatalf("default branch: %q %v", br, err)
	}
	ci, err := c.Commit(context.Background(), "acme", "compute", "main")
	if err != nil || ci.SHA != "abc123" || ci.Date.Year() != 2026 {
		t.Fatalf("commit: %+v %v", ci, err)
	}
	rc, err := c.Tarball(context.Background(), "acme", "compute", "abc123")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	if len(data) != len(tarball) {
		t.Fatal("tarball bytes differ")
	}
	if !sawAuth {
		t.Fatal("token not sent")
	}
}

// fakeGitHub serves a mutable snapshot for syncer integration tests.
type fakeGitHub struct {
	mu    sync.Mutex
	sha   string
	files map[string]string
}

func (f *fakeGitHub) snapshot() (string, map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make(map[string]string, len(f.files))
	for k, v := range f.files {
		cp[k] = v
	}
	return f.sha, cp
}

func (f *fakeGitHub) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// /repos/{owner}/{repo}[/{commits|tarball}/{ref}] — any owner/repo.
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/repos/"), "/")
		if len(parts) < 2 {
			http.NotFound(w, r)
			return
		}
		resource := ""
		if len(parts) > 2 {
			resource = parts[2]
		}
		switch resource {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]string{"default_branch": "main"})
		case "commits":
			sha, _ := f.snapshot()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sha":    sha,
				"commit": map[string]any{"committer": map[string]string{"date": time.Now().UTC().Format(time.RFC3339)}},
			})
		case "tarball":
			sha, files := f.snapshot()
			w.Write(makeTarball(t, fmt.Sprintf("%s-%s-%s/", parts[0], parts[1], sha), files))
		default:
			http.NotFound(w, r)
		}
	})
}
