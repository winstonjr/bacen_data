package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"bacen/features/bacen_fulltext/domain"
)

// SeedSourcesIfEmpty implements output.SourceRepo (S01).
func (s *Store) SeedSourcesIfEmpty(ctx context.Context, sources []domain.Source) (bool, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ft_sources`).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	for _, src := range sources {
		if err := src.Validate(); err != nil {
			return false, fmt.Errorf("seed %s: %w", src.FeedSlug, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO ft_sources(feed_slug, feed_table, doc_table, file_table,
			tier_rule, refresh, active) VALUES (?,?,?,?,?,?,?)`,
			src.FeedSlug, src.FeedTable, src.DocTable, src.FileTable, src.TierRule,
			boolInt(src.Refresh), boolInt(src.Active)); err != nil {
			return false, fmt.Errorf("seed %s: %w", src.FeedSlug, err)
		}
	}
	return true, tx.Commit()
}

// ListSources implements output.SourceRepo. Inactive rows are skipped;
// invalid rows are returned in the map and skipped.
func (s *Store) ListSources(ctx context.Context) ([]domain.Source, map[string]error, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT feed_slug, feed_table, doc_table, file_table, tier_rule, refresh, active
		FROM ft_sources ORDER BY feed_slug`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var out []domain.Source
	invalid := map[string]error{}
	for rows.Next() {
		var src domain.Source
		var refresh, active int
		if err := rows.Scan(&src.FeedSlug, &src.FeedTable, &src.DocTable, &src.FileTable, &src.TierRule, &refresh, &active); err != nil {
			return nil, nil, err
		}
		src.Refresh, src.Active = refresh == 1, active == 1
		if !src.Active {
			continue
		}
		if err := src.Validate(); err != nil {
			invalid[src.FeedSlug] = err
			continue
		}
		out = append(out, src)
	}
	return out, invalid, rows.Err()
}

// EnsureTables implements output.SourceRepo (spec §5.2).
func (s *Store) EnsureTables(ctx context.Context, src domain.Source) error {
	_, doc, file, err := tables(src)
	if err != nil {
		return err
	}
	ddl := fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS %[1]s(
  item_key         TEXT NOT NULL,
  content_hash     TEXT NOT NULL,
  ft_run_id        TEXT NOT NULL REFERENCES ft_runs(id),
  endpoint         TEXT NOT NULL,
  tipo             TEXT NOT NULL,
  numero           TEXT NOT NULL,
  versao_normativo REAL,
  revogado         INTEGER,
  cancelado        INTEGER,
  has_text         INTEGER NOT NULL,
  raw              TEXT NOT NULL,
  fetched_at       TEXT NOT NULL,
  version_status   TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current','deprecated')),
  deprecated_at    TEXT,
  superseded_by    TEXT,
  PRIMARY KEY (item_key, content_hash)
);
CREATE UNIQUE INDEX IF NOT EXISTS "ux_%[3]s_current" ON %[1]s(item_key) WHERE version_status = 'current';
CREATE TABLE IF NOT EXISTS %[2]s(
  item_key       TEXT NOT NULL,
  file_name      TEXT NOT NULL,
  content_hash   TEXT NOT NULL,
  doc_version    INTEGER,
  variant        TEXT,
  url            TEXT NOT NULL,
  bytes          BLOB NOT NULL,
  size           INTEGER NOT NULL,
  ft_run_id      TEXT NOT NULL REFERENCES ft_runs(id),
  fetched_at     TEXT NOT NULL,
  version_status TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current','deprecated')),
  deprecated_at  TEXT,
  superseded_by  TEXT,
  PRIMARY KEY (item_key, file_name, content_hash)
);
CREATE UNIQUE INDEX IF NOT EXISTS "ux_%[4]s_current" ON %[2]s(item_key) WHERE version_status = 'current';
`, doc, file, src.DocTable, src.FileTable)
	_, err = s.w.ExecContext(ctx, ddl)
	return err
}

// feedContract is the bacen_rss column set this feature reads (spec §5).
var feedContract = []string{"item_key", "content_hash", "raw_format", "raw", "link", "published_at", "version_status"}

// CheckFeedContract implements output.SourceRepo.
func (s *Store) CheckFeedContract(ctx context.Context, src domain.Source) error {
	if err := src.Validate(); err != nil {
		return err
	}
	rows, err := s.r.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, src.FeedTable)
	if err != nil {
		return err
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		have[n] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(have) == 0 {
		return fmt.Errorf("feed table %s does not exist", src.FeedTable)
	}
	var missing []string
	for _, c := range feedContract {
		if !have[c] {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("feed table %s is missing columns %s", src.FeedTable, strings.Join(missing, ", "))
	}
	return nil
}

// SeedSettingsIfEmpty implements output.SettingsRepo.
func (s *Store) SeedSettingsIfEmpty(ctx context.Context, kv map[string]string, now time.Time) (bool, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ft_settings`).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	for k, v := range kv {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ft_settings(key, value, updated_at) VALUES (?,?,?)`, k, v, ts(now)); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

// LoadSettings implements output.SettingsRepo.
func (s *Store) LoadSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT key, value FROM ft_settings`)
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
