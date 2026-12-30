// Command kbevalseed creates the fixed 1.0 retrieval-evaluation corpus in a
// disposable PostgreSQL database and writes a document-key -> UUID manifest.
//
//	KB_DATABASE_URL=postgres://.../kb_eval?sslmode=disable \
//	KB_EMBEDDING_MODE=http ... \
//	go run ./cmd/kbevalseed -fixtures eval/fixtures/corpus.1.0.json \
//	  -manifest eval/baseline-manifest.json -reset
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"

	"teamkb/internal/chunker"
	"teamkb/internal/embedding"
	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

type fixtureDoc struct {
	Key             string   `json:"key"`
	Title           string   `json:"title"`
	Summary         string   `json:"summary"`
	DocType         string   `json:"doc_type"`
	Domain          []string `json:"domain"`
	Audience        []string `json:"audience"`
	AppliesTo       []string `json:"applies_to"`
	Tags            []string `json:"tags"`
	ContentMarkdown string   `json:"content_markdown"`
	RestrictedGroup string   `json:"restricted_group,omitempty"`
	Deprecated      bool     `json:"deprecated,omitempty"`
}

type manifest struct {
	Docs    map[string]string   `json:"docs"`
	Anchors map[string][]string `json:"anchors,omitempty"`
	Titles  map[string]string   `json:"titles,omitempty"`
}

func main() {
	fixturesPath := flag.String("fixtures", "eval/fixtures/corpus.1.0.json", "fixture corpus JSON")
	manifestPath := flag.String("manifest", "eval/baseline-manifest.json", "write doc-key -> uuid manifest here")
	reset := flag.Bool("reset", false, "drop and recreate public schema (disposable *_eval database only)")
	workers := flag.Int("workers", 1, "concurrent index/publish workers (keeps deterministic IDs and manifest)")
	flag.Parse()
	dsn := os.Getenv("KB_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "KB_DATABASE_URL is required")
		os.Exit(2)
	}
	if !*reset {
		fmt.Fprintln(os.Stderr, "-reset is required; this command is for a disposable evaluation database")
		os.Exit(2)
	}
	u, err := url.Parse(dsn)
	if err != nil || !strings.Contains(u.Path, "eval") {
		fmt.Fprintln(os.Stderr, "refusing to reset a database whose URL path does not contain 'eval'")
		os.Exit(2)
	}
	body, err := os.ReadFile(*fixturesPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read fixtures:", err)
		os.Exit(1)
	}
	var docs []fixtureDoc
	if err := json.Unmarshal(body, &docs); err != nil {
		fmt.Fprintln(os.Stderr, "parse fixtures:", err)
		os.Exit(1)
	}
	if len(docs) == 0 {
		fmt.Fprintln(os.Stderr, "empty fixture file")
		os.Exit(1)
	}
	seen := map[string]bool{}
	for i, d := range docs {
		if d.Key == "" || d.Title == "" || d.ContentMarkdown == "" || seen[d.Key] {
			fmt.Fprintf(os.Stderr, "fixture %d has empty required fields or duplicate key\n", i)
			os.Exit(1)
		}
		seen[d.Key] = true
	}
	emb, err := embedding.FromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "embedding configuration:", err)
		os.Exit(2)
	}
	if emb == nil {
		fmt.Fprintln(os.Stderr, "baseline seeding requires an embedding provider (dense channel is part of the baseline)")
		os.Exit(2)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open database:", err)
		os.Exit(1)
	}
	defer st.Close()
	if _, err := st.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		fmt.Fprintln(os.Stderr, "reset schema:", err)
		os.Exit(1)
	}
	if err := st.Migrate(ctx, ""); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bootstrap:", err)
		os.Exit(1)
	}
	if err := st.UpsertUser(ctx, "alice", "alice@eval.local", "Alice"); err != nil {
		fmt.Fprintln(os.Stderr, "seed user:", err)
		os.Exit(1)
	}
	if err := st.AddUserToKBGroup(ctx, "alice", "all-employees"); err != nil {
		fmt.Fprintln(os.Stderr, "seed user group:", err)
		os.Exit(1)
	}
	secretGroupID, err := st.EnsureGroup(ctx, "security-secret", "eval restricted group")
	if err != nil {
		fmt.Fprintln(os.Stderr, "seed restricted group:", err)
		os.Exit(1)
	}
	idx := indexing.NewIndexer(st, emb)
	m := manifest{Docs: map[string]string{}, Anchors: map[string][]string{}, Titles: map[string]string{}}
	type createdDoc struct {
		fixture fixtureDoc
		id      string
	}
	created := make([]createdDoc, 0, len(docs))
	for _, d := range docs {
		rec, _, err := st.CreateNativeDocument(ctx, store.CreateNativeInput{
			ID:      deterministicEvalID(d.Key),
			SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
			Title: d.Title, Summary: d.Summary, DocType: d.DocType,
			ContentMarkdown: d.ContentMarkdown, Domain: d.Domain, Audience: d.Audience,
			AppliesTo: d.AppliesTo, OwnerType: "group", OwnerID: boot.AllEmployeesGroupID,
			Creator: "kbevalseed",
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "create %s: %v\n", d.Key, err)
			os.Exit(1)
		}
		if len(d.Tags) > 0 {
			if err := st.SetDocumentTags(ctx, rec.ID, d.Tags, "import", "kbevalseed"); err != nil {
				fmt.Fprintf(os.Stderr, "tags %s: %v\n", d.Key, err)
				os.Exit(1)
			}
		}
		if d.RestrictedGroup != "" {
			// The fixture may name either the seeded security-secret group or
			// another group that the seeder creates on demand.
			gid, err := st.GroupIDByName(ctx, d.RestrictedGroup)
			if err != nil {
				gid, err = st.EnsureGroup(ctx, d.RestrictedGroup, "eval restricted group")
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "restricted group %s: %v\n", d.Key, err)
				os.Exit(1)
			}
			if err := st.UpdateVisibility(ctx, rec.ID, "restricted", []string{gid}, nil, "kbevalseed"); err != nil {
				fmt.Fprintf(os.Stderr, "visibility %s: %v\n", d.Key, err)
				os.Exit(1)
			}
		}
		m.Docs[d.Key] = rec.ID
		m.Titles[d.Key] = d.Title
		chunks := chunker.SplitWithSummary(d.Title, d.Summary, d.ContentMarkdown)
		for _, c := range chunks {
			m.Anchors[d.Key] = append(m.Anchors[d.Key], c.Anchor)
		}
		created = append(created, createdDoc{fixture: d, id: rec.ID})
	}

	indexOne := func(cd createdDoc) error {
		if err := idx.IndexDocument(ctx, cd.id); err != nil {
			return fmt.Errorf("index %s: %w", cd.fixture.Key, err)
		}
		if err := st.PublishNativeDocument(ctx, cd.id, "kbevalseed"); err != nil {
			return fmt.Errorf("publish %s: %w", cd.fixture.Key, err)
		}
		if cd.fixture.Deprecated {
			if err := st.SetLifecycle(ctx, cd.id, "deprecated", "", "kbevalseed"); err != nil {
				return fmt.Errorf("deprecate %s: %w", cd.fixture.Key, err)
			}
		}
		return nil
	}
	if *workers <= 1 {
		for _, cd := range created {
			if err := indexOne(cd); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		}
	} else {
		jobs := make(chan createdDoc)
		errs := make(chan error, len(created))
		var wg sync.WaitGroup
		for i := 0; i < *workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for cd := range jobs {
					if err := indexOne(cd); err != nil {
						errs <- err
					}
				}
			}()
		}
		for _, cd := range created {
			jobs <- cd
		}
		close(jobs)
		wg.Wait()
		close(errs)
		if err := <-errs; err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	out, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(*manifestPath, append(out, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "write manifest:", err)
		os.Exit(1)
	}
	fmt.Printf("seeded %d documents; manifest: %s\n", len(docs), *manifestPath)
	_ = secretGroupID
}

// deterministicEvalID keeps document UUIDs stable across reseeds so retrieval
// tie-breaking (and therefore the committed baseline report) is reproducible.
func deterministicEvalID(key string) string {
	h := sha256.Sum256([]byte("teamkb-eval-v1:" + key))
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}
