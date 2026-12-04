package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"bacen/features/bacen_rss/domain"
)

// EnsureState implements output.StateRepo.
func (s *Store) EnsureState(ctx context.Context, slug string) error {
	_, err := s.w.ExecContext(ctx,
		`INSERT OR IGNORE INTO feed_state(slug, backfill_status) VALUES (?, 'pending')`, slug)
	return err
}

// Get implements output.StateRepo.
func (s *Store) Get(ctx context.Context, slug string) (domain.FeedState, error) {
	st, err := scanState(s.r.QueryRowContext(ctx, stateSelect+` WHERE slug = ?`, slug))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.FeedState{}, fmt.Errorf("feed_state %s: not found", slug)
	}
	return st, err
}

const stateSelect = `SELECT slug, backfill_status, backfill_cursor, backfill_started_at, backfill_finished_at,
	last_polled_at, last_success_at, last_error FROM feed_state`

type scanner interface{ Scan(...any) error }

func scanState(row scanner) (domain.FeedState, error) {
	var (
		st                                         domain.FeedState
		status                                     string
		cursor, started, finished, polled, success sql.NullString
		lastErr                                    sql.NullString
	)
	if err := row.Scan(&st.Slug, &status, &cursor, &started, &finished, &polled, &success, &lastErr); err != nil {
		return st, err
	}
	st.Status = domain.BackfillStatus(status)
	st.Cursor = cursor.String
	st.StartedAt, st.FinishedAt = parseTS(started), parseTS(finished)
	st.LastPolledAt, st.LastSuccessAt = parseTS(polled), parseTS(success)
	st.LastError = lastErr.String
	return st, nil
}

// SaveBackfill implements output.StateRepo.
func (s *Store) SaveBackfill(ctx context.Context, st domain.FeedState) error {
	_, err := s.w.ExecContext(ctx, `UPDATE feed_state SET backfill_status = ?, backfill_cursor = ?,
		backfill_started_at = ?, backfill_finished_at = ?, last_error = ? WHERE slug = ?`,
		string(st.Status), nullStr(st.Cursor), ts(st.StartedAt), ts(st.FinishedAt), nullStr(st.LastError), st.Slug)
	return err
}

// MarkPolled implements output.StateRepo. An empty pollErr marks success and
// clears last_error.
func (s *Store) MarkPolled(ctx context.Context, slug string, at time.Time, pollErr string) error {
	if pollErr == "" {
		_, err := s.w.ExecContext(ctx, `UPDATE feed_state SET last_polled_at = ?, last_success_at = ?, last_error = NULL
			WHERE slug = ?`, ts(at), ts(at), slug)
		return err
	}
	_, err := s.w.ExecContext(ctx, `UPDATE feed_state SET last_polled_at = ?, last_error = ? WHERE slug = ?`,
		ts(at), pollErr, slug)
	return err
}
