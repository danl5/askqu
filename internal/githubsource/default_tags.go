package githubsource

import (
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Built-in defaults for unadapted repositories. They are intentionally
// conservative: a path/document title gives only a few deterministic hints,
// while an explicit frontmatter tag or repo config always wins.
var pathSegmentNoise = map[string]bool{
	"doc": true, "docs": true, "document": true, "documentation": true,
	"content": true, "src": true, "source": true, "pages": true, "website": true,
	"wiki": true, "handbook": true, "repository": true, "repo": true,
}

var titleTagNoise = map[string]bool{
	"about": true, "after": true, "all": true, "also": true, "and": true,
	"are": true, "before": true, "but": true, "can": true, "could": true,
	"does": true, "for": true, "from": true, "guide": true, "guides": true,
	"has": true, "have": true, "how": true, "into": true, "its": true,
	"more": true, "new": true, "note": true, "notes": true, "not": true,
	"overview": true, "readme": true, "reference": true, "runbook": true,
	"runbooks": true, "service": true, "some": true, "that": true, "the": true,
	"their": true, "then": true, "this": true, "to": true, "using": true,
	"what": true, "when": true, "where": true, "which": true, "with": true,
	"would": true, "your": true, "faq": true, "postmortem": true, "adr": true,
	"index": true, "introduction": true, "document": true, "documentation": true,
	"team": true, "old": true,
}

var docTypeHints = map[string]string{
	"adr": "adr", "adrs": "adr",
	"runbook": "runbook", "runbooks": "runbook",
	"postmortem": "postmortem", "postmortems": "postmortem",
	"faq": "faq", "faqs": "faq",
	"howto": "howto", "howtos": "howto", "how-to": "howto",
	"reference": "reference", "references": "reference",
	"guide": "howto", "guides": "howto",
	"decision": "adr", "decisions": "adr",
}

var asciiWordRe = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`)
var numericPrefixRe = regexp.MustCompile(`^[0-9]+[-_]+`)

// inferDocTypeFromPath uses path segment names, not file content semantics.
func inferDocTypeFromPath(filePath string) string {
	for _, seg := range strings.Split(strings.ToLower(filePath), "/") {
		if dt, ok := docTypeHints[seg]; ok {
			return dt
		}
	}
	return ""
}

func normalizePathTags(found []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(found))
	for _, raw := range found {
		t := strings.ToLower(strings.TrimSpace(strings.Trim(raw, "-_")))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) == 4 {
			break
		}
	}
	return out
}

// derivePathTags turns meaningful directory names into deterministic tags.
// docs/, documentation/, src/ etc. are noise and skipped. If a repo has no
// meaningful directory, a non-generic filename stem is used as a fallback.
func derivePathTags(filePath string) []string {
	dir := path.Dir(filePath)
	var tags []string
	if dir != "." && dir != "/" {
		for _, seg := range strings.Split(strings.ToLower(dir), "/") {
			seg = strings.TrimSpace(seg)
			if seg == "" || pathSegmentNoise[seg] {
				continue
			}
			// Normalize a few obvious plural forms used as doc-type directories.
			if singular, ok := docTypeHints[seg]; ok && singular != seg {
				seg = singular
			}
			tags = append(tags, seg)
		}
	}
	if len(tags) == 0 {
		base := strings.TrimSuffix(path.Base(filePath), path.Ext(filePath))
		base = strings.ToLower(numericPrefixRe.ReplaceAllString(base, ""))
		if base != "" && base != "readme" && base != "index" && !pathSegmentNoise[base] {
			tags = append(tags, base)
		}
	}
	return normalizePathTags(tags)
}

// deriveTitleTags is a small deterministic keyword extractor for unadapted
// repos with no frontmatter. It intentionally uses only the document title:
// heading/body keyword extraction is noisier and should go through a future
// suggested-tags review flow instead of silently becoming official tags.
func deriveTitleTags(title string) []string {
	counts := map[string]int{}
	first := map[string]int{}
	order := 0
	for _, match := range asciiWordRe.FindAllString(title, -1) {
		w := strings.ToLower(strings.Trim(match, "-_"))
		if len(w) < 3 || titleTagNoise[w] {
			continue
		}
		allLetters := true
		for _, r := range w {
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
				allLetters = false
				break
			}
		}
		if !allLetters {
			continue
		}
		if counts[w] == 0 {
			first[w] = order
			order++
		}
		counts[w]++
	}
	words := make([]string, 0, len(counts))
	for w := range counts {
		words = append(words, w)
	}
	sort.SliceStable(words, func(i, j int) bool {
		if counts[words[i]] != counts[words[j]] {
			return counts[words[i]] > counts[words[j]]
		}
		return first[words[i]] < first[words[j]]
	})
	if len(words) > 4 {
		words = words[:4]
	}
	return words
}
