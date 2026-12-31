package confluencesource

import (
	"strings"
	"testing"
)

func TestStorageToMarkdownBasic(t *testing.T) {
	in := `<h1>Deploy runbook</h1><p>Use <strong>this</strong> guide <em>carefully</em>. See <a href="https://example.com/run">the runbook</a>.</p><p>Inline <code>kubectl get pods</code> here.</p>`
	out := StorageToMarkdown(in)
	for _, want := range []string{
		"# Deploy runbook",
		"Use **this** guide *carefully*.",
		"[the runbook](https://example.com/run)",
		"Inline `kubectl get pods` here.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestStorageToMarkdownCodeMacro(t *testing.T) {
	in := `<p>Roll back:</p><ac:structured-macro ac:name="code"><ac:parameter ac:name="language">bash</ac:parameter><ac:plain-text-body><![CDATA[kubectl rollout undo deploy/api
if [ "$?" -ne 0 ]; then echo "failed <bad>"; fi]]></ac:plain-text-body></ac:structured-macro>`
	out := StorageToMarkdown(in)
	want := "```bash\nkubectl rollout undo deploy/api\nif [ \"$?\" -ne 0 ]; then echo \"failed <bad>\"; fi\n```"
	if !strings.Contains(out, want) {
		t.Fatalf("code macro mismatch:\n%s", out)
	}
}

func TestStorageToMarkdownInfoMacro(t *testing.T) {
	in := `<ac:structured-macro ac:name="info"><ac:parameter ac:name="title">Heads up</ac:parameter><ac:rich-text-body><p>Maintenance on Sunday.</p></ac:rich-text-body></ac:structured-macro>`
	out := StorageToMarkdown(in)
	if !strings.Contains(out, "> **Heads up**") || !strings.Contains(out, "> Maintenance on Sunday.") {
		t.Fatalf("info macro mismatch:\n%s", out)
	}
}

func TestStorageToMarkdownLists(t *testing.T) {
	in := `<ul><li>first</li><li>second<ul><li>nested a</li><li>nested b</li></ul></li></ul><ol><li>one</li><li>two</li></ol>`
	out := StorageToMarkdown(in)
	for _, want := range []string{"- first", "- second", "  - nested a", "  - nested b", "1. one", "2. two"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestStorageToMarkdownTable(t *testing.T) {
	in := `<table><tbody><tr><th>Name</th><th>Owner</th></tr><tr><td>api</td><td>alice</td></tr><tr><td>worker</td><td>bob</td></tr></tbody></table>`
	out := StorageToMarkdown(in)
	for _, want := range []string{"| Name | Owner |", "| --- | --- |", "| api | alice |", "| worker | bob |"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestStorageToMarkdownACLink(t *testing.T) {
	in := `<p>See <ac:link><ri:page ri:content-title="Deploy guide"/><ac:plain-text-link-body><![CDATA[the deploy guide]]></ac:plain-text-link-body></ac:link> and <ac:link><ri:url ri:value="https://status.example.com"/></ac:link>.</p>`
	out := StorageToMarkdown(in)
	if !strings.Contains(out, "the deploy guide") {
		t.Fatalf("internal link text lost:\n%s", out)
	}
	if !strings.Contains(out, "[https://status.example.com](https://status.example.com)") &&
		!strings.Contains(out, "https://status.example.com") {
		t.Fatalf("url link lost:\n%s", out)
	}
}

func TestStorageToMarkdownImageAndStatus(t *testing.T) {
	in := `<p>State: <ac:structured-macro ac:name="status"><ac:parameter ac:name="title">Done</ac:parameter></ac:structured-macro></p><ac:image><ri:attachment ri:filename="arch.png"/></ac:image><ac:structured-macro ac:name="toc"/>`
	out := StorageToMarkdown(in)
	if !strings.Contains(out, "`Done`") {
		t.Fatalf("status macro lost:\n%s", out)
	}
	if !strings.Contains(out, "![arch.png](arch.png)") {
		t.Fatalf("image lost:\n%s", out)
	}
	if strings.Contains(out, "toc") {
		t.Fatalf("toc macro should be dropped:\n%s", out)
	}
}

func TestStorageToMarkdownUnknownTransparent(t *testing.T) {
	in := `<div class="wrapper"><ac:structured-macro ac:name="some-plugin"><ac:rich-text-body><p>plugin body</p></ac:rich-text-body></ac:structured-macro></div>`
	out := StorageToMarkdown(in)
	if !strings.Contains(out, "plugin body") {
		t.Fatalf("unknown macro content dropped:\n%s", out)
	}
}

func TestStorageToMarkdownEmpty(t *testing.T) {
	if out := StorageToMarkdown(""); out != "\n" && strings.TrimSpace(out) != "" {
		t.Fatalf("empty input should yield empty output, got %q", out)
	}
}
