package store

import (
	"context"
	"time"

	"bacen/features/bacen_cadastro/domain"
)

// SeedMissingSources implements output.SourceRepo (K01). A source added in a
// later release (Crédito do Trabalhador) reaches existing databases this way.
func (s *Store) SeedMissingSources(ctx context.Context, sources []domain.Source) (int, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	n := 0
	for _, src := range sources {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO cad_sources(source, kind, pasta, active) VALUES (?,?,?,?)`,
			src.Name, string(src.Kind), nullStr(src.Pasta), boolInt(src.Active))
		if err != nil {
			return 0, err
		}
		if k, _ := res.RowsAffected(); k > 0 {
			n++
		}
	}
	return n, tx.Commit()
}

// ListSources implements output.SourceRepo.
func (s *Store) ListSources(ctx context.Context) ([]domain.Source, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT source, kind, COALESCE(pasta, ''), active FROM cad_sources ORDER BY source`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Source
	for rows.Next() {
		var src domain.Source
		var kind string
		var active int
		if err := rows.Scan(&src.Name, &kind, &src.Pasta, &active); err != nil {
			return nil, err
		}
		src.Kind, src.Active = domain.Kind(kind), active == 1
		out = append(out, src)
	}
	return out, rows.Err()
}

// SeedSettings implements output.SettingsRepo: missing keys are inserted,
// existing values are never overwritten.
func (s *Store) SeedSettings(ctx context.Context, kv map[string]string, now time.Time) (int, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	n := 0
	for k, v := range kv {
		res, err := tx.ExecContext(ctx, `INSERT INTO cad_settings(key, value, updated_at) VALUES (?,?,?) ON CONFLICT(key) DO NOTHING`,
			k, v, ts(now))
		if err != nil {
			return 0, err
		}
		c, _ := res.RowsAffected()
		n += int(c)
	}
	return n, tx.Commit()
}

// LoadSettings implements output.SettingsRepo.
func (s *Store) LoadSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT key, value FROM cad_settings`)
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
