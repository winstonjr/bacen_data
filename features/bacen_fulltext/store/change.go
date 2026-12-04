package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Head implements output.ChangeStateRepo (S22b).
func (s *Store) Head(ctx context.Context, feedSlug string) ([]string, time.Time, bool, error) {
	var raw string
	var last sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT head_keys, last_checked_at FROM ft_change_state WHERE feed_slug = ?`,
		feedSlug).Scan(&raw, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, err
	}
	var head []string
	if err := json.Unmarshal([]byte(raw), &head); err != nil {
		return nil, time.Time{}, false, err
	}
	return head, parseTS(last), true, nil
}

// PutHead implements output.ChangeStateRepo.
func (s *Store) PutHead(ctx context.Context, feedSlug string, head []string, changed int, now time.Time) error {
	if head == nil {
		head = []string{}
	}
	b, err := json.Marshal(head)
	if err != nil {
		return err
	}
	_, err = s.w.ExecContext(ctx, `INSERT INTO ft_change_state(feed_slug, head_keys, last_checked_at, last_changed_count)
		VALUES (?,?,?,?) ON CONFLICT(feed_slug) DO UPDATE SET head_keys = excluded.head_keys,
		last_checked_at = excluded.last_checked_at, last_changed_count = excluded.last_changed_count`,
		feedSlug, string(b), ts(now), changed)
	return err
}

// MarkChanged implements output.ChangeStateRepo (S21, S22c). Only keys that
// already have an ft_state row are flagged; the others are returned as
// ignored (new documents are picked up by the queue anyway).
func (s *Store) MarkChanged(ctx context.Context, feedSlug string, keys []string, now time.Time) ([]string, []string, error) {
	if len(keys) == 0 {
		return nil, nil, nil
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var marked, ignored []string
	for _, k := range keys {
		r, err := tx.ExecContext(ctx, `UPDATE ft_state SET status = 'changed', next_attempt_at = ?, attempts = 0
			WHERE feed_slug = ? AND item_key = ?`, ts(now), feedSlug, k)
		if err != nil {
			return nil, nil, err
		}
		if n, _ := r.RowsAffected(); n > 0 {
			marked = append(marked, k)
		} else {
			ignored = append(ignored, k)
		}
	}
	return marked, ignored, tx.Commit()
}
