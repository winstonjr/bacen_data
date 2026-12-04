package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"bacen/features/bacen_rss/domain"
)

// Start implements output.RunLog.
func (s *Store) Start(ctx context.Context, slug string, kind domain.RunKind, at time.Time) (string, error) {
	id := uuid.NewString()
	_, err := s.w.ExecContext(ctx, `INSERT INTO sync_runs(id, slug, kind, started_at, status) VALUES (?,?,?,?, 'running')`,
		id, nullStr(slug), string(kind), ts(at))
	return id, err
}

// Finish implements output.RunLog.
func (s *Store) Finish(ctx context.Context, r domain.RunResult) error {
	var httpStatus any
	if r.HTTPStatus != 0 {
		httpStatus = r.HTTPStatus
	}
	var body any
	if len(r.RawErrorBody) > 0 {
		body = r.RawErrorBody
	}
	_, err := s.w.ExecContext(ctx, `UPDATE sync_runs SET finished_at = ?, status = ?, http_status = ?, items_seen = ?,
		items_inserted = ?, versions_inserted = ?, summary = ?, warning = ?, error = ?, raw_error_body = ? WHERE id = ?`,
		ts(r.FinishedAt), string(r.Status), httpStatus, r.ItemsSeen, r.ItemsInserted, r.VersionsInserted,
		r.Summary.JSON(), nullStr(r.Warning), nullStr(r.Error), body, r.ID)
	return err
}
