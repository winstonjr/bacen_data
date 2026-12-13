package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"bacen/features/bacen_rss/domain"
)

// ListStatus implements output.StatusReader (S32).
func (s *Store) ListStatus(ctx context.Context) ([]domain.FeedStatus, error) {
	feeds, _, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.FeedStatus, 0, len(feeds))
	for _, f := range feeds {
		fs, err := s.statusFor(ctx, f)
		if err != nil {
			return nil, err
		}
		out = append(out, fs)
	}
	return out, nil
}

// LatestSummary implements output.StatusReader.
func (s *Store) LatestSummary(ctx context.Context, slug string) (domain.FeedStatus, error) {
	feeds, _, err := s.List(ctx)
	if err != nil {
		return domain.FeedStatus{}, err
	}
	for _, f := range feeds {
		if f.Slug == slug {
			return s.statusFor(ctx, f)
		}
	}
	return domain.FeedStatus{}, fmt.Errorf("feed %s: not found", slug)
}

func (s *Store) statusFor(ctx context.Context, f domain.Feed) (domain.FeedStatus, error) {
	fs := domain.FeedStatus{Feed: f}

	st, err := scanState(s.r.QueryRowContext(ctx, stateSelect+` WHERE slug = ?`, f.Slug))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		fs.State = domain.FeedState{Slug: f.Slug, Status: domain.BackfillPending}
	case err != nil:
		return fs, err
	default:
		fs.State = st
	}

	if n, err := s.CountCurrent(ctx, f); err == nil {
		fs.CurrentRows = n
	} // table may not exist yet: leave 0

	var (
		started, kind, status sql.NullString
		summary               sql.NullString
	)
	err = s.r.QueryRowContext(ctx, `SELECT started_at, kind, status, summary FROM sync_runs
		WHERE slug = ? AND kind IN ('poll','backfill','reconcile') AND status != 'running'
		ORDER BY started_at DESC LIMIT 1`, f.Slug).Scan(&started, &kind, &status, &summary)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fs, err
	}
	fs.LatestRunAt = parseTS(started)
	fs.LatestRunKind = domain.RunKind(kind.String)
	fs.LatestStatus = domain.RunStatus(status.String)
	fs.LatestSummary = summary.String

	var lastNew sql.NullString
	if err := s.r.QueryRowContext(ctx, `SELECT MAX(COALESCE(finished_at, started_at)) FROM sync_runs
		WHERE slug = ? AND (items_inserted > 0 OR versions_inserted > 0)`, f.Slug).Scan(&lastNew); err != nil {
		return fs, err
	}
	fs.LastNewAt = parseTS(lastNew)
	return fs, nil
}
