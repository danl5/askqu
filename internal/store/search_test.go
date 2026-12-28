package store

import (
	"strings"
	"testing"
)

func TestLexicalLooseQuery(t *testing.T) {
	got := lexicalLooseQuery("How does ERR_RATE_LIMIT affect retry_after? retry_after")
	want := "'err_rate_limit' | 'affect' | 'retry_after'"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := lexicalLooseQuery("   --- "); got != "" {
		t.Fatalf("empty query expected, got %q", got)
	}
	if got := lexicalLooseQuery("foo'bar OR baz"); !strings.Contains(got, "'foo' | 'bar' | 'baz'") {
		t.Fatalf("operator characters must not enter the tsquery: %q", got)
	}
	if got := lexicalLooseQuery("what is the retry after"); got != "'retry' | 'after'" {
		t.Fatalf("stopwords must not drive lexical recall: %q", got)
	}
}

func TestVectorLiteral(t *testing.T) {
	got := VectorLiteral([]float32{0.5, -0.25})
	if got != "[0.5,-0.25]" {
		t.Fatalf("got %q", got)
	}
}
