package githubsource

import "testing"

func TestIsIgnoredPath(t *testing.T) {
	ignored := []string{
		"node_modules/left-pad/README.md",
		"MonthlyReports/pipeline/node_modules/yargs/README.md", // nested junk tree (luobu pilot, 2026-12)
		"vendor/github.com/foo/bar/README.md",
		"sub/vendor/pkg/doc.md",
		".git/hooks/README.md",
	}
	for _, p := range ignored {
		if !isIgnoredPath(p) {
			t.Errorf("isIgnoredPath(%q) = false, want true", p)
		}
	}
	kept := []string{
		"README.md",
		"docs/vendoring-strategy.md", // mentions vendor, not a vendor/ segment
		"CellManager/node_modules-runbook.md", // filename, not a directory segment
	}
	for _, p := range kept {
		if isIgnoredPath(p) {
			t.Errorf("isIgnoredPath(%q) = true, want false", p)
		}
	}
}
