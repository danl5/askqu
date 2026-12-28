package search

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	quotedRe = regexp.MustCompile("\"([^\"]+)\"|'([^']+)'|`([^`]+)`")
	tokenRe  = regexp.MustCompile(`[A-Za-z0-9_./:#\-]+`)
)

// ExtractExactTerms pulls literal, high-signal lookup terms out of a natural
// language query. These terms supplement the full natural-language query; the
// query is never reduced to these terms alone.
//
// It recognises:
//   - quoted phrases (double, single, backtick)
//   - code-like identifiers: snake_case, kebab-case, dotted/path-like,
//     camelCase, or all-caps/digit tokens such as ERR_RATE_LIMIT / HTTP2
//   - plain tokens that contain digits (e.g. 404, v2, oauth2)
//
// Output is lower-cased, deduplicated, and in first-seen order. Plain English
// words from a normal sentence are not returned; normal BM25 already handles
// those, and treating all of them as exact would destroy ranking precision.
func ExtractExactTerms(query string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, 4)
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		s = strings.Trim(s, "-./:#")
		if s == "" || len([]rune(s)) < 2 {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, m := range quotedRe.FindAllStringSubmatch(query, -1) {
		for _, g := range m[1:] {
			if strings.TrimSpace(g) != "" {
				add(g)
				break
			}
		}
	}
	// Blank quoted segments so they are not also tokenised; only the outer
	// punctuation remains, which add() strips.
	rest := quotedRe.ReplaceAllString(query, " ")
	for _, tok := range tokenRe.FindAllString(rest, -1) {
		tok = strings.Trim(tok, "-./:#")
		if tok == "" {
			continue
		}
		if isCodeLike(tok) {
			add(tok)
		}
	}
	return out
}

func isCodeLike(tok string) bool {
	if strings.ContainsAny(tok, "_./:#-") {
		return true
	}
	var hasLetter, hasDigit, hasUpper, hasLower bool
	for _, r := range tok {
		switch {
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsUpper(r):
			hasLetter = true
			hasUpper = true
		case unicode.IsLower(r):
			hasLetter = true
			hasLower = true
		}
	}
	if !hasLetter {
		return len(tok) >= 2
	}
	if hasDigit {
		return true
	}
	// ALL CAPS acronyms / constants. Uppercase at the start alone (e.g. "This")
	// is not enough: require at least 3 uppercase characters.
	if hasUpper && !hasLower {
		ups := 0
		for _, r := range tok {
			if unicode.IsUpper(r) {
				ups++
			}
		}
		return ups >= 3
	}
	// camelCase / PascalCase with an inner capital.
	for i, r := range tok {
		if i > 0 && unicode.IsUpper(r) {
			return true
		}
	}
	return false
}
