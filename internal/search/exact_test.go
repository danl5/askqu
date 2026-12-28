package search

import (
	"reflect"
	"testing"
)

func TestExtractExactTermsFindsCodeLikeTokens(t *testing.T) {
	q := "How does ERR_RATE_LIMIT affect retry_after for payments/refund.ts? tokenBucketRefill"
	got := ExtractExactTerms(q)
	want := []string{"err_rate_limit", "retry_after", "payments/refund.ts", "tokenbucketrefill"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestExtractExactTermsQuotedPhrases(t *testing.T) {
	got := ExtractExactTerms(`explain "backoff with jitter" and 'last_retry' plus ` + "`HTTP 429`")
	want := []string{"backoff with jitter", "last_retry", "http 429"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestExtractExactTermsDoesNotTreatPlainWordsAsExact(t *testing.T) {
	if got := ExtractExactTerms("how do I handle a payment failure"); len(got) != 0 {
		t.Fatalf("plain natural language should not be exact tokens, got %q", got)
	}
	if got := ExtractExactTerms("HTTP2 404 OAuth2"); !reflect.DeepEqual(got, []string{"http2", "404", "oauth2"}) {
		t.Fatalf("digit tokens not recognised: %q", got)
	}
}

func TestExtractExactTermsDeduplicates(t *testing.T) {
	got := ExtractExactTerms("ERR_RATE_LIMIT err_rate_limit `ERR_RATE_LIMIT`")
	if !reflect.DeepEqual(got, []string{"err_rate_limit"}) {
		t.Fatalf("got %q", got)
	}
}
