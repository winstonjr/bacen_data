package store

import (
	"context"
	"fmt"

	"bacen/features/bacen_rss/domain"
)

// quoted validates a table name and returns it double-quoted for DDL/DML.
// Every dynamic identifier in this package goes through here (S05).
func quoted(table string) (string, error) {
	if err := domain.ValidateTableName(table); err != nil {
		return "", err
	}
	return `"` + table + `"`, nil
}

// EnsureFeedTable implements output.FeedTables (spec §5.2).
func (s *Store) EnsureFeedTable(ctx context.Context, f domain.Feed) error {
	q, err := quoted(f.TableName)
	if err != nil {
		return err
	}
	name := f.TableName
	ddl := fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS %[1]s(
  item_key       TEXT NOT NULL,
  content_hash   TEXT NOT NULL,
  source         TEXT NOT NULL CHECK (source IN ('rss','backfill','reconcile')),
  sync_run_id    TEXT NOT NULL REFERENCES sync_runs(id),
  entry_id       TEXT,
  title          TEXT,
  link           TEXT,
  published_at   TEXT,
  published_raw  TEXT,
  raw_format     TEXT NOT NULL CHECK (raw_format IN ('atom_entry_xml','json')),
  raw            TEXT NOT NULL,
  fetched_at     TEXT NOT NULL,
  version_status TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current','deprecated')),
  deprecated_at  TEXT,
  superseded_by  TEXT,
  PRIMARY KEY (item_key, content_hash)
);
CREATE INDEX IF NOT EXISTS "ix_%[2]s_published" ON %[1]s(published_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS "ux_%[2]s_current" ON %[1]s(item_key) WHERE version_status = 'current';
`, q, name)
	_, err = s.w.ExecContext(ctx, ddl)
	return err
}
