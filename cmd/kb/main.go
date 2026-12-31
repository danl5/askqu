// Command kb runs the team knowledge-base control-plane API server.
//
// Required environment:
//
//	KB_DATABASE_URL  PostgreSQL DSN
//
// Local development:
//
//	KB_DEV_AUTH=1      enable X-KB-Dev-User header identities
//	KB_ADDR=:8080      listen address (default 127.0.0.1:8080)
//	KB_MIGRATION_MAX   optional migration filename cap (e.g. 0001_init.sql)
//	KB_GITHUB_REPOS_JSON  optional JSON array of GitHub repo configs
//	KB_GITHUB_TOKEN       optional read-only GitHub token for private repos
//	KB_GITHUB_API_URL     optional GitHub API base URL (normally api.github.com)
//	KB_GLEAN_API_BASE     optional Glean Client API base URL
//	KB_GLEAN_TOKEN        optional Glean token for low-relevance/no-result fallback
//	KB_GLEAN_GLOBAL_TOKEN "0" for a user-scoped token (default: global token + X-Glean-ActAs)
//	KB_EMBEDDING_MODE     off | hash (dev) | http (local BGE-M3 server) | openai (external API)
//	KB_EMBEDDING_URL      e.g. http://127.0.0.1:8090/embed or https://api.example.com/v1
//	KB_EMBEDDING_MODEL    default BAAI/bge-m3
//	KB_EMBEDDING_API_KEY  optional bearer key for the external embedding API
//	KB_EMBEDDING_DIM      default 1024 (must match the vector schema)
//	KB_EMBEDDING_SEND_DIMENSIONS  set 0 if an OpenAI-compatible provider rejects dimensions
//	KB_DENSE_MIN_SCORE    dense cosine floor (default 0.50; 0 disables)
//	KB_LEXICAL_MIN_SCORE  lexical floor (default unset: hybrid, lexical unfloored;
//	                      a high value like 999999 runs dense-only)
//	KB_SUMMARY_LLM_BASE_URL/MODEL/API_KEY   optional OpenAI-compatible summary endpoint
//	KB_SUMMARY_THINKING_OFF  set 0 for external providers that reject Qwen-only chat_template_kwargs
//
// Example:
//
//	KB_DATABASE_URL=postgres://postgres@localhost:5432/kb?sslmode=disable \
//	KB_DEV_AUTH=1 go run ./cmd/kb
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/confluencesource"
	"teamkb/internal/embedding"
	"teamkb/internal/githubsource"
	"teamkb/internal/glean"
	"teamkb/internal/httpapi"
	"teamkb/internal/indexing"
	"teamkb/internal/mcpserver"
	"teamkb/internal/retrieval"
	"teamkb/internal/secrets"
	"teamkb/internal/store"
	"teamkb/internal/summarizer"
)

func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// envInt reads a non-negative integer knob; 0 disables the limit.
func envInt(name string, def int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
		return n
	}
	return def
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	dsn := os.Getenv("KB_DATABASE_URL")
	if dsn == "" {
		logger.Error("KB_DATABASE_URL is required")
		os.Exit(2)
	}
	addr := os.Getenv("KB_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, dsn)
	if err != nil {
		logger.Error("open database", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	maxMigration := os.Getenv("KB_MIGRATION_MAX")
	if maxMigration == "" && envBool("KB_SKIP_PGVECTOR") {
		maxMigration = "0001_init.sql"
	}
	if err := st.Migrate(ctx, maxMigration); err != nil {
		logger.Error("migrate database", "err", err)
		os.Exit(1)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		logger.Error("bootstrap knowledge base", "err", err)
		os.Exit(1)
	}
	if boot.DefaultAdminInitialized {
		logger.Info("default admin initialized; username=admin password=admin; change it after first login")
	}
	devAuth := envBool("KB_DEV_AUTH")
	if devAuth {
		logger.Warn("KB_DEV_AUTH is enabled: X-KB-Dev-User header identity is trusted for development only")
	}
	api := httpapi.NewServer(st, boot, devAuth, logger)
	emb, err := embedding.FromEnv()
	if err != nil {
		logger.Error("embedding configuration", "err", err)
		os.Exit(2)
	}
	if emb != nil {
		logger.Info("embedding configured", "model", emb.Model(), "dimension", emb.Dimension(),
			"mode", strings.ToLower(strings.TrimSpace(os.Getenv("KB_EMBEDDING_MODE"))))
		if os.Getenv("KB_EMBEDDING_MODE") == "hash" {
			logger.Warn("using dev hash embedder; do not use this for production retrieval quality")
		}
	} else {
		logger.Info("dense embeddings disabled (set KB_EMBEDDING_MODE=http for local model, openai for external API, or hash for dev)")
	}
	api.Indexer = indexing.NewIndexer(st, emb)
	denseMinScore, err := retrieval.DenseMinScoreFromEnv()
	if err != nil {
		logger.Error("dense score configuration", "err", err)
		os.Exit(2)
	}
	lexicalMinScore, err := retrieval.LexicalMinScoreFromEnv()
	if err != nil {
		logger.Error("lexical score configuration", "err", err)
		os.Exit(2)
	}
	// Hybrid (lexical + dense) is the default operating point: the
	// real-corpus pilot showed dense-only structurally failing on
	// out-of-vocabulary identifiers. A high KB_LEXICAL_MIN_SCORE
	// (e.g. 999999) restores dense-only operation.
	api.Retrieval = &retrieval.Service{Store: st, Embedder: emb, DenseMinScore: denseMinScore, LexicalMinScore: lexicalMinScore}
	summaryCfg, err := summarizer.FromEnv()
	if err != nil {
		logger.Error("summary configuration", "err", err)
		os.Exit(2)
	}
	if summaryCfg.Enabled() {
		api.SummaryConfigured = true
		api.SummaryModel = summaryCfg.Model
		api.SummaryPromptVersion = summaryCfg.PromptVersion
		go summarizer.NewWorker(st, api.Indexer, summaryCfg, logger).Run(ctx)
		logger.Info("summary worker configured", "model", summaryCfg.Model,
			"base_url", summaryCfg.BaseURL, "concurrency", summaryCfg.Concurrency)
	} else {
		logger.Info("summary generation disabled (set KB_SUMMARY_LLM_BASE_URL and KB_SUMMARY_LLM_MODEL)")
	}
	if gbase, gtoken := os.Getenv("KB_GLEAN_API_BASE"), os.Getenv("KB_GLEAN_TOKEN"); gbase != "" && gtoken != "" {
		api.Retrieval.Glean = &glean.Client{
			BaseURL: gbase, Token: gtoken, GlobalToken: os.Getenv("KB_GLEAN_GLOBAL_TOKEN") != "0",
		}
		logger.Info("glean fallback configured", "base_url", gbase,
			"global_token", os.Getenv("KB_GLEAN_GLOBAL_TOKEN") != "0")
	}
	api.MCPHandler = mcpserver.NewServer(st, api.Retrieval, devAuth, logger).Handler()
	envCfgs, err := githubsource.ParseRepoConfigs(os.Getenv("KB_GITHUB_REPOS_JSON"))
	if err != nil {
		logger.Error("parse KB_GITHUB_REPOS_JSON", "err", err)
		os.Exit(2)
	}
	// Env config is an optional first-run bootstrap only. Persisted source
	// configs (managed by /admin or POST /api/admin/sources/github) win.
	for _, cfg := range envCfgs {
		raw, _ := json.Marshal(cfg)
		created, serr := st.SeedGitHubSourceIfAbsent(ctx, cfg.Owner+"/"+cfg.Repo, raw)
		if serr != nil {
			logger.Error("seed GitHub source from env", "owner", cfg.Owner, "repo", cfg.Repo, "err", serr)
			os.Exit(1)
		}
		if created {
			logger.Info("seeded GitHub source from env; manage it in /admin from now on", "repo", cfg.Owner+"/"+cfg.Repo)
		}
	}
	gh := githubsource.NewClient(os.Getenv("KB_GITHUB_TOKEN"))
	if u := os.Getenv("KB_GITHUB_API_URL"); u != "" {
		gh.BaseURL = u
	}
	api.GitHubTokenConfigured = strings.TrimSpace(os.Getenv("KB_GITHUB_TOKEN")) != ""
	// Push events → immediate incremental sync (docs/source-management.md
	// §5.4); without a secret the webhook endpoint stays disabled.
	api.GitHubWebhookSecret = strings.TrimSpace(os.Getenv("KB_GITHUB_WEBHOOK_SECRET"))
	if api.GitHubWebhookSecret != "" {
		logger.Info("github webhook sync enabled", "endpoint", "/api/webhooks/github")
	}
	secretCipher, serr := secrets.FromEnv()
	if serr != nil {
		logger.Error("source secrets configuration", "err", serr)
		os.Exit(2)
	}
	api.Secrets = secretCipher
	// Source quotas (docs/source-management.md): one user cannot attach 50
	// monorepos and saturate the embedding/summary pipeline. 0 = unlimited.
	api.MaxSourcesPerUser = envInt("KB_MAX_SOURCES_PER_USER", 20)
	api.MaxDocsPerSource = envInt("KB_MAX_DOCUMENTS_PER_SOURCE", 5000)
	syncer := &githubsource.Syncer{Store: st, Indexer: api.Indexer, Client: gh, Logger: logger,
		MaxDocsPerSource: api.MaxDocsPerSource}
	// clientForSource resolves the per-source credential (source_secrets),
	// falling back to the shared server-level client.
	clientForSource := func(ctx context.Context, sourceID string) (*githubsource.Client, error) {
		if secretCipher != nil {
			_, blob, err := st.GetSourceSecret(ctx, sourceID)
			if err == nil && len(blob) > 0 {
				token, derr := secretCipher.Decrypt(blob)
				if derr != nil {
					return nil, derr
				}
				c := githubsource.NewClient(token)
				c.BaseURL = gh.BaseURL
				return c, nil
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
		return gh, nil
	}
	syncGitHub := func(syncCtx context.Context) []githubsource.SyncStats {
		cfgs, lerr := githubsource.LoadRepoConfigsFromStore(syncCtx, st)
		if lerr != nil {
			logger.Error("load GitHub sources", "err", lerr)
			return []githubsource.SyncStats{{Errors: []string{lerr.Error()}}}
		}
		return syncer.SyncAllWith(syncCtx, cfgs, clientForSource)
	}
	api.GitHubSync = syncGitHub
	api.GitHubSyncOne = func(syncCtx context.Context, sourceID string) (githubsource.SyncStats, error) {
		src, err := st.GetSource(syncCtx, sourceID)
		if err != nil {
			return githubsource.SyncStats{}, err
		}
		if src.Kind != "github" {
			return githubsource.SyncStats{}, fmt.Errorf("source %s is %s, not github", sourceID, src.Kind)
		}
		cfg, err := githubsource.ParseStoredConfig(src.DisplayName, src.Config, "")
		if err != nil {
			return githubsource.SyncStats{}, err
		}
		client, err := clientForSource(syncCtx, sourceID)
		if err != nil {
			return githubsource.SyncStats{}, err
		}
		return syncer.SyncRepoWith(syncCtx, cfg, client)
	}
	go runGitHubSync(ctx, syncGitHub, logger)

	// Confluence connector: per-source basic-auth credential (email:token in
	// source_secrets), global env fallback, instance URL always per source.
	cSyncer := &confluencesource.Syncer{Store: st, Indexer: api.Indexer, Logger: logger,
		MaxDocsPerSource: api.MaxDocsPerSource}
	confClientForSource := func(ctx context.Context, sourceID string) (*confluencesource.Client, error) {
		if secretCipher != nil {
			_, blob, err := st.GetSourceSecret(ctx, sourceID)
			if err == nil && len(blob) > 0 {
				value, derr := secretCipher.Decrypt(blob)
				if derr != nil {
					return nil, derr
				}
				email, token, _ := strings.Cut(value, ":")
				return &confluencesource.Client{Email: email, Token: token}, nil
			}
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
		return &confluencesource.Client{
			Email: os.Getenv("KB_CONFLUENCE_EMAIL"),
			Token: os.Getenv("KB_CONFLUENCE_API_TOKEN"),
		}, nil
	}
	syncConfluence := func(syncCtx context.Context) []confluencesource.SyncStats {
		cfgs, lerr := confluencesource.LoadSpaceConfigsFromStore(syncCtx, st)
		if lerr != nil {
			logger.Error("load confluence sources", "err", lerr)
			return []confluencesource.SyncStats{{Errors: []string{lerr.Error()}}}
		}
		return cSyncer.SyncAllWith(syncCtx, cfgs, confClientForSource)
	}
	api.ConfluenceSyncOne = func(syncCtx context.Context, sourceID string) (confluencesource.SyncStats, error) {
		src, err := st.GetSource(syncCtx, sourceID)
		if err != nil {
			return confluencesource.SyncStats{}, err
		}
		if src.Kind != "confluence" {
			return confluencesource.SyncStats{}, fmt.Errorf("source %s is %s, not confluence", sourceID, src.Kind)
		}
		cfg, err := confluencesource.ParseStoredSpaceConfig(src.Config)
		if err != nil {
			return confluencesource.SyncStats{}, err
		}
		client, err := confClientForSource(syncCtx, sourceID)
		if err != nil {
			return confluencesource.SyncStats{}, err
		}
		client.BaseURL = cfg.BaseURL
		return cSyncer.SyncSpaceWith(syncCtx, cfg, client)
	}
	go runConfluenceSync(ctx, syncConfluence, logger)
	srv := &http.Server{
		Addr:              addr,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		logger.Info("knowledge base API listening", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server stopped", "err", err)
			os.Exit(1)
		}
	}
}

func runGitHubSync(ctx context.Context, sync func(context.Context) []githubsource.SyncStats, logger *slog.Logger) {
	interval := 30 * time.Minute
	if raw := os.Getenv("KB_GITHUB_SYNC_INTERVAL"); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			interval = d
		}
	}
	for {
		for _, st := range sync(ctx) {
			logger.Info("github sync finished", "owner", st.Owner, "repo", st.Repo, "commit", st.Commit,
				"files", st.Files, "created", st.Created, "updated", st.Updated,
				"unchanged", st.Unchanged, "deleted", st.Deleted, "errors", len(st.Errors))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func runConfluenceSync(ctx context.Context, sync func(context.Context) []confluencesource.SyncStats, logger *slog.Logger) {
	// KB_CONFLUENCE_SYNC_INTERVAL wins; else the github knob drives both
	// loops on small deployments; else 30m.
	interval := 30 * time.Minute
	for _, raw := range []string{os.Getenv("KB_GITHUB_SYNC_INTERVAL"), os.Getenv("KB_CONFLUENCE_SYNC_INTERVAL")} {
		if raw == "" {
			continue
		}
		if d, err := time.ParseDuration(raw); err == nil && d > 0 {
			interval = d
		}
	}
	for {
		for _, st := range sync(ctx) {
			logger.Info("confluence sync finished", "space", st.SpaceKey,
				"pages", st.Pages, "created", st.Created, "updated", st.Updated,
				"unchanged", st.Unchanged, "deleted", st.Deleted, "errors", len(st.Errors))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
