package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"bacen/features/bacen_rss/domain"
)

// SeedIfEmpty implements output.RegistryRepo (S01, S02).
func (s *Store) SeedIfEmpty(ctx context.Context, feeds []domain.Feed, now time.Time) (bool, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM feeds`).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	for _, f := range feeds {
		if err := f.Validate(); err != nil {
			return false, fmt.Errorf("seed %s: %w", f.Slug, err)
		}
		var poll any
		if f.PollInterval > 0 {
			poll = int(f.PollInterval / time.Second)
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO feeds(slug, name, category, kind, key_rule, feed_url, table_name,
			history_strategy, poll_interval_sec, active, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			f.Slug, f.Name, f.Category, string(f.Kind), string(f.KeyRule), f.URL, f.TableName,
			string(f.HistoryStrategy), poll, boolInt(f.Active), ts(now), ts(now))
		if err != nil {
			return false, fmt.Errorf("seed %s: %w", f.Slug, err)
		}
	}
	return true, tx.Commit()
}

// List implements output.RegistryRepo.
func (s *Store) List(ctx context.Context) ([]domain.Feed, map[string]error, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT slug, name, category, kind, key_rule, feed_url, table_name,
		history_strategy, poll_interval_sec, active FROM feeds ORDER BY category, slug`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var feeds []domain.Feed
	invalid := map[string]error{}
	for rows.Next() {
		var (
			f      domain.Feed
			kind   string
			rule   string
			hist   string
			poll   sql.NullInt64
			active int
		)
		if err := rows.Scan(&f.Slug, &f.Name, &f.Category, &kind, &rule, &f.URL, &f.TableName, &hist, &poll, &active); err != nil {
			return nil, nil, err
		}
		f.Kind, f.KeyRule, f.HistoryStrategy = domain.FeedKind(kind), domain.KeyRule(rule), domain.HistoryStrategy(hist)
		if poll.Valid {
			f.PollInterval = time.Duration(poll.Int64) * time.Second
		}
		f.Active = active == 1
		if err := f.Validate(); err != nil {
			invalid[f.Slug] = err
			continue
		}
		feeds = append(feeds, f)
	}
	return feeds, invalid, rows.Err()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
