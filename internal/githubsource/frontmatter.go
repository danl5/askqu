package githubsource

import (
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

// metadataSeed is the subset of optional frontmatter used to seed
// control-plane metadata on first import. Later edits by the owner win; the
// sync never overwrites these fields for an existing document.
type metadataSeed struct {
	Title     string
	Summary   string
	DocType   string
	Domain    []string
	Audience  []string
	AppliesTo []string
	Tags      []string
}

func toStrings(v any) []string {
	switch t := v.(type) {
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return t
	default:
		return nil
	}
}

// splitFrontmatter returns the YAML block (if any) and the Markdown body.
func splitFrontmatter(markdown string) (string, string) {
	norm := strings.ReplaceAll(markdown, "\r\n", "\n")
	if !strings.HasPrefix(norm, "---\n") {
		return "", norm
	}
	rest := norm[4:]
	for i := 0; i < len(rest); {
		j := strings.IndexByte(rest[i:], '\n')
		if j < 0 {
			break
		}
		line := strings.TrimSpace(rest[i : i+j])
		if line == "---" {
			return rest[:i], rest[i+j+1:]
		}
		i += j + 1
	}
	return "", norm
}

var knownTypes = map[string]bool{
	"reference": true, "howto": true, "runbook": true, "adr": true,
	"faq": true, "postmortem": true, "note": true,
}

func deriveMetadata(filePath string, data []byte, cfg RepoConfig) metadataSeed {
	fmRaw, body := splitFrontmatter(string(data))
	raw := map[string]any{}
	if fmRaw != "" {
		_ = yaml.Unmarshal([]byte(fmRaw), &raw)
	}
	seed := metadataSeed{
		DocType: "note",
		Domain:  []string{cfg.Domain},
	}
	if v, ok := raw["title"].(string); ok {
		seed.Title = strings.TrimSpace(v)
	}
	if v, ok := raw["summary"].(string); ok {
		seed.Summary = strings.TrimSpace(v)
	}
	typeFromFrontmatter := false
	if v, ok := raw["type"].(string); ok && knownTypes[strings.ToLower(strings.TrimSpace(v))] {
		seed.DocType = strings.ToLower(strings.TrimSpace(v))
		typeFromFrontmatter = true
	}
	if v := toStrings(raw["domain"]); len(v) > 0 {
		seed.Domain = v
	}
	seed.Audience = toStrings(raw["audience"])
	seed.AppliesTo = toStrings(raw["applies_to"])
	seed.Tags = toStrings(raw["tags"])
	if seed.Title == "" {
		seed.Title = firstHeading(body)
	}
	if seed.Title == "" {
		base := path.Base(filePath)
		seed.Title = strings.TrimSuffix(base, path.Ext(base))
	}
	var matched []PathTagRule
	for _, r := range cfg.PathTagRules {
		if strings.TrimSpace(r.Prefix) != "" && strings.HasPrefix(filePath, r.Prefix) {
			matched = append(matched, r)
		}
	}
	if !typeFromFrontmatter {
		for _, r := range matched {
			t := strings.ToLower(strings.TrimSpace(r.DocType))
			if knownTypes[t] {
				seed.DocType = t
				break
			}
		}
		if seed.DocType == "note" {
			if inferred := inferDocTypeFromPath(filePath); inferred != "" {
				seed.DocType = inferred
			}
		}
	}
	if len(seed.Tags) == 0 {
		defaults := append([]string(nil), cfg.DefaultTags...)
		for _, r := range matched {
			defaults = append(defaults, r.Tags...)
		}
		if len(defaults) > 0 {
			seed.Tags = defaults
		} else {
			seed.Tags = append(derivePathTags(filePath), deriveTitleTags(seed.Title)...)
		}
	}
	return seed
}

func firstHeading(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if s := strings.TrimSpace(line); strings.HasPrefix(s, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(s, "# "))
		}
	}
	return ""
}
