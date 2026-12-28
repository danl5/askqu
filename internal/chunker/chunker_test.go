package chunker

import (
	"strings"
	"testing"
)

func TestSplitHeadingHierarchy(t *testing.T) {
	md := "# Title\nIntro text\n\n## Setup\nInstall it\n\n### Details\nMore detail\n\n## Usage\nUse it\n"
	got := Split("My Doc", "my summary", md)
	if len(got) != 4 {
		t.Fatalf("got %d chunks, want 4: %+v", len(got), got)
	}
	wantPaths := [][]string{
		{"Title"}, {"Title", "Setup"}, {"Title", "Setup", "Details"}, {"Title", "Usage"},
	}
	for i, w := range wantPaths {
		if strings.Join(got[i].HeadingPath, "/") != strings.Join(w, "/") {
			t.Errorf("chunk %d path=%v, want %v", i, got[i].HeadingPath, w)
		}
		if got[i].Ordinal != i {
			t.Errorf("chunk %d ordinal=%d", i, got[i].Ordinal)
		}
		if !strings.Contains(got[i].SearchText, "my summary") {
			t.Errorf("chunk %d search text missing summary", i)
		}
	}
	if got[0].Anchor != "title" || got[1].Anchor != "setup" || got[2].Anchor != "details" {
		t.Fatalf("unexpected anchors: %q %q %q", got[0].Anchor, got[1].Anchor, got[2].Anchor)
	}
}

func TestSplitIgnoresHeadingInsideCodeFence(t *testing.T) {
	md := "# Doc\n\n```sh\n## not a heading\necho hi\n```\n\nAfter code\n"
	got := Split("Doc", "", md)
	if len(got) != 1 {
		t.Fatalf("fenced fake heading split document: %+v", got)
	}
	if !strings.Contains(got[0].Body, "## not a heading") || !strings.Contains(got[0].Body, "After code") {
		t.Fatalf("code fence content lost: %q", got[0].Body)
	}
}

func TestSplitLongSection(t *testing.T) {
	para := strings.Repeat("word ", 220)
	md := "# Big\n\n" + strings.Join([]string{para, para, para, para}, "\n\n")
	got := Split("Doc", "", md)
	if len(got) < 2 {
		t.Fatalf("long section was not split: %d chunks", len(got))
	}
	if got[0].Anchor != "big" || got[1].Anchor != "big-2" {
		t.Fatalf("unexpected split anchors: %q %q", got[0].Anchor, got[1].Anchor)
	}
	for i, c := range got {
		if c.Ordinal != i || c.ContentHash == "" {
			t.Fatalf("bad chunk metadata at %d: %+v", i, c)
		}
	}
}

func TestSplitNoHeadingAndDuplicateSlugs(t *testing.T) {
	got := Split("My Title", "", "Just text without headings.")
	if len(got) != 1 || got[0].HeadingPath[0] != "My Title" {
		t.Fatalf("no-heading doc path wrong: %+v", got)
	}
	dup := Split("Doc", "", "# Same\nOne\n\n# Same\nTwo\n")
	if len(dup) != 2 || dup[0].Anchor == dup[1].Anchor {
		t.Fatalf("duplicate headings need unique anchors: %+v", dup)
	}
}

func TestSplitStripsFrontmatter(t *testing.T) {
	md := "---\ntitle: x\ntype: note\n---\n# Real\nBody\n"
	got := Split("Doc", "", md)
	if len(got) != 1 || strings.Contains(got[0].Body, "type: note") {
		t.Fatalf("frontmatter leaked into chunk: %+v", got)
	}
}
