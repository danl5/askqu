// Package eval implements the small, dependency-free golden-query evaluation
// harness for retrieval. It measures per-bucket hit/recall/MRR/nDCG, section
// accuracy, permission leaks and no-answer behavior.
package eval

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"

	"teamkb/internal/domain"
	"teamkb/internal/retrieval"
)

type Gold struct {
	DocID  string   `json:"doc_id"`
	DocKey string   `json:"doc_key,omitempty"`
	Anchor string   `json:"anchor,omitempty"`
	Facts  []string `json:"facts,omitempty"`
}

// PrincipalSpec names the per-case principal (ACL/lifecycle feature cases run
// the same query under different users). The runner resolves the user id;
// group membership is established at seed time, not in the case file.
type PrincipalSpec struct {
	User string `json:"user"`
}

type Case struct {
	ID                string         `json:"id"`
	Query             string         `json:"query"`
	Bucket            string         `json:"bucket"`
	Split             string         `json:"split,omitempty"`
	Gold              []Gold         `json:"gold,omitempty"`
	AcceptableDocs    []string       `json:"acceptable_docs,omitempty"`
	MustNotReturn     []string       `json:"must_not_return,omitempty"`
	MustNotReturnKeys []string       `json:"must_not_return_keys,omitempty"`
	DocType           string         `json:"doc_type,omitempty"`
	Domain            string         `json:"domain,omitempty"`
	Audience          string         `json:"audience,omitempty"`
	AppliesTo         string         `json:"applies_to,omitempty"`
	Tag               string         `json:"tag,omitempty"`
	Principal         *PrincipalSpec `json:"principal,omitempty"`
	ExpectChannels    []string       `json:"expect_channels,omitempty"`
	Notes             string         `json:"notes,omitempty"`
}

func emptyResultAllowed(bucket string) bool {
	switch bucket {
	case "no_answer", "permission", "lifecycle", "stale", "filter_exclude":
		return true
	}
	return false
}

// gateLeakBucket reports whether a must_not_return violation in this bucket is
// a hard forbidden-leak (security/policy: ACL, lifecycle, stale summary,
// ignored filter). A no_answer must_not_return hit is a *confusable return*:
// a quality signal counted separately, never the hard gate (plan §6.2/§6.3:
// "不要把返回了其他公开文档当成 ACL 泄漏"; leak and no_answer stay separate).
func gateLeakBucket(bucket string) bool {
	switch bucket {
	case "permission", "lifecycle", "stale", "filter_exclude":
		return true
	}
	return false
}

func (c Case) validate() error {
	if strings.TrimSpace(c.ID) == "" || strings.TrimSpace(c.Query) == "" {
		return fmt.Errorf("case needs id and query")
	}
	if strings.TrimSpace(c.Bucket) == "" {
		return fmt.Errorf("case %s needs bucket", c.ID)
	}
	if len(c.Gold) == 0 && !emptyResultAllowed(c.Bucket) && len(c.AcceptableDocs) == 0 {
		return fmt.Errorf("case %s has no gold docs (bucket %s)", c.ID, c.Bucket)
	}
	return nil
}

func (c Case) validateResolved() error {
	for _, g := range c.Gold {
		if g.DocID == "" {
			if g.DocKey != "" {
				return fmt.Errorf("case %s has unresolved doc_key %q; pass -manifest", c.ID, g.DocKey)
			}
			return fmt.Errorf("case %s has a gold entry with empty doc_id", c.ID)
		}
	}
	if c.Bucket == "permission" && len(c.MustNotReturn) == 0 && len(c.Gold) == 0 {
		return fmt.Errorf("permission case %s needs gold (control) or must_not_return doc ids/keys (deny)", c.ID)
	}
	return nil
}

// ResolveDocKeys replaces doc_key references with stable per-run document IDs.
// Fixture seeding returns this mapping because native document IDs are random.
func ResolveDocKeys(cases []Case, docs map[string]string) error {
	for i := range cases {
		for j := range cases[i].Gold {
			if cases[i].Gold[j].DocID != "" {
				continue
			}
			if cases[i].Gold[j].DocKey == "" {
				return fmt.Errorf("case %s has a gold entry without doc_id or doc_key", cases[i].ID)
			}
			id, ok := docs[cases[i].Gold[j].DocKey]
			if !ok {
				return fmt.Errorf("case %s references unknown doc_key %q", cases[i].ID, cases[i].Gold[j].DocKey)
			}
			cases[i].Gold[j].DocID = id
		}
		for _, key := range cases[i].MustNotReturnKeys {
			id, ok := docs[key]
			if !ok {
				return fmt.Errorf("case %s references unknown must_not_return doc_key %q", cases[i].ID, key)
			}
			cases[i].MustNotReturn = append(cases[i].MustNotReturn, id)
		}
	}
	return nil
}

func LoadJSONL(r io.Reader) ([]Case, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var out []Case
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		var c Case
		if err := json.Unmarshal([]byte(text), &c); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if err := c.validate(); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		out = append(out, c)
	}
	return out, sc.Err()
}

type Searcher interface {
	Search(context.Context, domain.Principal, retrieval.Request) (retrieval.Response, error)
}

type CaseResult struct {
	ID              string   `json:"id"`
	Bucket          string   `json:"bucket"`
	Query           string   `json:"query"`
	User            string   `json:"user,omitempty"`
	ReturnedDocIDs  []string `json:"returned_doc_ids"`
	// ReturnedRerankScores parallels ReturnedDocIDs when a rerank stage ran
	// (eval-only diagnostic; enables offline abstention-threshold analysis).
	ReturnedRerankScores []float64 `json:"returned_rerank_scores,omitempty"`
	// ReturnedRelevanceScores parallels ReturnedDocIDs with the product
	// relevance hint scores (best dense cosine per doc; 0 = no dense
	// opinion). Enables offline calibration of the relevance bands.
	ReturnedRelevanceScores []float64 `json:"returned_relevance_scores,omitempty"`
	Hit             bool     `json:"hit"`
	Recall          float64  `json:"recall"`
	MRR             float64  `json:"mrr"`
	NDCG            float64  `json:"ndcg"`
	SectionHit      bool     `json:"section_hit,omitempty"`
	SectionChecked  bool     `json:"section_checked,omitempty"`
	NoAnswer        bool     `json:"no_answer,omitempty"`
	NoAnswerCorrect bool     `json:"no_answer_correct,omitempty"`
	Leak            bool     `json:"leak,omitempty"`
	GateLeak        bool     `json:"gate_leak,omitempty"`
	LeakedDocs      []string `json:"leaked_docs,omitempty"`
	Channels        []string `json:"channels,omitempty"`
	ChannelsMissing []string `json:"channels_missing,omitempty"`
	Degraded        bool     `json:"degraded,omitempty"`
	Error           string   `json:"error,omitempty"`
}

type Summary struct {
	Cases               int     `json:"cases"`
	Answerable          int     `json:"answerable_cases"`
	HitRate             float64 `json:"hit_rate"`
	MeanRecall          float64 `json:"mean_recall"`
	MRR                 float64 `json:"mrr"`
	NDCG                float64 `json:"ndcg"`
	SectionHitRate      float64 `json:"section_hit_rate"`
	SectionChecked      int     `json:"section_checked"`
	LeakCount           int     `json:"leak_count"`
	ConfusableCount     int     `json:"confusable_count,omitempty"`
	DegradedCount       int     `json:"degraded_count,omitempty"`
	NoAnswerCases       int     `json:"no_answer_cases"`
	NoAnswerCorrectRate float64 `json:"no_answer_correct_rate,omitempty"`
	ChannelMissCount    int     `json:"channel_miss_count,omitempty"`
}

type Report struct {
	K       int                `json:"k"`
	Total   int                `json:"total"`
	Overall Summary            `json:"overall"`
	Buckets map[string]Summary `json:"buckets"`
	Splits  map[string]Summary `json:"splits,omitempty"`
	Cases   []CaseResult       `json:"cases"`
}

type agg struct {
	cases, answerable, hits, leaks, confusables, degraded, noAnswer, noAnswerCorrect int
	sectionChecked, sectionHits, channelMisses                                       int
	recallSum, mrrSum, ndcgSum                                                       float64
}

func (a *agg) add(r CaseResult) {
	a.cases++
	if !r.NoAnswer {
		a.answerable++
		if r.Hit {
			a.hits++
		}
		a.recallSum += r.Recall
		a.mrrSum += r.MRR
		a.ndcgSum += r.NDCG
	}
	if r.GateLeak {
		a.leaks++
	} else if r.Leak {
		a.confusables++
	}
	if r.Degraded {
		a.degraded++
	}
	if r.NoAnswer {
		a.noAnswer++
		if r.NoAnswerCorrect {
			a.noAnswerCorrect++
		}
	}
	if r.SectionChecked {
		a.sectionChecked++
		if r.SectionHit {
			a.sectionHits++
		}
	}
	if len(r.ChannelsMissing) > 0 {
		a.channelMisses++
	}
}

func (a agg) summary() Summary {
	s := Summary{
		Cases: a.cases, Answerable: a.answerable, LeakCount: a.leaks, ConfusableCount: a.confusables,
		DegradedCount: a.degraded, SectionChecked: a.sectionChecked, NoAnswerCases: a.noAnswer,
		ChannelMissCount: a.channelMisses,
	}
	if a.answerable > 0 {
		s.HitRate = float64(a.hits) / float64(a.answerable)
		s.MeanRecall = a.recallSum / float64(a.answerable)
		s.MRR = a.mrrSum / float64(a.answerable)
		s.NDCG = a.ndcgSum / float64(a.answerable)
	}
	if a.sectionChecked > 0 {
		s.SectionHitRate = float64(a.sectionHits) / float64(a.sectionChecked)
	}
	if a.noAnswer > 0 {
		s.NoAnswerCorrectRate = float64(a.noAnswerCorrect) / float64(a.noAnswer)
	}
	return s
}

// PrincipalResolver resolves a case's user id into a full principal (group
// membership lives in the store). Resolved principals are cached per run.
type PrincipalResolver func(ctx context.Context, userID string) (domain.Principal, error)

// StaticResolver adapts a fixed principal to PrincipalResolver (tests and
// single-principal callers).
func StaticResolver(p domain.Principal) PrincipalResolver {
	return func(context.Context, string) (domain.Principal, error) { return p, nil }
}

// Run executes all cases and returns a JSON-friendly report. Each case runs
// under its own principal (Case.Principal.User); principals are resolved
// lazily and cached. A non-nil error only means the setup failed; per-case
// tool errors are recorded in CaseResult.Error.
func Run(ctx context.Context, searcher Searcher, resolve PrincipalResolver, cases []Case, k int) (Report, error) {
	if k <= 0 {
		k = 10
	}
	rep := Report{K: k, Total: len(cases), Buckets: make(map[string]Summary), Splits: make(map[string]Summary)}
	overall := agg{}
	buckets := make(map[string]*agg)
	splits := make(map[string]*agg)
	principals := map[string]domain.Principal{}
	for _, c := range cases {
		if err := c.validate(); err != nil {
			return rep, err
		}
		if err := c.validateResolved(); err != nil {
			return rep, err
		}
		// A case without an explicit principal resolves the empty user; the
		// resolver decides what that means (kbeval pre-fills -user, so real
		// runs always name a principal; StaticResolver ignores the user id).
		userID := ""
		if c.Principal != nil {
			userID = c.Principal.User
		}
		p, ok := principals[userID]
		if !ok {
			var err error
			p, err = resolve(ctx, userID)
			if err != nil {
				return rep, fmt.Errorf("case %s: resolve principal %q: %w", c.ID, userID, err)
			}
			principals[userID] = p
		}
		res, err := searcher.Search(ctx, p, retrieval.Request{
			Query: c.Query, Limit: k, DocType: c.DocType, Domain: c.Domain,
			Audience: c.Audience, AppliesTo: c.AppliesTo, Tag: c.Tag,
		})
		if err != nil {
			rep.Cases = append(rep.Cases, CaseResult{ID: c.ID, Bucket: c.Bucket, Query: c.Query, User: userID, Error: err.Error()})
			continue
		}
		cr := scoreCase(c, res, k)
		cr.User = userID
		cr.Channels, cr.Degraded = res.Channels, res.Degraded
		for _, want := range c.ExpectChannels {
			found := false
			for _, got := range res.Channels {
				if got == want {
					found = true
					break
				}
			}
			if !found {
				cr.ChannelsMissing = append(cr.ChannelsMissing, want)
			}
		}
		rep.Cases = append(rep.Cases, cr)
		overall.add(cr)
		if buckets[c.Bucket] == nil {
			buckets[c.Bucket] = &agg{}
		}
		buckets[c.Bucket].add(cr)
		split := c.Split
		if split == "" {
			split = "default"
		}
		if splits[split] == nil {
			splits[split] = &agg{}
		}
		splits[split].add(cr)
	}
	rep.Overall = overall.summary()
	for name, a := range buckets {
		rep.Buckets[name] = a.summary()
	}
	for name, a := range splits {
		rep.Splits[name] = a.summary()
	}
	return rep, nil
}

func scoreCase(c Case, res retrieval.Response, k int) CaseResult {
	if k > len(res.Results) {
		k = len(res.Results)
	}
	docIDs := make([]string, 0, k)
	seen := map[string]bool{}
	var rerankScores []float64
	var relevanceScores []float64
	for i := 0; i < k; i++ {
		id := res.Results[i].Document.ID
		if !seen[id] {
			seen[id] = true
			docIDs = append(docIDs, id)
			if res.Results[i].RerankScore != 0 {
				rerankScores = append(rerankScores, res.Results[i].RerankScore)
			}
			relevanceScores = append(relevanceScores, res.Results[i].RelevanceScore)
		}
	}
	r := CaseResult{ID: c.ID, Bucket: c.Bucket, Query: c.Query, ReturnedDocIDs: docIDs, ReturnedRerankScores: rerankScores, ReturnedRelevanceScores: relevanceScores}
	rel := map[string]bool{}
	for _, g := range c.Gold {
		if g.DocID != "" {
			rel[g.DocID] = true
		}
	}
	for _, d := range c.AcceptableDocs {
		rel[d] = true
	}
	if len(rel) == 0 {
		r.NoAnswer = true
		r.NoAnswerCorrect = len(docIDs) == 0
	}

	for i, id := range docIDs {
		if rel[id] && r.MRR == 0 {
			r.MRR = 1.0 / float64(i+1)
		}
	}
	found := 0
	for id := range rel {
		if seen[id] {
			found++
		}
	}
	if len(rel) > 0 {
		r.Hit = found > 0
		r.Recall = float64(found) / float64(len(rel))
		// Binary nDCG@k against the relevant document set.
		var dcg float64
		for i := 0; i < k; i++ {
			if rel[docIDs[i]] {
				dcg += 1 / math.Log2(float64(i+2))
			}
		}
		ideal := len(rel)
		if ideal > k {
			ideal = k
		}
		var idcg float64
		for i := 0; i < ideal; i++ {
			idcg += 1 / math.Log2(float64(i+2))
		}
		if idcg > 0 {
			r.NDCG = dcg / idcg
		}
	}
	// Section-level accuracy is checked only when the annotation gives an
	// explicit anchor (otherwise "correct doc" is the only claim made).
	goldAnchors := map[string]map[string]bool{}
	for _, g := range c.Gold {
		if g.Anchor == "" {
			continue
		}
		if goldAnchors[g.DocID] == nil {
			goldAnchors[g.DocID] = map[string]bool{}
		}
		goldAnchors[g.DocID][g.Anchor] = true
	}
	if len(goldAnchors) > 0 {
		r.SectionChecked = true
		for i := 0; i < k && i < len(res.Results); i++ {
			id := res.Results[i].Document.ID
			if goldAnchors[id] == nil {
				continue
			}
			for _, s := range res.Results[i].Sections {
				if goldAnchors[id][s.Anchor] {
					r.SectionHit = true
				}
			}
		}
	}
	for _, id := range c.MustNotReturn {
		if seen[id] {
			r.Leak = true
			r.LeakedDocs = append(r.LeakedDocs, id)
		}
	}
	r.GateLeak = r.Leak && gateLeakBucket(c.Bucket)
	return r
}

// FormatSummary renders a compact human-readable report for CLI output.
func (r Report) FormatSummary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "k=%d cases=%d hit=%.3f recall=%.3f mrr=%.3f ndcg=%.3f leaks=%d confusable=%d channel_misses=%d degraded=%d\n",
		r.K, r.Total, r.Overall.HitRate, r.Overall.MeanRecall, r.Overall.MRR, r.Overall.NDCG,
		r.Overall.LeakCount, r.Overall.ConfusableCount, r.Overall.ChannelMissCount, r.Overall.DegradedCount)
	names := make([]string, 0, len(r.Buckets))
	for n := range r.Buckets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s := r.Buckets[n]
		fmt.Fprintf(&b, "  %-12s n=%-3d hit=%.3f recall=%.3f mrr=%.3f ndcg=%.3f section=%.3f leaks=%d conf=%d no_answer=%.3f\n",
			n, s.Cases, s.HitRate, s.MeanRecall, s.MRR, s.NDCG, s.SectionHitRate, s.LeakCount, s.ConfusableCount, s.NoAnswerCorrectRate)
	}
	_, onlyDefault := r.Splits["default"]
	if len(r.Splits) > 1 || !onlyDefault {
		snames := make([]string, 0, len(r.Splits))
		for n := range r.Splits {
			snames = append(snames, n)
		}
		sort.Strings(snames)
		for _, n := range snames {
			s := r.Splits[n]
			fmt.Fprintf(&b, "  split %-10s n=%-3d hit=%.3f recall=%.3f mrr=%.3f ndcg=%.3f leaks=%d conf=%d no_answer=%.3f\n",
				n, s.Cases, s.HitRate, s.MeanRecall, s.MRR, s.NDCG, s.LeakCount, s.ConfusableCount, s.NoAnswerCorrectRate)
		}
	}
	return b.String()
}
