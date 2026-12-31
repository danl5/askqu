// Package confluencesource imports Confluence spaces into the knowledge
// base: pages listed via CQL (incremental on lastmodified), storage-format
// XHTML rendered to markdown, credentials (email + API token, basic auth)
// resolved per source from source_secrets. Design: docs/source-management.md.
package confluencesource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"teamkb/internal/store"
)

// SpaceConfig describes one Confluence space to import. The JSON form lives
// in source_connections.config; secrets never do (email + API token go to
// source_secrets as kind confluence_basic, "email:token").
type SpaceConfig struct {
	BaseURL      string   `json:"base_url"` // e.g. https://wiki.example.com or https://team.atlassian.net/wiki
	SpaceKey     string   `json:"space_key"`
	Domain       string   `json:"domain,omitempty"`
	OwnerGroup   string   `json:"owner_group"`
	DefaultGroup string   `json:"default_group,omitempty"` // defaults to all-employees
	ReaderGroup  string   `json:"reader_group,omitempty"`  // source ACL group; empty + no allowed_users => allow_all
	AllowedUsers []string `json:"allowed_users,omitempty"` // per-user source ACL grants
	DefaultTags  []string `json:"default_tags,omitempty"`  // unioned with page labels
}

// DisplayName is the dedupe identity: host + space key (two Confluence
// instances can share a space key).
func DisplayName(baseURL, spaceKey string) string {
	host := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(baseURL)), "https://"), "http://")
	host = strings.TrimSuffix(host, "/")
	return host + "/" + strings.ToUpper(strings.TrimSpace(spaceKey))
}

func (c *SpaceConfig) Normalize() error {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	c.SpaceKey = strings.ToUpper(strings.TrimSpace(c.SpaceKey))
	if c.BaseURL == "" || c.SpaceKey == "" {
		return errors.New("confluence config requires base_url and space_key")
	}
	if !strings.HasPrefix(c.BaseURL, "https://") && !strings.HasPrefix(c.BaseURL, "http://") {
		return fmt.Errorf("confluence base_url must start with http(s)://: %s", c.BaseURL)
	}
	c.BaseURL = strings.TrimSuffix(c.BaseURL, "/")
	if strings.TrimSpace(c.OwnerGroup) == "" {
		return fmt.Errorf("confluence space %s requires owner_group", c.SpaceKey)
	}
	if c.Domain == "" {
		c.Domain = c.SpaceKey
	}
	if c.DefaultGroup == "" {
		c.DefaultGroup = "all-employees"
	}
	return nil
}

// StoredSpaceConfig pairs a persistent source configuration with its
// source_connections id so the sync path can resolve per-source credentials
// and record sync runs.
type StoredSpaceConfig struct {
	ID     string
	Config SpaceConfig
}

// LoadSpaceConfigsFromStore reads live, non-paused confluence sources.
func LoadSpaceConfigsFromStore(ctx context.Context, st *store.Store) ([]StoredSpaceConfig, error) {
	rows, err := st.Pool.Query(ctx, `
		select sc.id::text, sc.display_name, sc.config::text
		from source_connections sc
		where sc.kind='confluence' and sc.deleted_at is null and sc.status <> 'paused'
		order by sc.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StoredSpaceConfig, 0)
	for rows.Next() {
		var id, displayName, raw string
		if err := rows.Scan(&id, &displayName, &raw); err != nil {
			return nil, err
		}
		cfg, err := ParseStoredSpaceConfig([]byte(raw))
		if err != nil {
			return nil, err
		}
		out = append(out, StoredSpaceConfig{ID: id, Config: cfg})
	}
	return out, rows.Err()
}

// ParseStoredSpaceConfig unmarshals and normalizes one stored config row.
func ParseStoredSpaceConfig(raw []byte) (SpaceConfig, error) {
	var cfg SpaceConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("parse confluence source config: %w", err)
	}
	if err := cfg.Normalize(); err != nil {
		return cfg, fmt.Errorf("confluence source config: %w", err)
	}
	return cfg, nil
}
