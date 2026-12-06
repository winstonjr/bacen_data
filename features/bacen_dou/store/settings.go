package store

import (
	"context"
	"time"
)

// SeedSettings implements output.SettingsRepo: missing keys only.
func (s *Store) SeedSettings(ctx context.Context, kv map[string]string, now time.Time) (int, error) {
	n := 0
	for k, v := range kv {
		res, err := s.w.ExecContext(ctx, `INSERT OR IGNORE INTO dou_settings(key, value, updated_at) VALUES (?,?,?)`, k, v, ts(now))
		if err != nil {
			return n, err
		}
		if c, _ := res.RowsAffected(); c > 0 {
			n++
		}
	}
	return n, nil
}

// LoadSettings implements output.SettingsRepo.
func (s *Store) LoadSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT key, value FROM dou_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	kv := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		kv[k] = v
	}
	return kv, rows.Err()
}
