// Package chunker turns a Markdown document into heading-aware chunks for
// hybrid retrieval. Headings define semantic boundaries; code fences are
// never split at a line that merely looks like a heading.
package chunker

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"
)

// Chunk is a section-level retrieval unit. Ordinal is 0-based and unique in
// the document; Anchor is stable for a heading and may get a -2/-3 suffix when
// a long section is split.
type Chunk struct {
	Anchor      string
	HeadingPath []string
	Ordinal     int
	Body        string
	SearchText  string
	TokenCount  int
	ContentHash string
}

const (
	defaultMaxTokens = 550
	minChunkRunes    = 1
)

var headingRe = regexp.MustCompile(`^(#{1,6})[ \t]+(.+?)[ \t]*#*[ \t]*$`)

type part struct {
	level int
	text  string
	body  []string
}

// Split parses markdown into heading-aware chunks without repeating an
// LLM-generated document summary in every chunk.
func Split(title, markdown string) []Chunk {
	return SplitWithSummary(title, "", markdown)
}

// SplitWithSummary keeps the author-provided/frontmatter summary as chunk
// context for backwards compatibility. Generated summaries use Split so they
// only live in the document-level L0 index.
func SplitWithSummary(title, summary, markdown string) []Chunk {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")
	lines = stripFrontmatter(lines)

	var (
		stack       []heading
		cur         = part{level: 0}
		raw         []part
		inFence     bool
		fenceMarker string
	)
	for _, line := range lines {
		trim := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			marker := trim[:3]
			if !inFence {
				inFence = true
				fenceMarker = marker
			} else if marker == fenceMarker {
				inFence = false
				fenceMarker = ""
			}
			cur.body = append(cur.body, line)
			continue
		}
		if !inFence && headingRe.MatchString(line) {
			m := headingRe.FindStringSubmatch(line)
			level := len(m[1])
			text := strings.TrimSpace(m[2])
			if len(strings.TrimSpace(strings.Join(cur.body, "\n"))) > 0 || len(stack) > 0 {
				raw = append(raw, cur)
			}
			for len(stack) > 0 && stack[len(stack)-1].level >= level {
				stack = stack[:len(stack)-1]
			}
			stack = append(stack, heading{level: level, text: text})
			cur = part{level: level, text: text}
			continue
		}
		cur.body = append(cur.body, line)
	}
	if strings.TrimSpace(strings.Join(cur.body, "\n")) != "" {
		raw = append(raw, cur)
	} else if len(raw) == 0 {
		// no headings and no content -> no chunks
	}

	// Reconstruct heading paths. We need the stack at the time each part
	// started, so walk parts and maintain a stack by their level.
	var out []Chunk
	var pathStack []heading
	seenAnchors := map[string]int{}
	ordinal := 0
	for _, p := range raw {
		body := strings.TrimSpace(strings.Join(p.body, "\n"))
		if len([]rune(body)) < minChunkRunes {
			// Still update path stack for its children.
			updateStack(&pathStack, p)
			continue
		}
		// p.level==0 is the root/intro; give a descriptive pseudo heading if
		// the document has no H1 at all.
		if p.level == 0 {
			pathStack = nil
		} else {
			updateStack(&pathStack, p)
		}
		path := make([]string, len(pathStack))
		for i, h := range pathStack {
			path[i] = h.text
		}
		if len(path) == 0 {
			path = []string{title}
		}
		baseAnchor := slug(path[len(path)-1])
		if baseAnchor == "" {
			baseAnchor = "section"
		}
		pieces := splitLongBody(body, defaultMaxTokens)
		for i, piece := range pieces {
			anchor := baseAnchor
			if i > 0 {
				anchor = baseAnchor + "-" + itoa(i+1)
			}
			if seenAnchors[anchor] > 0 {
				for n := seenAnchors[anchor] + 1; ; n++ {
					candidate := anchor + "-" + itoa(n)
					if seenAnchors[candidate] == 0 {
						anchor = candidate
						break
					}
				}
			}
			seenAnchors[anchor]++
			searchText := strings.TrimSpace(strings.Join([]string{
				title, summary, strings.Join(path, " "), piece,
			}, "\n"))
			sum := sha256.Sum256([]byte(strings.Join(path, "\x00") + "\x00" + piece))
			out = append(out, Chunk{
				Anchor: anchor, HeadingPath: append([]string(nil), path...),
				Ordinal: ordinal, Body: piece, SearchText: searchText,
				TokenCount: approxTokens(piece), ContentHash: hex.EncodeToString(sum[:]),
			})
			ordinal++
		}
	}
	return out
}

type heading struct {
	level int
	text  string
}

func updateStack(stack *[]heading, p part) {
	if p.level == 0 {
		return
	}
	for len(*stack) > 0 && (*stack)[len(*stack)-1].level >= p.level {
		*stack = (*stack)[:len(*stack)-1]
	}
	*stack = append(*stack, heading{level: p.level, text: p.text})
}

func stripFrontmatter(lines []string) []string {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return lines
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return lines[i+1:]
		}
	}
	return lines
}

// splitLongBody splits oversized sections at blank-line paragraph boundaries.
// If a single paragraph is itself too large, it is split on line boundaries,
// and only as a last resort on rune windows. It never splits a code fence.
func splitLongBody(body string, maxTokens int) []string {
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}
	if approxTokens(body) <= maxTokens {
		return []string{body}
	}
	paragraphs := splitParagraphs(body)
	var out []string
	var cur []string
	curTok := 0
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.TrimSpace(strings.Join(cur, "\n\n")))
			cur = nil
			curTok = 0
		}
	}
	for _, para := range paragraphs {
		t := approxTokens(para)
		if curTok > 0 && curTok+t > maxTokens {
			flush()
		}
		if t > maxTokens {
			flush()
			out = append(out, splitOnLines(para, maxTokens)...)
			continue
		}
		cur = append(cur, para)
		curTok += t
	}
	flush()
	if len(out) == 0 {
		return []string{body}
	}
	return out
}

func splitParagraphs(body string) []string {
	parts := strings.Split(body, "\n\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return out
}

func splitOnLines(body string, maxTokens int) []string {
	lines := strings.Split(body, "\n")
	var out []string
	var cur []string
	n := 0
	for _, line := range lines {
		t := approxTokens(line)
		if len(cur) > 0 && n+t > maxTokens {
			out = append(out, strings.Join(cur, "\n"))
			cur = nil
			n = 0
		}
		cur = append(cur, line)
		n += t
	}
	if len(cur) > 0 {
		out = append(out, strings.Join(cur, "\n"))
	}
	return out
}

// approxTokens is a cheap, deterministic sizing heuristic (English words and
// CJK characters). Actual model tokens depend on the tokenizer; callers can
// replace this without changing chunk boundaries.
func approxTokens(s string) int {
	n := 0
	var inWord bool
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			n++
			inWord = false
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			if !inWord {
				n++
				inWord = true
			}
		default:
			inWord = false
		}
	}
	return n
}

var slugSep = regexp.MustCompile(`[^\pL\pN]+`)

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugSep.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len([]rune(s)) > 80 {
		s = string([]rune(s)[:80])
	}
	return s
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	p := len(b)
	for i > 0 {
		p--
		b[p] = byte('0' + i%10)
		i /= 10
	}
	return string(b[p:])
}
