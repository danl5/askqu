package eval

import (
	"context"
	"strings"
	"testing"

	"teamkb/internal/domain"
	"teamkb/internal/retrieval"
	"teamkb/internal/store"
)

type fakeSearcher map[string]retrieval.Response

func (f fakeSearcher) Search(_ context.Context, _ domain.Principal, req retrieval.Request) (retrieval.Response, error) {
	return f[req.Query], nil
}

func resp(ids ...string) retrieval.Response {
	var r retrieval.Response
	for _, id := range ids {
		r.Results = append(r.Results, retrieval.Result{Document: store.DocumentRecord{ID: id}, Sections: []retrieval.SectionResult{{Anchor: "a"}}})
	}
	r.Count = len(r.Results)
	return r
}

func TestRunMetrics(t *testing.T) {
	cases := []Case{
		{ID: "q1", Query: "first", Bucket: "exact", Split: "holdout", Gold: []Gold{{DocID: "d1", Anchor: "a"}}},
		{ID: "q2", Query: "second", Bucket: "fuzzy", Split: "holdout", Gold: []Gold{{DocID: "d2"}}},
		{ID: "q3", Query: "leak", Bucket: "permission", Split: "dev", Gold: []Gold{{DocID: "d3"}}, MustNotReturn: []string{"secret"}},
		{ID: "q4", Query: "none", Bucket: "no_answer", Split: "dev", MustNotReturn: []string{"something"}},
	}
	s := fakeSearcher{
		"first":  resp("d1", "x"),
		"second": resp("x", "d2"),
		"leak":   resp("secret"),
		"none":   resp("something"),
	}
	rep, err := Run(context.Background(), s, StaticResolver(domain.Principal{}), cases, 10)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]CaseResult{}
	for _, c := range rep.Cases {
		byID[c.ID] = c
	}
	if !byID["q1"].Hit || byID["q1"].MRR != 1 || byID["q1"].Recall != 1 || byID["q1"].NDCG != 1 {
		t.Fatalf("q1 metrics wrong: %+v", byID["q1"])
	}
	if byID["q2"].MRR != 0.5 || byID["q2"].Recall != 1 {
		t.Fatalf("q2 metrics wrong: %+v", byID["q2"])
	}
	if !byID["q3"].Leak || !byID["q3"].GateLeak || len(byID["q3"].LeakedDocs) != 1 {
		t.Fatalf("q3 gate leak not detected: %+v", byID["q3"])
	}
	if !byID["q4"].NoAnswer || byID["q4"].NoAnswerCorrect {
		t.Fatalf("q4 no-answer should be false-positive: %+v", byID["q4"])
	}
	// A no_answer must_not_return hit is a confusable return (soft quality
	// signal), not a hard forbidden leak (plan §6.2/§6.3 metric split).
	if !byID["q4"].Leak || byID["q4"].GateLeak {
		t.Fatalf("q4 confusable return must not be a gate leak: %+v", byID["q4"])
	}
	if rep.Overall.LeakCount != 1 || rep.Overall.ConfusableCount != 1 {
		t.Fatalf("leak/confusable split wrong: %+v", rep.Overall)
	}
	if rep.Overall.Answerable != 3 || rep.Overall.HitRate < 0.66 || rep.Overall.HitRate > 0.67 {
		t.Fatalf("no-answer must not dilute hit rate: %+v", rep.Overall)
	}
	if rep.Buckets["exact"].HitRate != 1 || rep.Buckets["fuzzy"].NDCG <= 0 {
		t.Fatalf("bucket metrics wrong: %+v", rep.Buckets)
	}
	if rep.Splits["holdout"].Cases != 2 || rep.Splits["dev"].Cases != 2 ||
		rep.Splits["dev"].LeakCount != 1 || rep.Splits["dev"].ConfusableCount != 1 {
		t.Fatalf("split aggregates wrong: %+v", rep.Splits)
	}
}

func TestLoadJSONLValidation(t *testing.T) {
	input := `{"id":"1","query":"q","bucket":"exact","gold":[{"doc_id":"d"}]}` + "\n\n"
	cases, err := LoadJSONL(strings.NewReader(input))
	if err != nil || len(cases) != 1 || cases[0].ID != "1" {
		t.Fatalf("load: %+v err=%v", cases, err)
	}
	if _, err := LoadJSONL(strings.NewReader(`{"id":"1","query":"q","bucket":"exact"}`)); err == nil {
		t.Fatal("empty gold for non-no_answer must be rejected")
	}
}

type captureSearcher struct {
	last retrieval.Request
	resp retrieval.Response
}

func (c *captureSearcher) Search(_ context.Context, _ domain.Principal, req retrieval.Request) (retrieval.Response, error) {
	c.last = req
	return c.resp, nil
}

func TestRunPassesFiltersAndRecordsChannels(t *testing.T) {
	s := &captureSearcher{resp: retrieval.Response{Channels: []string{"lexical"}}}
	s.resp.Results = []retrieval.Result{{Document: store.DocumentRecord{ID: "d1"}}}
	c := Case{ID: "f", Query: "retry", Bucket: "filter", Gold: []Gold{{DocID: "d1"}},
		DocType: "runbook", Domain: "compute", Audience: "sre", AppliesTo: "v2", Tag: "retry"}
	rep, err := Run(context.Background(), s, StaticResolver(domain.Principal{}), []Case{c}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if s.last.DocType != "runbook" || s.last.Domain != "compute" || s.last.Audience != "sre" ||
		s.last.AppliesTo != "v2" || s.last.Tag != "retry" {
		t.Fatalf("filters not passed to searcher: %+v", s.last)
	}
	if len(rep.Cases) != 1 || len(rep.Cases[0].Channels) != 1 || rep.Cases[0].Channels[0] != "lexical" {
		t.Fatalf("channels not recorded: %+v", rep.Cases)
	}
}

type principalCaptureSearcher struct {
	users []string
	resp  retrieval.Response
}

func (c *principalCaptureSearcher) Search(_ context.Context, p domain.Principal, _ retrieval.Request) (retrieval.Response, error) {
	c.users = append(c.users, string(p.ID))
	return c.resp, nil
}

func TestRunPerCasePrincipalAndExpectChannels(t *testing.T) {
	s := &principalCaptureSearcher{resp: retrieval.Response{
		Results:  []retrieval.Result{{Document: store.DocumentRecord{ID: "d1"}}},
		Count:    1,
		Channels: []string{"lexical"},
	}}
	cases := []Case{
		{ID: "a", Query: "q", Bucket: "exact", Gold: []Gold{{DocID: "d1"}}, Principal: &PrincipalSpec{User: "alice"}},
		{ID: "b", Query: "q", Bucket: "exact", Gold: []Gold{{DocID: "d1"}}, Principal: &PrincipalSpec{User: "bob"}},
		{ID: "c", Query: "q", Bucket: "exact", Gold: []Gold{{DocID: "d1"}}, Principal: &PrincipalSpec{User: "alice"},
			ExpectChannels: []string{"summary"}},
	}
	resolved := map[string]int{}
	resolve := func(_ context.Context, userID string) (domain.Principal, error) {
		resolved[userID]++
		return domain.Principal{ID: domain.UserID(userID)}, nil
	}
	rep, err := Run(context.Background(), s, resolve, cases, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 2 || resolved["alice"] != 1 || resolved["bob"] != 1 {
		t.Fatalf("principals must resolve once per user: %+v", resolved)
	}
	if len(s.users) != 3 || s.users[0] != "alice" || s.users[1] != "bob" || s.users[2] != "alice" {
		t.Fatalf("per-case principal not used for search: %v", s.users)
	}
	if len(rep.Cases[2].ChannelsMissing) != 1 || rep.Cases[2].ChannelsMissing[0] != "summary" {
		t.Fatalf("missing summary channel not detected: %+v", rep.Cases[2])
	}
	if rep.Cases[0].ChannelsMissing != nil || rep.Overall.ChannelMissCount != 1 {
		t.Fatalf("channel miss accounting wrong: %+v", rep.Overall)
	}
	if rep.Cases[2].User != "alice" {
		t.Fatalf("case result must echo the user: %+v", rep.Cases[2])
	}
}

func TestResolveDocKeysAndUnresolvedGuard(t *testing.T) {
	input := `{"id":"k","query":"q","bucket":"permission","gold":[],"must_not_return_keys":["secret"],"notes":"x"}` +
		"\n" + `{"id":"a","query":"a","bucket":"exact","gold":[{"doc_key":"retry","anchor":"retry-policy"}]}` + "\n"
	cases, err := LoadJSONL(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), fakeSearcher{}, StaticResolver(domain.Principal{}), cases, 5); err == nil {
		t.Fatal("unresolved doc_key must be rejected")
	}
	if err := ResolveDocKeys(cases, map[string]string{"retry": "d-retry", "secret": "d-secret"}); err != nil {
		t.Fatal(err)
	}
	if cases[1].Gold[0].DocID != "d-retry" || len(cases[0].MustNotReturn) != 1 || cases[0].MustNotReturn[0] != "d-secret" {
		t.Fatalf("doc keys not resolved: %+v", cases)
	}
}
