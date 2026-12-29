package summarizer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/indexing"
	"teamkb/internal/store"
)

type Worker struct {
	Store   *store.Store
	Indexer *indexing.Indexer
	Client  *Client
	Config  Config
	Logger  *slog.Logger
}

func NewWorker(st *store.Store, idx *indexing.Indexer, cfg Config, logger *slog.Logger) *Worker {
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{Store: st, Indexer: idx, Client: NewClient(cfg), Config: cfg, Logger: logger}
}

// Run starts the configured number of PostgreSQL-queue consumers. It returns
// when ctx is cancelled and all in-flight requests have stopped.
func (w *Worker) Run(ctx context.Context) {
	n := w.Config.Concurrency
	if n <= 0 {
		n = 1
	}
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.loop(ctx)
		}()
	}
	wg.Wait()
}

func (w *Worker) loop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		it, ok, err := w.Store.ClaimNextSummaryItem(ctx, 5*time.Minute)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.Logger.Error("claim summary item", "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				continue
			}
		}
		w.process(ctx, it)
	}
}

func (w *Worker) process(ctx context.Context, it store.SummaryJobItem) {
	rec, err := w.Store.GetDocument(ctx, it.DocID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || strings.Contains(err.Error(), "document not found") {
			_ = w.Store.SkipSummaryItem(ctx, it.JobID, it.DocID, "document no longer exists")
			return
		}
		w.fail(ctx, it, err)
		return
	}
	// Another manual edit or concurrent job already gave the document a
	// summary. Never overwrite it; mark the item skipped.
	if strings.TrimSpace(rec.Summary) != "" {
		_ = w.Store.SkipSummaryItem(ctx, it.JobID, it.DocID, "summary already present")
		return
	}
	ver, err := w.Store.LatestVersion(ctx, it.DocID)
	if err != nil {
		w.fail(ctx, it, fmt.Errorf("load latest document version: %w", err))
		return
	}
	if strings.TrimSpace(ver.ContentMarkdown) == "" {
		w.fail(ctx, it, errors.New("document has no content to summarize"))
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, w.Config.Timeout)
	defer cancel()
	inputHash := store.SummaryInputHash(rec.Title, ver.ContentMarkdown)
	system, user := BuildPrompt(rec, ver.ContentMarkdown, w.Config.MaxInputTokens)
	raw, usage, err := w.Client.Complete(reqCtx, system, user, w.Config.MaxOutputTokens)
	if err != nil {
		w.fail(ctx, it, err)
		return
	}
	summary := CleanSummary(raw)
	if summary == "" {
		w.fail(ctx, it, errors.New("summary model returned an empty summary"))
		return
	}
	searchText := store.SummarySearchText(rec.Title, summary)
	var vec []float32
	embeddingModel := ""
	if w.Indexer != nil && w.Indexer.Embedder != nil {
		vecs, err := w.Indexer.Embedder.Embed(ctx, []string{searchText})
		if err != nil {
			w.fail(ctx, it, fmt.Errorf("embed generated summary: %w", err))
			return
		}
		if len(vecs) != 1 || len(vecs[0]) != w.Indexer.Embedder.Dimension() {
			w.fail(ctx, it, errors.New("embedder returned invalid summary vector"))
			return
		}
		vec = vecs[0]
		embeddingModel = w.Indexer.Embedder.Model()
	}
	saved, err := w.Store.SaveGeneratedSummary(ctx, it.DocID, rec.Title, rec.ContentHash,
		summary, inputHash, w.Config.Model, w.Config.PromptVersion, searchText, embeddingModel, vec)
	if err != nil {
		w.fail(ctx, it, err)
		return
	}
	if !saved {
		_ = w.Store.SkipSummaryItem(ctx, it.JobID, it.DocID, "summary or document changed during generation")
		return
	}
	if err := w.Store.CompleteSummaryItem(ctx, it.JobID, it.DocID, usage.PromptTokens, usage.CompletionTokens); err != nil {
		w.Logger.Error("complete summary item", "job", it.JobID, "doc", it.DocID, "err", err)
		return
	}
	w.Logger.Info("summary generated", "job", it.JobID, "doc", it.DocID, "model", w.Config.Model)
}

func (w *Worker) fail(ctx context.Context, it store.SummaryJobItem, cause error) {
	if ctx.Err() != nil {
		return
	}
	msg := cause.Error()
	if len(msg) > 1000 {
		msg = msg[:1000]
	}
	maxAttempts := w.Config.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	if it.Attempts < maxAttempts {
		backoff := time.Duration(it.Attempts) * 10 * time.Second
		if backoff > time.Minute {
			backoff = time.Minute
		}
		if err := w.Store.FailSummaryItem(ctx, it.JobID, it.DocID, msg, true, backoff); err != nil {
			w.Logger.Error("requeue summary item", "job", it.JobID, "doc", it.DocID, "err", err)
		}
		return
	}
	if err := w.Store.FailSummaryItem(ctx, it.JobID, it.DocID, msg, false, 0); err != nil {
		w.Logger.Error("fail summary item", "job", it.JobID, "doc", it.DocID, "err", err)
	}
	w.Logger.Warn("summary generation failed", "job", it.JobID, "doc", it.DocID, "err", cause)
}
