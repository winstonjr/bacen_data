package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// StartRun implements output.RunLog.
func (s *Store) StartRun(ctx context.Context, kind string, now time.Time) (string, error) {
	id := uuid.NewString()
	_, err := s.w.ExecContext(ctx, `INSERT INTO cad_runs(id, kind, started_at, status) VALUES (?,?,?,?)`,
		id, kind, ts(now), domain.RunRunning)
	return id, err
}

// FinishRun implements output.RunLog.
func (s *Store) FinishRun(ctx context.Context, r output.RunResult) error {
	res, err := s.w.ExecContext(ctx, `UPDATE cad_runs SET finished_at = ?, status = ?, items_seen = ?, items_changed = ?,
		rows_inserted = ?, summary = ? WHERE id = ?`,
		ts(r.Finished), r.Status, r.Summary.Seen(), r.ItemsChanged, r.RowsInserted, r.Summary.JSON(), r.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("finish run: unknown run %s", r.ID)
	}
	return nil
}

// CloseStaleRuns implements output.RunLog (K25).
func (s *Store) CloseStaleRuns(ctx context.Context, now time.Time) (int, error) {
	var sum domain.RunSummary
	sum.Warn(domain.WarnInterrupted)
	res, err := s.w.ExecContext(ctx, `UPDATE cad_runs SET finished_at = ?, status = ?, summary = COALESCE(summary, ?)
		WHERE status = ?`, ts(now), domain.RunPartial, sum.JSON(), domain.RunRunning)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// LatestRuns implements output.StatusReader.
func (s *Store) LatestRuns(ctx context.Context, n int) ([]output.RunView, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, kind, status, started_at, finished_at, COALESCE(items_seen, 0),
		COALESCE(items_changed, 0), COALESCE(rows_inserted, 0), COALESCE(summary, '')
		FROM cad_runs ORDER BY started_at DESC LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.RunView
	for rows.Next() {
		var v output.RunView
		var started, finished sql.NullString
		if err := rows.Scan(&v.ID, &v.Kind, &v.Status, &started, &finished, &v.ItemsSeen, &v.ItemsChanged,
			&v.RowsInserted, &v.Summary); err != nil {
			return nil, err
		}
		v.Started, v.Finished = parseTS(started), parseTS(finished)
		out = append(out, v)
	}
	return out, rows.Err()
}

// LastCheckFinished implements output.StatusReader.
func (s *Store) LastCheckFinished(ctx context.Context) (time.Time, error) {
	var t sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT MAX(finished_at) FROM cad_runs WHERE kind = ? AND finished_at IS NOT NULL`,
		domain.RunKindCheck).Scan(&t)
	return parseTS(t), err
}
