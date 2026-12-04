-- bacen_fulltext control tables (spec §5.1). Per-source document and file
-- tables are created by the store from ft_sources (spec §5.2).

CREATE TABLE ft_sources(
  feed_slug  TEXT PRIMARY KEY,
  feed_table TEXT NOT NULL,
  doc_table  TEXT NOT NULL UNIQUE,
  file_table TEXT NOT NULL UNIQUE,
  tier_rule  TEXT NOT NULL,
  refresh    INTEGER NOT NULL DEFAULT 0,
  active     INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE ft_settings(
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE ft_state(
  feed_slug           TEXT NOT NULL,
  item_key            TEXT NOT NULL,
  status              TEXT NOT NULL CHECK (status IN ('done','pdf_only','changed','not_found','id_mismatch','error')),
  source_content_hash TEXT NOT NULL,
  endpoint            TEXT,
  tipo                TEXT,
  numero              TEXT,
  attempts            INTEGER NOT NULL DEFAULT 0,
  last_fetched_at     TEXT,
  next_attempt_at     TEXT,
  last_error          TEXT,
  last_http_status    INTEGER,
  PRIMARY KEY (feed_slug, item_key)
);
CREATE INDEX ix_ft_state_status ON ft_state(feed_slug, status, next_attempt_at);

CREATE TABLE ft_runs(
  id                TEXT PRIMARY KEY,
  kind              TEXT NOT NULL CHECK (kind IN ('batch','change_check','refresh')),
  started_at        TEXT NOT NULL,
  finished_at       TEXT,
  status            TEXT NOT NULL CHECK (status IN ('running','ok','partial','error')),
  docs_seen         INTEGER,
  docs_inserted     INTEGER,
  versions_inserted INTEGER,
  files_inserted    INTEGER,
  summary           TEXT
);
CREATE INDEX ix_ft_runs_started ON ft_runs(started_at DESC);

CREATE TABLE ft_change_state(
  feed_slug          TEXT PRIMARY KEY,
  head_keys          TEXT NOT NULL,
  last_checked_at    TEXT NOT NULL,
  last_changed_count INTEGER
);
