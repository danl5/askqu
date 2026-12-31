package githubsource

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"teamkb/internal/store"
)

// StoredRepoConfig pairs a persistent source configuration with its
// source_connections id so the sync path can resolve per-source credentials
// and record sync runs.
type StoredRepoConfig struct {
	ID     string
	Config RepoConfig
}

// LoadRepoConfigsFromStore reads the persistent source configuration that is
// edited by the admin console or the user sources API. Secrets never live
// here. Soft-deleted and paused sources are skipped.
func LoadRepoConfigsFromStore(ctx context.Context, st *store.Store) ([]StoredRepoConfig, error) {
	rows, err := st.Pool.Query(ctx, `
		select sc.id::text, sc.display_name, sc.config::text,
		       coalesce(sc.config->>'space_name',
		                (select s.name from spaces s where s.source_connection_id=sc.id order by s.name limit 1), '')
		from source_connections sc
		where sc.kind='github' and sc.deleted_at is null and sc.status <> 'paused'
		order by sc.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StoredRepoConfig, 0)
	for rows.Next() {
		var id, displayName, raw, spaceName string
		if err := rows.Scan(&id, &displayName, &raw, &spaceName); err != nil {
			return nil, err
		}
		cfg, err := ParseStoredConfig(displayName, []byte(raw), spaceName)
		if err != nil {
			return nil, err
		}
		out = append(out, StoredRepoConfig{ID: id, Config: cfg})
	}
	return out, rows.Err()
}

// ParseStoredConfig normalizes one stored config row: owner/repo fall back
// to the display name, space_name to the linked space, then Normalize.
func ParseStoredConfig(displayName string, raw []byte, spaceName string) (RepoConfig, error) {
	var cfg RepoConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parse GitHub source %s config: %w", displayName, err)
	}
	if cfg.Owner == "" || cfg.Repo == "" {
		parts := strings.SplitN(displayName, "/", 2)
		if len(parts) == 2 {
			if cfg.Owner == "" {
				cfg.Owner = parts[0]
			}
			if cfg.Repo == "" {
				cfg.Repo = parts[1]
			}
		}
	}
	if cfg.SpaceName == "" {
		cfg.SpaceName = spaceName
	}
	if err := cfg.Normalize(); err != nil {
		return cfg, fmt.Errorf("GitHub source %s config: %w", displayName, err)
	}
	return cfg, nil
}
