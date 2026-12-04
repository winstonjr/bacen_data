CREATE TABLE settings(
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE feeds(
  slug              TEXT PRIMARY KEY,
  name              TEXT NOT NULL,
  category          TEXT NOT NULL,
  kind              TEXT NOT NULL CHECK (kind IN ('publication','snapshot')),
  key_rule          TEXT NOT NULL DEFAULT 'numeric_suffix',
  feed_url          TEXT NOT NULL,
  table_name        TEXT NOT NULL UNIQUE,
  history_strategy  TEXT NOT NULL DEFAULT 'none',
  poll_interval_sec INTEGER CHECK (poll_interval_sec IS NULL OR poll_interval_sec > 0),
  active            INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1)),
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);

CREATE TABLE feed_state(
  slug                 TEXT PRIMARY KEY REFERENCES feeds(slug),
  backfill_status      TEXT NOT NULL CHECK (backfill_status IN ('pending','in_progress','done','unavailable','failed')),
  backfill_cursor      TEXT,
  backfill_started_at  TEXT,
  backfill_finished_at TEXT,
  last_polled_at       TEXT,
  last_success_at      TEXT,
  last_error           TEXT
);

CREATE TABLE sync_runs(
  id                TEXT PRIMARY KEY,
  slug              TEXT,
  kind              TEXT NOT NULL CHECK (kind IN ('poll','backfill','reconcile','discovery','registry')),
  started_at        TEXT NOT NULL,
  finished_at       TEXT,
  status            TEXT NOT NULL CHECK (status IN ('running','ok','partial','error')),
  http_status       INTEGER,
  items_seen        INTEGER,
  items_inserted    INTEGER,
  versions_inserted INTEGER,
  summary           TEXT,
  warning           TEXT,
  error             TEXT,
  raw_error_body    BLOB
);
CREATE INDEX ix_sync_runs_slug_started ON sync_runs(slug, started_at DESC);
