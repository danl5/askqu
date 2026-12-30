// Command kbevalseed creates the fixed retrieval-evaluation corpus in a
// disposable PostgreSQL database and writes a document-key -> UUID manifest.
//
//	KB_DATABASE_URL=postgres://.../kb_eval?sslmode=disable \
//	KB_EMBEDDING_MODE=http ... \
//	go run ./cmd/kbevalseed -fixtures eval/fixtures/corpus.1.0.json \
//	  -manifest eval/baseline-manifest.json -reset
//
// Beyond plain documents the fixture may carry feature-slice metadata:
// lifecycle (draft/deprecated/superseded/source_deleted), a source-ACL
// override (or a missing snapshot for fail-closed cases), a summary_source
// override, and stale_summary (simulates an edit after summary generation).
// Extra principals come from -principals (JSON); alice/all-employees and the
// security-secret group are always seeded for backwards compatibility.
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

// sourceACLSpec overrides the allow-all snapshot native documents get by
// default. Missing deletes the snapshot row (fail-closed cases); Valid nil
// means true.
type sourceACLSpec struct {
	AllowAll      bool     `json:"allow_all"`
	AllowedUsers  []string `json:"allowed_users"`
	AllowedGroups []string `json:"allowed_groups"`
	Valid         *bool    `json:"valid"`
	Missing       bool     `json:"missing"`
	InvalidReason string   `json:"invalid_reason,omitempty"`
}

type fixtureDoc struct {
	Key             string         `json:"key"`
	Title           string         `json:"title"`
	Summary         string         `json:"summary"`
	DocType         string         `json:"doc_type"`
	Domain          []string       `json:"domain"`
	Audience        []string       `json:"audience"`
	AppliesTo       []string       `json:"applies_to"`
	Tags            []string       `json:"tags"`
	ContentMarkdown string         `json:"content_markdown"`
	RestrictedGroup string         `json:"restricted_group,omitempty"`
	Deprecated      bool           `json:"deprecated,omitempty"`
	Lifecycle       string         `json:"lifecycle,omitempty"`
	SupersededBy    string         `json:"superseded_by,omitempty"`
	SourceACL       *sourceACLSpec `json:"source_acl,omitempty"`
	SummarySource   string         `json:"summary_source,omitempty"`
	StaleSummary    bool           `json:"stale_summary,omitempty"`
}

// staleEditMarker is appended to stale_summary documents to simulate an edit
// after the summary was generated. It must stay free of any query token used
// by feature cases so the stale summary remains the only match surface.
const staleEditMarker = "\n\nUpdate: this section was revised after the summary was written.\n"

type principalsFile struct {
	Groups []string `json:"groups"`
	Users  []struct {
		ID          string   `json:"id"`
		Email       string   `json:"email"`
		DisplayName string   `json:"display_name"`
		Groups      []string `json:"groups"`
	} `json:"users"`
}

type manifest struct {
	Docs    map[string]string   `json:"docs"`
	Anchors map[string][]string `json:"anchors,omitempty"`
	Titles  map[string]string   `json:"titles,omitempty"`
}

func main() {
	fixturesPath := flag.String("fixtures", "eval/fixtures/corpus.1.0.json", "fixture corpus JSON")
	manifestPath := flag.String("manifest", "eval/baseline-manifest.json", "write doc-key -> uuid manifest here")
	principalsPath := flag.String("principals", "", "optional JSON with extra eval groups/users")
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
		switch d.Lifecycle {
		case "", "draft", "deprecated", "superseded", "source_deleted":
		default:
			fmt.Fprintf(os.Stderr, "fixture %s: unknown lifecycle %q\n", d.Key, d.Lifecycle)
			os.Exit(1)
		}
		if d.Lifecycle == "superseded" && d.SupersededBy == "" {
			fmt.Fprintf(os.Stderr, "fixture %s: superseded requires superseded_by\n", d.Key)
			os.Exit(1)
		}
		if d.Deprecated && d.Lifecycle != "" && d.Lifecycle != "deprecated" {
			fmt.Fprintf(os.Stderr, "fixture %s: deprecated flag conflicts with lifecycle %q\n", d.Key, d.Lifecycle)
			os.Exit(1)
		}
		if d.StaleSummary && (d.Summary == "" || d.SummarySource != "llm") {
			fmt.Fprintf(os.Stderr, "fixture %s: stale_summary requires a summary with summary_source=llm\n", d.Key)
			os.Exit(1)
		}
	}
	var principals principalsFile
	if *principalsPath != "" {
		pbody, err := os.ReadFile(*principalsPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "read principals:", err)
			os.Exit(1)
		}
		if err := json.Unmarshal(pbody, &principals); err != nil {
			fmt.Fprintln(os.Stderr, "parse principals:", err)
			os.Exit(1)
		}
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
	if _, err := st.EnsureGroup(ctx, "security-secret", "eval restricted group"); err != nil {
		fmt.Fprintln(os.Stderr, "seed restricted group:", err)
		os.Exit(1)
	}
	for _, g := range principals.Groups {
		if _, err := st.EnsureGroup(ctx, g, "eval feature group"); err != nil {
			fmt.Fprintln(os.Stderr, "seed group", g, err)
			os.Exit(1)
		}
	}
	for _, u := range principals.Users {
		email, name := u.Email, u.DisplayName
		if email == "" {
			email = u.ID + "@eval.local"
		}
		if name == "" {
			name = u.ID
		}
		if err := st.UpsertUser(ctx, u.ID, email, name); err != nil {
			fmt.Fprintln(os.Stderr, "seed user", u.ID, err)
			os.Exit(1)
		}
		for _, g := range u.Groups {
			if err := st.AddUserToKBGroup(ctx, u.ID, g); err != nil {
				fmt.Fprintf(os.Stderr, "seed membership %s in %s: %v\n", u.ID, g, err)
				os.Exit(1)
			}
		}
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
		if d.SummarySource != "" {
			// Must land before indexing: the indexer keeps non-llm summaries in
			// chunk search text and excludes llm ones (L0-only recall surface).
			if _, err := st.Pool.Exec(ctx, `update documents set summary_source=$2 where id=$1::uuid`,
				rec.ID, d.SummarySource); err != nil {
				fmt.Fprintf(os.Stderr, "summary_source %s: %v\n", d.Key, err)
				os.Exit(1)
			}
		}
		if d.StaleSummary {
			// Pin the summary to the pre-edit snapshot, as SaveGeneratedSummary
			// would; the edit appended in indexOne then makes it stale.
			if _, err := st.Pool.Exec(ctx, `
				update documents set summary_input_hash=$2, summary_model='kbevalseed', summary_generated_at=now()
				where id=$1::uuid`, rec.ID, store.SummaryInputHash(d.Title, d.ContentMarkdown)); err != nil {
				fmt.Fprintf(os.Stderr, "stale summary hash %s: %v\n", d.Key, err)
				os.Exit(1)
			}
		}
		if d.SourceACL != nil {
			if err := applySourceACL(ctx, st, rec.ID, d.SourceACL); err != nil {
				fmt.Fprintf(os.Stderr, "source_acl %s: %v\n", d.Key, err)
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
		if cd.fixture.StaleSummary {
			// Simulate an edit after summary generation, then reindex: the
			// indexer must drop the now-stale summary from the L0 index.
			edited := cd.fixture.ContentMarkdown + staleEditMarker
			if err := st.UpdateDocument(ctx, cd.id, store.UpdateDocumentInput{
				ContentMarkdown: &edited, Actor: "kbevalseed",
			}); err != nil {
				return fmt.Errorf("stale edit %s: %w", cd.fixture.Key, err)
			}
			if err := idx.IndexDocument(ctx, cd.id); err != nil {
				return fmt.Errorf("reindex stale %s: %w", cd.fixture.Key, err)
			}
		}
		lifecycle := cd.fixture.Lifecycle
		if lifecycle == "" && cd.fixture.Deprecated {
			lifecycle = "deprecated"
		}
		if lifecycle == "draft" {
			return nil // never published: default search must not see it
		}
		if err := st.PublishNativeDocument(ctx, cd.id, "kbevalseed"); err != nil {
			return fmt.Errorf("publish %s: %w", cd.fixture.Key, err)
		}
		switch lifecycle {
		case "deprecated":
			if err := st.SetLifecycle(ctx, cd.id, "deprecated", "", "kbevalseed"); err != nil {
				return fmt.Errorf("deprecate %s: %w", cd.fixture.Key, err)
			}
		case "superseded":
			target, ok := m.Docs[cd.fixture.SupersededBy]
			if !ok {
				return fmt.Errorf("superseded_by %q of %s is not a fixture key", cd.fixture.SupersededBy, cd.fixture.Key)
			}
			if err := st.SetLifecycle(ctx, cd.id, "superseded", target, "kbevalseed"); err != nil {
				return fmt.Errorf("supersede %s: %w", cd.fixture.Key, err)
			}
		case "source_deleted":
			// Mirrors githubsource.markDeleted; there is no public store method.
			if _, err := st.Pool.Exec(ctx, `update documents set status='source_deleted', updated_at=now() where id=$1::uuid`, cd.id); err != nil {
				return fmt.Errorf("source_delete %s: %w", cd.fixture.Key, err)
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
}

// applySourceACL rewrites the allow-all snapshot native documents get, or
// deletes it entirely (Missing) so non-admin search must fail closed.
func applySourceACL(ctx context.Context, st *store.Store, docID string, spec *sourceACLSpec) error {
	if spec.Missing {
		_, err := st.Pool.Exec(ctx, `delete from source_acl_snapshots where doc_id=$1::uuid`, docID)
		return err
	}
	valid := true
	if spec.Valid != nil {
		valid = *spec.Valid
	}
	reason := spec.InvalidReason
	if !valid && reason == "" {
		reason = "eval fixture: source ACL snapshot invalid"
	}
	users := spec.AllowedUsers
	if users == nil {
		users = []string{}
	}
	// allowed_groups stores group UUIDs (SearchableDocIDs intersects it with
	// principal group ids); the fixture names groups for readability.
	groupIDs := make([]string, 0, len(spec.AllowedGroups))
	for _, name := range spec.AllowedGroups {
		gid, err := st.GroupIDByName(ctx, name)
		if err != nil {
			gid, err = st.EnsureGroup(ctx, name, "eval source ACL group")
		}
		if err != nil {
			return fmt.Errorf("resolve source ACL group %q: %w", name, err)
		}
		groupIDs = append(groupIDs, gid)
	}
	_, err := st.Pool.Exec(ctx, `
		update source_acl_snapshots
		set allow_all=$2, allowed_users=$3, allowed_groups=$4, valid=$5,
		    computed_at=now(), invalid_reason=nullif($6,'')
		where doc_id=$1::uuid`,
		docID, spec.AllowAll, users, groupIDs, valid, reason)
	return err
}

// deterministicEvalID keeps document UUIDs stable across reseeds so retrieval
// tie-breaking (and therefore the committed baseline report) is reproducible.
func deterministicEvalID(key string) string {
	h := sha256.Sum256([]byte("teamkb-eval-v1:" + key))
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}
