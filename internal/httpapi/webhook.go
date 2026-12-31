package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"

	"teamkb/internal/githubsource"
)

// GitHub webhook sync (docs/source-management.md §5.4): push events trigger
// an immediate incremental sync instead of waiting for the polling loop.
// The endpoint is unauthenticated — the HMAC signature is the credential —
// and deliberately narrow: only `push` events, only sources whose branch
// matches the pushed ref, paused sources skipped.

type gitHubPushPayload struct {
	Ref        string `json:"ref"`
	Repository struct {
		FullName      string `json:"full_name"`
		DefaultBranch string `json:"default_branch"`
	} `json:"repository"`
}

func (s *Server) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	if s.GitHubWebhookSecret == "" || s.GitHubSyncOne == nil {
		writeError(w, http.StatusServiceUnavailable, "webhook_disabled",
			"GitHub webhook sync is not configured on this server (KB_GITHUB_WEBHOOK_SECRET)")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_payload", "could not read the webhook body")
		return
	}
	mac := hmac.New(sha256.New, []byte(s.GitHubWebhookSecret))
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(r.Header.Get("X-Hub-Signature-256")), []byte(expected)) {
		writeError(w, http.StatusUnauthorized, "bad_signature", "webhook signature mismatch")
		return
	}
	if event := r.Header.Get("X-GitHub-Event"); event != "push" {
		// ping and every other event type get a success so GitHub stops
		// retrying; only pushes can trigger a sync.
		writeJSON(w, http.StatusOK, map[string]any{"ignored": event})
		return
	}
	var payload gitHubPushPayload
	if err := json.Unmarshal(body, &payload); err != nil || payload.Repository.FullName == "" {
		writeError(w, http.StatusBadRequest, "bad_payload", "could not parse the push event")
		return
	}
	sources, err := s.Store.GitHubSourcesByRepo(r.Context(), payload.Repository.FullName)
	if err != nil {
		s.serverError(w, "look up webhook sources", err)
		return
	}
	syncing := make([]string, 0, len(sources))
	for i := range sources {
		src := &sources[i]
		if src.Status == "paused" {
			continue
		}
		var cfg githubsource.RepoConfig
		if err := json.Unmarshal(src.Config, &cfg); err != nil {
			s.Logger.Error("webhook source config", "source", src.ID, "err", err)
			continue
		}
		branch := cfg.Branch
		if branch == "" {
			branch = payload.Repository.DefaultBranch
		}
		if branch == "" || payload.Ref != "refs/heads/"+branch {
			continue // a push to a branch this source does not track
		}
		syncing = append(syncing, src.ID)
	}
	// Sync outlives the response: GitHub retries on slow answers, and a big
	// repo import takes far longer than the 10s webhook timeout. The run is
	// recorded in source_sync_runs like any other.
	for _, id := range syncing {
		go func(sourceID string) {
			if _, err := s.GitHubSyncOne(context.Background(), sourceID); err != nil {
				s.Logger.Error("webhook sync", "source", sourceID, "err", err)
			}
		}(id)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"syncing": syncing})
}
