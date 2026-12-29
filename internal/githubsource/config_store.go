package githubsource

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"teamkb/internal/store"
)

// LoadRepoConfigsFromStore reads the persistent source configuration that is
// edited by the admin console. Secrets never live here.
func LoadRepoConfigsFromStore(ctx context.Context, st *store.Store) ([]RepoConfig, error) {
	rows, err := st.Pool.Query(ctx, `
		select sc.display_name, sc.config::text,
		       coalesce(sc.config->>'space_name',
		                (select s.name from spaces s where s.source_connection_id=sc.id order by s.name limit 1), '')
		from source_connections sc
		where sc.kind='github'
		order by sc.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RepoConfig, 0)
	for rows.Next() {
		var displayName, raw, spaceName string
		if err := rows.Scan(&displayName, &raw, &spaceName); err != nil {
			return nil, err
		}
		var cfg RepoConfig
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, fmt.Errorf("parse GitHub source %s config: %w", displayName, err)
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
			return nil, fmt.Errorf("GitHub source %s config: %w", displayName, err)
		}
		out = append(out, cfg)
	}
	return out, rows.Err()
}
