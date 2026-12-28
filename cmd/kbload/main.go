// Command kbload runs a bounded-rate, closed-loop HTTP search load test
// against the knowledge-base API.
//
// Example:
//
//	KB_LOAD_TOKEN=kb_... go run ./cmd/kbload -base http://127.0.0.1:8080 \
//	  -qps 100 -concurrency 20 -duration 30s -json load-report.json
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"teamkb/internal/eval"
)

type outcome struct {
	latency time.Duration
	status  int
	err     string
}

type report struct {
	TargetQPS       float64        `json:"target_qps"`
	Concurrency     int            `json:"concurrency"`
	DurationSeconds float64        `json:"duration_seconds"`
	Requests        int            `json:"requests"`
	Successes       int            `json:"successes"`
	Non2xx          int            `json:"non_2xx"`
	Errors          int            `json:"errors"`
	AchievedQPS     float64        `json:"achieved_qps"`
	SuccessQPS      float64        `json:"success_qps"`
	P50Milliseconds float64        `json:"p50_ms"`
	P90Milliseconds float64        `json:"p90_ms"`
	P95Milliseconds float64        `json:"p95_ms"`
	P99Milliseconds float64        `json:"p99_ms"`
	MaxMilliseconds float64        `json:"max_ms"`
	ErrorSamples    []string       `json:"error_samples,omitempty"`
	StatusCodes     map[string]int `json:"status_codes"`
	Queries         int            `json:"query_count"`
}

func main() {
	var (
		base        = flag.String("base", "http://127.0.0.1:8080", "API base URL")
		qps         = flag.Float64("qps", 100, "target total requests per second")
		conc        = flag.Int("concurrency", 20, "worker concurrency")
		duration    = flag.Duration("duration", 20*time.Second, "test duration")
		token       = flag.String("token", os.Getenv("KB_LOAD_TOKEN"), "Authorization bearer token")
		devUser     = flag.String("dev-user", os.Getenv("KB_LOAD_USER"), "X-KB-Dev-User fallback identity")
		queriesFile = flag.String("queries-file", "", "optional JSONL golden-query file")
		limit       = flag.Int("limit", 8, "search result limit")
		timeout     = flag.Duration("timeout", 55*time.Second, "per-request HTTP timeout")
		jsonPath    = flag.String("json", "", "write JSON report to this path")
	)
	flag.Parse()
	if *qps <= 0 || *conc <= 0 || *duration <= 0 {
		fmt.Fprintln(os.Stderr, "qps, concurrency and duration must be positive")
		os.Exit(2)
	}
	if *token == "" && *devUser == "" {
		fmt.Fprintln(os.Stderr, "set KB_LOAD_TOKEN or -dev-user")
		os.Exit(2)
	}
	queries, err := loadQueries(*queriesFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	interval := time.Duration(float64(time.Second) * float64(*conc) / *qps)
	if interval <= 0 {
		interval = time.Nanosecond
	}
	outcomes := make(chan outcome, *conc*4)
	deadline := time.Now().Add(*duration)
	var wg sync.WaitGroup
	wg.Add(*conc)
	client := &http.Client{
		Timeout: *timeout,
		Transport: &http.Transport{
			MaxIdleConns: 100, MaxIdleConnsPerHost: 100, MaxConnsPerHost: 100,
			DisableCompression: true, IdleConnTimeout: 90 * time.Second,
		},
	}
	start := time.Now()
	for w := 0; w < *conc; w++ {
		go func(worker int) {
			defer wg.Done()
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			qi := worker
			for {
				now := time.Now()
				if !now.Before(deadline) {
					return
				}
				select {
				case <-ticker.C:
				case <-time.After(time.Until(deadline)):
					return
				}
				q := queries[qi%len(queries)]
				qi++
				outcomes <- doSearch(client, *base, *token, *devUser, q, *limit)
			}
		}(w)
	}
	go func() { wg.Wait(); close(outcomes) }()
	rep := report{TargetQPS: *qps, Concurrency: *conc, DurationSeconds: duration.Seconds(),
		Queries: len(queries), StatusCodes: map[string]int{}}
	var samples []outcome
	for o := range outcomes {
		samples = append(samples, o)
		rep.Requests++
		rep.StatusCodes[strconv.Itoa(o.status)]++
		if o.status >= 200 && o.status < 300 && o.err == "" {
			rep.Successes++
		} else if o.status >= 200 && o.status < 300 {
			rep.Errors++
		} else if o.err != "" {
			rep.Errors++
		} else {
			rep.Non2xx++
		}
		if o.err != "" && len(rep.ErrorSamples) < 5 {
			rep.ErrorSamples = append(rep.ErrorSamples, o.err)
		}
	}
	elapsed := time.Since(start).Seconds()
	rep.AchievedQPS = float64(rep.Requests) / elapsed
	rep.SuccessQPS = float64(rep.Successes) / elapsed
	var lat []float64
	for _, s := range samples {
		lat = append(lat, float64(s.latency.Microseconds())/1000)
	}
	sort.Float64s(lat)
	rep.P50Milliseconds = percentile(lat, 50)
	rep.P90Milliseconds = percentile(lat, 90)
	rep.P95Milliseconds = percentile(lat, 95)
	rep.P99Milliseconds = percentile(lat, 99)
	if len(lat) > 0 {
		rep.MaxMilliseconds = lat[len(lat)-1]
	}
	body, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(body))
	if *jsonPath != "" {
		if err := os.WriteFile(*jsonPath, append(body, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "write report:", err)
			os.Exit(1)
		}
	}
	if rep.Errors > 0 || rep.Non2xx > 0 {
		os.Exit(1)
	}
}

func doSearch(c *http.Client, base, token, devUser, query string, limit int) outcome {
	q := url.Values{}
	q.Set("q", query)
	q.Set("limit", strconv.Itoa(limit))
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, strings.TrimRight(base, "/")+"/api/search?"+q.Encode(), nil)
	if err != nil {
		return outcome{err: err.Error()}
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	} else {
		req.Header.Set("X-KB-Dev-User", devUser)
	}
	start := time.Now()
	resp, err := c.Do(req)
	if err != nil {
		return outcome{latency: time.Since(start), status: 0, err: err.Error()}
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	lat := time.Since(start)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return outcome{latency: lat, status: resp.StatusCode, err: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncate(buf.String(), 160))}
	}
	return outcome{latency: lat, status: resp.StatusCode}
}

func loadQueries(path string) ([]string, error) {
	if path == "" {
		return []string{
			"retry_after", "how to retry a failed payment", "runbook",
			"architecture decision record", "payment failure troubleshooting",
			"onboarding", "ERR_RATE_LIMIT", "how do I get access",
		}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cases, err := eval.LoadJSONL(f)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(cases))
	for _, c := range cases {
		out = append(out, c.Query)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no queries in %s", path)
	}
	return out, nil
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(sorted) {
		i = len(sorted) - 1
	}
	return sorted[i]
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
