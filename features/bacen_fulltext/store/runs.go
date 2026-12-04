package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

// StartRun implements output.RunLog.
func (s *Store) StartRun(ctx context.Context, kind string, now time.Time) (string, error) {
	id := uuid.NewString()
	_, err := s.w.ExecContext(ctx, `INSERT INTO ft_runs(id, kind, started_at, status) VALUES (?,?,?,?)`,
		id, kind, ts(now), domain.RunRunning)
	return id, err
}

// FinishRun implements output.RunLog (S27).
func (s *Store) FinishRun(ctx context.Context, r output.RunResult) error {
	res, err := s.w.ExecContext(ctx, `UPDATE ft_runs SET finished_at = ?, status = ?, docs_seen = ?, docs_inserted = ?,
		versions_inserted = ?, files_inserted = ?, summary = ? WHERE id = ?`,
		ts(r.Finished), r.Status, r.Summary.Seen(), r.DocsInserted, r.VersionsInserted, r.FilesInserted,
		r.Summary.JSON(), r.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("finish run: unknown run %s", r.ID)
	}
	return nil
}

// Progress implements output.ProgressReader (S28).
func (s *Store) Progress(ctx context.Context, src domain.Source, p output.QueueParams) (output.SourceProgress, error) {
	feed, _, _, err := tables(src)
	if err != nil {
		return output.SourceProgress{}, err
	}
	pr := output.SourceProgress{FeedSlug: src.FeedSlug, ByStatus: map[domain.Status]int{}}
	if err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+feed+` WHERE version_status = 'current'`).Scan(&pr.Total); err != nil {
		return pr, err
	}
	rows, err := s.r.QueryContext(ctx, `SELECT status, COUNT(*) FROM ft_state WHERE feed_slug = ? GROUP BY status`, src.FeedSlug)
	if err != nil {
		return pr, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return pr, err
		}
		pr.ByStatus[domain.Status(st)] = n
	}
	if err := rows.Err(); err != nil {
		return pr, err
	}
	pr.Pending, err = s.PendingCount(ctx, src, p)
	return pr, err
}

// LatestRuns implements output.ProgressReader.
func (s *Store) LatestRuns(ctx context.Context, n int) ([]output.RunView, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, kind, status, started_at, finished_at, COALESCE(docs_seen, 0),
		COALESCE(docs_inserted, 0), COALESCE(versions_inserted, 0), COALESCE(files_inserted, 0), COALESCE(summary, '')
		FROM ft_runs ORDER BY started_at DESC LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.RunView
	for rows.Next() {
		var v output.RunView
		var started, finished sql.NullString
		if err := rows.Scan(&v.ID, &v.Kind, &v.Status, &started, &finished, &v.DocsSeen, &v.DocsInserted,
			&v.VersionsInserted, &v.FilesInserted, &v.Summary); err != nil {
			return nil, err
		}
		v.Started, v.Finished = parseTS(started), parseTS(finished)
		out = append(out, v)
	}
	return out, rows.Err()
}
