package store

import (
	"context"
	"time"
)

// Search quality observability (docs/askqu-design.md §11): the query_logs
// table has existed since 0001; these methods finally write and read it.
// Logging must never fail a search request — callers log-and-continue.

// LogQuery records one search. resultDocIDs empty = a no-result query.
func (s *Store) LogQuery(ctx context.Context, principalID, query string, resultDocIDs []string, latencyMs int) error {
	if resultDocIDs == nil {
		resultDocIDs = []string{}
	}
	_, err := s.Pool.Exec(ctx, `
		insert into query_logs (principal_id, query, result_doc_ids, latency_ms)
		values ($1, $2, $3::uuid[], $4)`, principalID, query, resultDocIDs, latencyMs)
	return err
}

// QualityWindow holds query counts for one trailing time window.
type QualityWindow struct {
	Days         int     `json:"days"`
	Queries      int     `json:"queries"`
	NoResults    int     `json:"no_results"`
	NoResultRate float64 `json:"no_result_rate"`
}

// TopQuery is one frequent query string in the trailing 30 days.
type TopQuery struct {
	Query    string `json:"query"`
	Count    int    `json:"count"`
	NoResult bool   `json:"no_result"` // true when its latest run returned nothing
}

// NoResultSample is one recent query that returned nothing.
type NoResultSample struct {
	PrincipalID string    `json:"principal_id"`
	Query       string    `json:"query"`
	Ts          time.Time `json:"ts"`
}

// QualityStats is the admin quality dashboard payload.
type QualityStats struct {
	Windows   []QualityWindow  `json:"windows"`
	Top       []TopQuery       `json:"top_queries"`
	NoResults []NoResultSample `json:"no_result_samples"`
}

// QualityStats aggregates query_logs for the admin dashboard: no-result
// rates over 7/30 days, the top queries of the last 30 days, and recent
// no-result samples.
func (s *Store) QualityStats(ctx context.Context) (*QualityStats, error) {
	out := &QualityStats{Windows: make([]QualityWindow, 0, 2), Top: []TopQuery{}, NoResults: []NoResultSample{}}
	for _, days := range []int{7, 30} {
		var w QualityWindow
		w.Days = days
		if err := s.Pool.QueryRow(ctx, `
			select count(*)::int,
			       count(*) filter (where cardinality(result_doc_ids)=0)::int
			from query_logs where ts > now() - make_interval(days => $1)`, days).
			Scan(&w.Queries, &w.NoResults); err != nil {
			return nil, err
		}
		if w.Queries > 0 {
			w.NoResultRate = float64(w.NoResults) / float64(w.Queries)
		}
		out.Windows = append(out.Windows, w)
	}
	rows, err := s.Pool.Query(ctx, `
		select query, count(*)::int,
		       bool_and(cardinality(result_doc_ids)=0) as all_empty
		from query_logs where ts > now() - interval '30 days'
		group by query order by count(*) desc, query limit 10`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t TopQuery
		if err := rows.Scan(&t.Query, &t.Count, &t.NoResult); err != nil {
			return nil, err
		}
		out.Top = append(out.Top, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows2, err := s.Pool.Query(ctx, `
		select principal_id, query, ts from query_logs
		where cardinality(result_doc_ids)=0
		order by ts desc limit 20`)
	if err != nil {
		return nil, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var n NoResultSample
		if err := rows2.Scan(&n.PrincipalID, &n.Query, &n.Ts); err != nil {
			return nil, err
		}
		out.NoResults = append(out.NoResults, n)
	}
	return out, rows2.Err()
}

// AuditEvent is one audit_events row for export.
type AuditEvent struct {
	Ts           time.Time `json:"ts"`
	ActorUserID  string    `json:"actor_user_id"`
	ActorAgent   string    `json:"actor_agent"`
	Action       string    `json:"action"`
	ResourceType string    `json:"resource_type"`
	ResourceID   string    `json:"resource_id"`
	Before       string    `json:"before"`
	After        string    `json:"after"`
	RequestID    string    `json:"request_id"`
	Reason       string    `json:"reason"`
}

// ListAuditEvents returns audit rows at/after since, oldest first, for the
// admin CSV export. ponytail: a hard cap keeps the export a debug tool, not
// a bulk dump — paginate by ts if this ever needs to go further back.
func (s *Store) ListAuditEvents(ctx context.Context, since time.Time, limit int) ([]AuditEvent, error) {
	if limit <= 0 || limit > 50000 {
		limit = 10000
	}
	rows, err := s.Pool.Query(ctx, `
		select ts, coalesce(actor_user_id,''), coalesce(actor_agent,''), action,
		       resource_type, resource_id,
		       coalesce(before::text,''), coalesce(after::text,''),
		       coalesce(request_id,''), coalesce(reason,'')
		from audit_events where ts >= $1
		order by ts limit $2`, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AuditEvent, 0)
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.Ts, &e.ActorUserID, &e.ActorAgent, &e.Action,
			&e.ResourceType, &e.ResourceID, &e.Before, &e.After, &e.RequestID, &e.Reason); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
