package store

import (
	"context"
	"time"
)

// SeedDefaults implements output.SettingsRepo: inserts missing keys only, so
// edited values survive restarts and new keys appear on upgrade.
func (s *Store) SeedDefaults(ctx context.Context, kv map[string]string, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for k, v := range kv {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO settings(key, value, updated_at) VALUES (?,?,?)`, k, v, ts(now)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// All implements output.SettingsRepo.
func (s *Store) All(ctx context.Context) (map[string]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}
