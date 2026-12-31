package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type SummaryScope struct {
	SourceID string `json:"source_id,omitempty"`
	Domain   string `json:"domain,omitempty"`
}

// SummarySearchText is the text used by both the summary vector and the
// document-level summary FTS record. A short title prefix anchors the summary
// and preserves the query terms the old chunk-scoped summary used to provide.
func SummarySearchText(title, summary string) string {
	return strings.TrimSpace(title + "\n" + summary)
}

// SummaryInputHash identifies the title+body snapshot a generated summary was
// based on. A later content/title edit makes the generated summary stale.
func SummaryInputHash(title, contentMarkdown string) string {
	sum := sha256.Sum256([]byte(title + "\n" + contentMarkdown))
	return hex.EncodeToString(sum[:])
}

type SummaryJobError struct {
	DocID    string `json:"doc_id"`
	Title    string `json:"title"`
	Error    string `json:"error"`
	Attempts int    `json:"attempts"`
}

type SummaryJob struct {
	ID            string            `json:"id"`
	CreatedBy     string            `json:"created_by"`
	Status        string            `json:"status"`
	Scope         SummaryScope      `json:"scope"`
	Model         string            `json:"model"`
	PromptVersion string            `json:"prompt_version"`
	Total         int               `json:"total"`
	Queued        int               `json:"queued"`
	Running       int               `json:"running"`
	Succeeded     int               `json:"succeeded"`
	Failed        int               `json:"failed"`
	Skipped       int               `json:"skipped"`
	CreatedAt     time.Time         `json:"created_at"`
	StartedAt     *time.Time        `json:"started_at,omitempty"`
	FinishedAt    *time.Time        `json:"finished_at,omitempty"`
	LastError     string            `json:"last_error,omitempty"`
	Errors        []SummaryJobError `json:"errors,omitempty"`
}

type SummaryJobItem struct {
	JobID    string
	DocID    string
	Attempts int
}

const summaryJobSelect = `
select j.id::text, j.created_by, j.status, j.scope::text, j.model, j.prompt_version,
       coalesce(s.total,0), coalesce(s.queued,0), coalesce(s.running,0),
       coalesce(s.succeeded,0), coalesce(s.failed,0), coalesce(s.skipped,0),
       j.created_at, j.started_at, j.finished_at, j.last_error
from summary_jobs j
left join lateral (
  select count(*)::int as total,
         count(*) filter (where i.status='queued')::int as queued,
         count(*) filter (where i.status='running')::int as running,
         count(*) filter (where i.status='succeeded')::int as succeeded,
         count(*) filter (where i.status='failed')::int as failed,
         count(*) filter (where i.status='skipped')::int as skipped
  from summary_job_items i where i.job_id=j.id
) s on true`

func scanSummaryJob(row pgx.Row) (SummaryJob, error) {
	var j SummaryJob
	var rawScope string
	err := row.Scan(&j.ID, &j.CreatedBy, &j.Status, &rawScope, &j.Model, &j.PromptVersion,
		&j.Total, &j.Queued, &j.Running, &j.Succeeded, &j.Failed, &j.Skipped,
		&j.CreatedAt, &j.StartedAt, &j.FinishedAt, &j.LastError)
	if err != nil {
		return j, err
	}
	if rawScope != "" {
		_ = json.Unmarshal([]byte(rawScope), &j.Scope)
	}
	return j, nil
}

func (s *Store) GetSummaryJob(ctx context.Context, id string) (SummaryJob, error) {
	j, err := scanSummaryJob(s.Pool.QueryRow(ctx, summaryJobSelect+` where j.id=$1::uuid`, id))
	if err != nil {
		return j, err
	}
	j.Errors, err = s.summaryJobErrors(ctx, id)
	return j, err
}

func (s *Store) summaryJobErrors(ctx context.Context, id string) ([]SummaryJobError, error) {
	rows, err := s.Pool.Query(ctx, `
		select i.doc_id::text, d.title, i.error, i.attempts
		from summary_job_items i join documents d on d.id=i.doc_id
		where i.job_id=$1::uuid and i.status='failed'
		order by i.doc_id limit 20`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SummaryJobError
	for rows.Next() {
		var e SummaryJobError
		if err := rows.Scan(&e.DocID, &e.Title, &e.Error, &e.Attempts); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) ListSummaryJobs(ctx context.Context, limit int) ([]SummaryJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.Pool.Query(ctx, summaryJobSelect+` order by j.created_at desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SummaryJob, 0)
	for rows.Next() {
		j, err := scanSummaryJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if out[i].Failed == 0 {
			continue
		}
		errs, err := s.summaryJobErrors(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Errors = errs
	}
	return out, nil
}

// CreateSummaryJob adds a running job and selects only documents whose
// (trimmed) summary is empty. Existing summaries, human edits, and stale LLM
// summaries are never selected by this default path.
func (s *Store) CreateSummaryJob(ctx context.Context, createdBy, model, promptVersion string, scope SummaryScope) (SummaryJob, error) {
	rawScope, err := json.Marshal(scope)
	if err != nil {
		return SummaryJob{}, err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return SummaryJob{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Close orphaned items left by jobs that are no longer running (a
	// cancelled job's running items used to be requeued into the dead job on
	// lease expiry, blocking the document from ever being enqueued again —
	// pilot finding P3). The partial unique index on active items would also
	// reject the re-enqueue below.
	if _, err := tx.Exec(ctx, `
		update summary_job_items i
		set status='skipped', finished_at=now(), lease_until=null,
		    error='superseded: parent job no longer running'
		from summary_jobs j
		where j.id=i.job_id and j.status <> 'running'
		  and i.status in ('queued', 'running')`); err != nil {
		return SummaryJob{}, err
	}

	var id string
	if err := tx.QueryRow(ctx, `
		insert into summary_jobs (created_by, status, scope, model, prompt_version)
		values ($1, 'running', $2::jsonb, $3, $4)
		returning id::text`, createdBy, string(rawScope), model, promptVersion).Scan(&id); err != nil {
		return SummaryJob{}, err
	}
	if _, err := tx.Exec(ctx, `
		insert into summary_job_items (job_id, doc_id)
		select $1::uuid, d.id
		from documents d
		where coalesce(btrim(d.summary), '') = ''
		  and d.status <> 'source_deleted'
		  and ($2::text = '' or d.source_connection_id = nullif($2, '')::uuid)
		  and ($3::text = '' or $3::text = any(d.domain))
		  and not exists (
		    select 1 from summary_job_items i
		    where i.doc_id=d.id and i.status in ('queued', 'running')
		  )
		order by d.id`, id, scope.SourceID, scope.Domain); err != nil {
		return SummaryJob{}, err
	}
	if _, err := tx.Exec(ctx, `
		update summary_jobs j set status='succeeded', finished_at=now()
		where j.id=$1::uuid
		  and not exists (select 1 from summary_job_items i where i.job_id=j.id)`, id); err != nil {
		return SummaryJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SummaryJob{}, err
	}
	return s.GetSummaryJob(ctx, id)
}

// RequeueExpiredSummaryItems recovers items whose worker disappeared. A third
// lease expiry is terminal for that item; the job then becomes partial/failed.
// Items whose parent job is no longer running (e.g. cancelled while claimed)
// are closed as skipped instead of being requeued into the dead job.
func (s *Store) RequeueExpiredSummaryItems(ctx context.Context) error {
	if _, err := s.Pool.Exec(ctx, `
		update summary_job_items i
		set status = case
		      when j.status <> 'running' then 'skipped'
		      when i.attempts >= 3 then 'failed'
		      else 'queued' end,
		    error = case
		      when j.status <> 'running' then 'parent job no longer running'
		      when i.attempts >= 3 then 'lease expired after retries'
		      else 'lease expired; requeued' end,
		    lease_until = null,
		    finished_at = case when j.status <> 'running' or i.attempts >= 3 then now() else null end
		from summary_jobs j
		where j.id = i.job_id
		  and i.status = 'running'
		  and i.lease_until is not null and i.lease_until < now()`); err != nil {
		return err
	}
	return s.refreshSummaryJobStates(ctx)
}

// ClaimNextSummaryItem claims one queued item using SKIP LOCKED so multiple
// worker goroutines/replicas may consume the same PostgreSQL queue safely.
func (s *Store) ClaimNextSummaryItem(ctx context.Context, lease time.Duration) (SummaryJobItem, bool, error) {
	if lease <= 0 {
		lease = 5 * time.Minute
	}
	if err := s.RequeueExpiredSummaryItems(ctx); err != nil {
		return SummaryJobItem{}, false, err
	}
	var it SummaryJobItem
	err := s.Pool.QueryRow(ctx, `
		with candidate as (
			select i.job_id, i.doc_id
			from summary_job_items i
			join summary_jobs j on j.id=i.job_id
			where i.status='queued' and j.status='running'
			  and (i.lease_until is null or i.lease_until <= now())
			order by j.created_at, i.doc_id
			limit 1
			for update skip locked
		)
		update summary_job_items i
		set status='running', attempts=i.attempts+1, claimed_at=now(),
		    lease_until=$1, error=''
		from candidate c
		where i.job_id=c.job_id and i.doc_id=c.doc_id
		returning i.job_id::text, i.doc_id::text, i.attempts`, time.Now().Add(lease)).Scan(&it.JobID, &it.DocID, &it.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return SummaryJobItem{}, false, nil
	}
	return it, err == nil, err
}

func (s *Store) refreshSummaryJobStates(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `
		update summary_jobs j
		set status = case
		    when exists (select 1 from summary_job_items i where i.job_id=j.id and i.status='failed')
		         and exists (select 1 from summary_job_items i where i.job_id=j.id and i.status in ('succeeded','skipped'))
		      then 'partial'
		    when exists (select 1 from summary_job_items i where i.job_id=j.id and i.status='failed')
		      then 'failed'
		    else 'succeeded'
		  end,
		    finished_at = now()
		where j.status='running'
		  and not exists (
		    select 1 from summary_job_items i
		    where i.job_id=j.id and i.status in ('queued','running')
		  )`)
	return err
}

func (s *Store) CompleteSummaryItem(ctx context.Context, jobID, docID string, promptTokens, completionTokens int) error {
	_, err := s.Pool.Exec(ctx, `
		update summary_job_items
		set status='succeeded', finished_at=now(), lease_until=null,
		    prompt_tokens=$3, completion_tokens=$4, error=''
		where job_id=$1::uuid and doc_id=$2::uuid and status='running'`,
		jobID, docID, promptTokens, completionTokens)
	if err != nil {
		return err
	}
	return s.refreshSummaryJobStates(ctx)
}

func (s *Store) SkipSummaryItem(ctx context.Context, jobID, docID, reason string) error {
	_, err := s.Pool.Exec(ctx, `
		update summary_job_items
		set status='skipped', finished_at=now(), lease_until=null, error=$3
		where job_id=$1::uuid and doc_id=$2::uuid and status='running'`, jobID, docID, reason)
	if err != nil {
		return err
	}
	return s.refreshSummaryJobStates(ctx)
}

func (s *Store) FailSummaryItem(ctx context.Context, jobID, docID, message string, retry bool, delay time.Duration) error {
	if retry {
		if delay <= 0 {
			delay = time.Second
		}
		_, err := s.Pool.Exec(ctx, `
			update summary_job_items
			set status='queued', error=$3, lease_until=$4
			where job_id=$1::uuid and doc_id=$2::uuid and status='running'`,
			jobID, docID, message, time.Now().Add(delay))
		if err != nil {
			return err
		}
		return nil
	}
	_, err := s.Pool.Exec(ctx, `
		update summary_job_items
		set status='failed', error=$3, finished_at=now(), lease_until=null
		where job_id=$1::uuid and doc_id=$2::uuid and status='running'`, jobID, docID, message)
	if err != nil {
		return err
	}
	return s.refreshSummaryJobStates(ctx)
}

func (s *Store) CancelSummaryJob(ctx context.Context, id string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update summary_jobs set status='cancelled', finished_at=now()
		where id=$1::uuid and status='running'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if _, err := tx.Exec(ctx, `
		update summary_job_items
		set status='skipped', finished_at=now(), lease_until=null, error='cancelled'
		where job_id=$1::uuid and status='queued'`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RetryFailedSummaryJob moves failed items back to queued. A document already
// queued/running in another job causes a unique conflict, surfaced as
// ErrConflict so the API can tell the caller to wait or cancel that job.
func (s *Store) RetryFailedSummaryJob(ctx context.Context, id string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update summary_jobs set status='running', finished_at=null
		where id=$1::uuid and status in ('partial','failed')`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	_, err = tx.Exec(ctx, `
		update summary_job_items
		set status='queued', attempts=0, error='', claimed_at=null, lease_until=null, finished_at=null
		where job_id=$1::uuid and status='failed'`, id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: a document is already queued in another summary job", ErrConflict)
		}
		return err
	}
	return tx.Commit(ctx)
}

// SaveGeneratedSummary atomically writes an LLM summary and its L0 index row.
// It only writes while the document is still summary-less and its title and
// content hash match the inputs used to generate the summary. The bool is
// false when a concurrent edit or another job already filled the summary.
func (s *Store) SaveGeneratedSummary(ctx context.Context, docID, expectedTitle, expectedContentHash,
	summary, inputHash, model, promptVersion, summarySearchText, embeddingModel string,
	embedding []float32) (bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update documents
		set summary=$2, summary_source='llm', summary_model=$3,
		    summary_generated_at=now(), summary_input_hash=$4,
		    summary_prompt_version=$5, updated_at=now(), lock_version=lock_version+1
		where id=$1::uuid and coalesce(title,'')=$6
		  and coalesce(content_hash,'')=$7
		  and coalesce(btrim(summary),'')=''`,
		docID, summary, model, inputHash, promptVersion, expectedTitle, expectedContentHash)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `delete from document_summary_index where doc_id=$1::uuid`, docID); err != nil {
		return false, err
	}
	if embeddingModel != "" && len(embedding) > 0 {
		if _, err := tx.Exec(ctx, `
			insert into document_summary_index
			  (doc_id, search_text, summary_text, source_hash, embedding, embedding_model, updated_at)
			values ($1::uuid, $2, $3, $4, $5::vector, $6, now())`,
			docID, summarySearchText, summary, inputHash, VectorLiteral(embedding), embeddingModel); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}
