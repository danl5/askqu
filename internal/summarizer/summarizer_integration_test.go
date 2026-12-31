package summarizer

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"teamkb/internal/domain"
	"teamkb/internal/embedding"
	"teamkb/internal/indexing"
	"teamkb/internal/retrieval"
	"teamkb/internal/store"
)

func TestSummaryJobEndToEnd(t *testing.T) {
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "0005_summary_generation.sql"); err != nil {
		t.Fatal(err)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	emb := embedding.NewHashEmbedder(1024)
	idx := indexing.NewIndexer(st, emb)
	mk := func(title, body, summary string) store.DocumentRecord {
		d, _, err := st.CreateNativeDocument(ctx, store.CreateNativeInput{
			SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
			Title: title, Summary: summary, DocType: "howto", ContentMarkdown: body,
			OwnerType: "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := idx.IndexDocument(ctx, d.ID); err != nil {
			t.Fatal(err)
		}
		if err := st.PublishNativeDocument(ctx, d.ID, "alice"); err != nil {
			t.Fatal(err)
		}
		return d
	}
	const blankBody = "# Escalation\n\nEscalation path for a failed job. This body does not contain quota."
	blank := mk("Billing escalation", blankBody, "")
	existing := mk("Existing notes", "# Notes\n\nBody of a document that already has a summary.", "This summary already exists.")

	var calls atomic.Int32
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("LLM path = %s", r.URL.Path)
		}
		var req map[string]any
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &req)
		if req["model"] != "test-qwen3.5" {
			t.Errorf("LLM model = %v", req["model"])
		}
		if kw, _ := req["chat_template_kwargs"].(map[string]any); kw == nil || kw["enable_thinking"] != false {
			t.Errorf("thinking was not disabled: %v", req["chat_template_kwargs"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Quota retry policy summary for a failed job."}}],"usage":{"prompt_tokens":123,"completion_tokens":14}}`)
	}))
	defer llm.Close()

	cfg := Config{
		BaseURL: llm.URL + "/v1", Model: "test-qwen3.5", Concurrency: 1, Timeout: 10 * time.Second,
		MaxInputTokens: 1024, MaxOutputTokens: 128, MaxAttempts: 2, PromptVersion: "summary.test",
		DisableThinking: true,
	}
	w := NewWorker(st, idx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	job, err := st.CreateSummaryJob(ctx, "admin", cfg.Model, cfg.PromptVersion, store.SummaryScope{})
	if err != nil {
		t.Fatal(err)
	}
	if job.Total != 1 || job.Queued != 1 {
		t.Fatalf("default job should select only the blank-summary document: %+v", job)
	}

	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { w.Run(runCtx); close(done) }()
	deadline := time.Now().Add(15 * time.Second)
	for {
		got, err := st.GetSummaryJob(ctx, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != "running" {
			job = got
			break
		}
		if time.Now().After(deadline) {
			stop()
			t.Fatalf("summary job did not finish: %+v", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	stop()
	<-done
	if job.Status != "succeeded" || job.Succeeded != 1 || job.Failed != 0 || job.Total != 1 {
		t.Fatalf("summary job result = %+v", job)
	}
	if calls.Load() != 1 {
		t.Fatalf("LLM calls = %d, want 1", calls.Load())
	}

	rec, err := st.GetDocument(ctx, blank.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Summary != "Quota retry policy summary for a failed job." ||
		rec.SummarySource != "llm" || rec.SummaryModel != cfg.Model ||
		rec.SummaryPromptVersion != cfg.PromptVersion || rec.SummaryGeneratedAt == nil ||
		rec.SummaryInputHash != store.SummaryInputHash(rec.Title, blankBody) {
		t.Fatalf("generated summary metadata is wrong: %+v", rec)
	}
	existingRec, err := st.GetDocument(ctx, existing.ID)
	if err != nil {
		t.Fatal(err)
	}
	if existingRec.Summary != "This summary already exists." || existingRec.SummarySource != "human" {
		t.Fatalf("existing summary was modified: %+v", existingRec)
	}

	// The L0 summary index is searchable independently of chunk text.
	hits, err := st.SearchSummaryLexical(ctx, "quota retry", []string{blank.ID}, 5)
	if err != nil || len(hits) == 0 || hits[0].DocID != blank.ID {
		t.Fatalf("summary lexical hits = %+v, err=%v", hits, err)
	}
	qvec, err := emb.Embed(ctx, []string{store.SummarySearchText(rec.Title, rec.Summary)})
	if err != nil {
		t.Fatal(err)
	}
	dhits, err := st.SearchSummaryDense(ctx, qvec[0], emb.Model(), []string{blank.ID}, 5)
	if err != nil || len(dhits) == 0 || dhits[0].DocID != blank.ID {
		t.Fatalf("summary dense hits = %+v, err=%v", dhits, err)
	}
	// Service search must now expose the summary channel and find the doc by
	// summary even though the body does not contain "quota retry".
	zero := 0.0
	svc := &retrieval.Service{Store: st, Embedder: emb, DenseMinScore: &zero}
	p, err := st.ResolvePrincipal(ctx, domain.UserID("admin"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := svc.Search(ctx, p, retrieval.Request{Query: "quota retry", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(resp.Channels, "summary") || len(resp.Results) == 0 || resp.Results[0].Document.ID != blank.ID {
		t.Fatalf("summary retrieval channel missing: channels=%v results=%+v", resp.Channels, resp.Results)
	}

	// Manual edits switch provenance to human and protect the document from
	// a later default (missing-only) job.
	manual := "A human-curated escalation summary."
	if err := st.UpdateDocument(ctx, blank.ID, store.UpdateDocumentInput{
		Summary: &manual, LockVersion: rec.LockVersion, Actor: "alice",
	}); err != nil {
		t.Fatal(err)
	}
	edited, err := st.GetDocument(ctx, blank.ID)
	if err != nil {
		t.Fatal(err)
	}
	if edited.Summary != manual || edited.SummarySource != "human" || edited.SummaryModel != "" {
		t.Fatalf("manual edit provenance wrong: %+v", edited)
	}
	next, err := st.CreateSummaryJob(ctx, "admin", cfg.Model, cfg.PromptVersion, store.SummaryScope{})
	if err != nil {
		t.Fatal(err)
	}
	if next.Total != 0 {
		t.Fatalf("missing-only job after manual edit selected %d docs, want 0", next.Total)
	}
}

// Pilot finding P3: an item claimed ('running') when its job is cancelled
// used to be requeued into the dead job on lease expiry, and the orphaned
// queued/running item then blocked the document from ever being enqueued
// again (dedup + partial unique index). Both the orphan sweep in
// CreateSummaryJob and the parent-aware lease requeue are covered here.
func TestCancelledJobItemsDoNotBlockReenqueue(t *testing.T) {
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "0005_summary_generation.sql"); err != nil {
		t.Fatal(err)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d, _, err := st.CreateNativeDocument(ctx, store.CreateNativeInput{
		SpaceID: boot.NativeSpaceID, SourceConnectionID: boot.NativeConnectionID,
		Title: "Orphan candidate", Summary: "", DocType: "howto",
		ContentMarkdown: "# Orphan\n\nBody of a document whose job keeps getting cancelled.",
		OwnerType: "group", OwnerID: boot.AllEmployeesGroupID, Creator: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PublishNativeDocument(ctx, d.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	itemStatus := func(jobID, docID string) string {
		var status string
		if err := st.Pool.QueryRow(ctx, `
			select status from summary_job_items
			where job_id = $1::uuid and doc_id = $2::uuid`, jobID, docID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		return status
	}

	// Path 1: the item is claimed (live lease) when the job is cancelled.
	// The next CreateSummaryJob must sweep the orphan and re-enqueue the doc.
	job, err := st.CreateSummaryJob(ctx, "admin", "test-model", "summary.test", store.SummaryScope{})
	if err != nil {
		t.Fatal(err)
	}
	if job.Total != 1 {
		t.Fatalf("first job should select the blank doc: %+v", job)
	}
	item, ok, err := st.ClaimNextSummaryItem(ctx, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if err := st.CancelSummaryJob(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	if got := itemStatus(item.JobID, item.DocID); got != "running" {
		t.Fatalf("claimed item status after cancel = %q, want running (live lease)", got)
	}
	next, err := st.CreateSummaryJob(ctx, "admin", "test-model", "summary.test", store.SummaryScope{})
	if err != nil {
		t.Fatal(err)
	}
	if next.Total != 1 || next.Queued != 1 {
		t.Fatalf("doc must be re-enqueueable after the orphan sweep: %+v", next)
	}
	if got := itemStatus(item.JobID, item.DocID); got != "skipped" {
		t.Fatalf("swept orphan status = %q, want skipped", got)
	}

	// Path 2: the claimed item outlives its job and its lease expires; the
	// requeue must close it instead of requeueing into the dead job.
	item2, ok, err := st.ClaimNextSummaryItem(ctx, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim 2: ok=%v err=%v", ok, err)
	}
	if err := st.CancelSummaryJob(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `
		update summary_job_items set lease_until = now() - interval '1 minute'
		where job_id = $1::uuid and doc_id = $2::uuid`, item2.JobID, item2.DocID); err != nil {
		t.Fatal(err)
	}
	if err := st.RequeueExpiredSummaryItems(ctx); err != nil {
		t.Fatal(err)
	}
	if got := itemStatus(item2.JobID, item2.DocID); got != "skipped" {
		t.Fatalf("expired orphan status = %q, want skipped (not requeued into dead job)", got)
	}
	third, err := st.CreateSummaryJob(ctx, "admin", "test-model", "summary.test", store.SummaryScope{})
	if err != nil {
		t.Fatal(err)
	}
	if third.Total != 1 || third.Queued != 1 {
		t.Fatalf("doc must be re-enqueueable after lease-expiry cleanup: %+v", third)
	}
}
