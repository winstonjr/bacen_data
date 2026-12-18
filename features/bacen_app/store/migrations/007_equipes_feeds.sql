-- Team feeds (docs/specs/bacen_app_equipes.md §3.4, §4, PR 3). A custom feed
-- belongs to the back office (team_id null) or to a team; slugs and versions
-- are unique per owner, so a team may reuse a global slug or another team's.
-- created_by is the account that saved the version (null from /bko): the
-- creator of the current version may hide a team feed (E-D3).
--
-- The table-level UNIQUE (slug, version) can't be altered in SQLite, so both
-- tables are rebuilt. The rules table is the child: it moves first, then the
-- old feeds table is dropped with no rows referencing it.

CREATE TABLE app_custom_feeds_new (
    feed_id        INTEGER PRIMARY KEY,
    team_id        INTEGER REFERENCES app_teams (team_id),
    slug           TEXT NOT NULL,
    version        INTEGER NOT NULL,
    name           TEXT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    position       INTEGER NOT NULL DEFAULT 0,
    status         TEXT NOT NULL CHECK (status IN ('rascunho', 'publicado', 'oculto')),
    version_status TEXT NOT NULL DEFAULT 'current' CHECK (version_status IN ('current', 'deprecated')),
    created_at     TEXT NOT NULL,
    deprecated_at  TEXT,
    created_by     INTEGER REFERENCES app_accounts (account_id)
);
INSERT INTO app_custom_feeds_new (feed_id, team_id, slug, version, name, description, position, status, version_status,
                                  created_at, deprecated_at, created_by)
SELECT feed_id, NULL, slug, version, name, description, position, status, version_status, created_at, deprecated_at, NULL
FROM app_custom_feeds;

CREATE TABLE app_custom_feed_rules_new (
    feed_id INTEGER NOT NULL REFERENCES app_custom_feeds_new (feed_id),
    grupo   TEXT NOT NULL,
    valor   TEXT NOT NULL,
    opcao   TEXT NOT NULL DEFAULT ''
);
INSERT INTO app_custom_feed_rules_new (rowid, feed_id, grupo, valor, opcao)
SELECT rowid, feed_id, grupo, valor, opcao FROM app_custom_feed_rules;

DROP TABLE app_custom_feed_rules;
DROP TABLE app_custom_feeds;
ALTER TABLE app_custom_feeds_new RENAME TO app_custom_feeds;
ALTER TABLE app_custom_feed_rules_new RENAME TO app_custom_feed_rules;

CREATE UNIQUE INDEX app_custom_feeds_version ON app_custom_feeds (COALESCE(team_id, 0), slug, version);
CREATE UNIQUE INDEX app_custom_feeds_current ON app_custom_feeds (COALESCE(team_id, 0), slug) WHERE version_status = 'current';
CREATE INDEX app_custom_feed_rules_feed ON app_custom_feed_rules (feed_id);
