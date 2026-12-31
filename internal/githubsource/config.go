package githubsource

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// RepoConfig describes one GitHub repository to import. The JSON form is read
// from KB_GITHUB_REPOS_JSON (an array). OwnerGroup is the KBGroup that owns
// imported documents; DefaultGroup is the explicit space-wide ACL.
type RepoConfig struct {
	Owner        string        `json:"owner"`
	Repo         string        `json:"repo"`
	Branch       string        `json:"branch,omitempty"`
	SpaceName    string        `json:"space_name,omitempty"`
	Domain       string        `json:"domain,omitempty"`
	OwnerGroup   string        `json:"owner_group"`
	DefaultGroup string        `json:"default_group,omitempty"`  // defaults to all-employees
	ReaderGroup  string        `json:"reader_group,omitempty"`   // source ACL group; empty + no allowed_users => repo assumed allow_all
	AllowedUsers []string      `json:"allowed_users,omitempty"`  // per-user source ACL grants (user-managed sources default to the owner)
	Include      []string      `json:"include,omitempty"`        // path prefixes
	Exclude      []string      `json:"exclude,omitempty"`        // path prefixes
	DefaultTags  []string      `json:"default_tags,omitempty"`   // fallback when frontmatter tags is absent
	PathTagRules []PathTagRule `json:"path_tag_rules,omitempty"` // optional prefix-based defaults
}

type PathTagRule struct {
	Prefix  string   `json:"prefix"`
	Tags    []string `json:"tags,omitempty"`
	DocType string   `json:"doc_type,omitempty"`
}

func (c *RepoConfig) Normalize() error {
	c.Owner = strings.TrimSpace(c.Owner)
	c.Repo = strings.TrimSpace(c.Repo)
	if c.Owner == "" || c.Repo == "" {
		return errors.New("github config requires owner and repo")
	}
	if strings.TrimSpace(c.OwnerGroup) == "" {
		return fmt.Errorf("github repo %s/%s requires owner_group", c.Owner, c.Repo)
	}
	if c.SpaceName == "" {
		c.SpaceName = "github:" + c.Owner + "/" + c.Repo
	}
	if c.Domain == "" {
		c.Domain = c.Repo
	}
	if c.DefaultGroup == "" {
		c.DefaultGroup = "all-employees"
	}
	return nil
}

func ParseRepoConfigs(raw string) ([]RepoConfig, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var cfgs []RepoConfig
	if err := json.Unmarshal([]byte(raw), &cfgs); err != nil {
		return nil, fmt.Errorf("parse KB_GITHUB_REPOS_JSON: %w", err)
	}
	for i := range cfgs {
		if err := cfgs[i].Normalize(); err != nil {
			return nil, fmt.Errorf("config[%d]: %w", i, err)
		}
	}
	return cfgs, nil
}

func (c RepoConfig) includePath(p string) bool {
	if len(c.Include) > 0 {
		ok := false
		for _, prefix := range c.Include {
			if strings.HasPrefix(p, prefix) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	for _, prefix := range c.Exclude {
		if strings.HasPrefix(p, prefix) {
			return false
		}
	}
	return true
}
