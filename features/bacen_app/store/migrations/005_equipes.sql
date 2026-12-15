-- Teams (docs/specs/bacen_app_equipes.md §4, PR 1): teams, members, the team
-- audit log, and read/e-mail state per account (E-D5). Team alerts, team feeds
-- and tags come in migrations 006–008.

CREATE TABLE app_teams (
    team_id        INTEGER PRIMARY KEY,
    name           TEXT NOT NULL,
    active         INTEGER NOT NULL DEFAULT 1,
    created_at     TEXT NOT NULL,
    deactivated_at TEXT,
    active_since   TEXT NOT NULL                 -- creation or last reactivation (E-D14)
);
CREATE UNIQUE INDEX app_teams_name ON app_teams (name COLLATE NOCASE);

-- The primary key on account_id is the "one team per account" rule (E-D1).
CREATE TABLE app_team_members (
    account_id INTEGER PRIMARY KEY REFERENCES app_accounts (account_id),
    team_id    INTEGER NOT NULL REFERENCES app_teams (team_id),
    role       TEXT NOT NULL CHECK (role IN ('admin', 'membro')),
    added_at   TEXT NOT NULL
);
CREATE INDEX app_team_members_team ON app_team_members (team_id);

-- Actions taken in /app/equipe; ids only, never e-mails or names.
CREATE TABLE app_team_audit (
    audit_id   INTEGER PRIMARY KEY,
    team_id    INTEGER NOT NULL REFERENCES app_teams (team_id),
    account_id INTEGER NOT NULL REFERENCES app_accounts (account_id),
    action     TEXT NOT NULL,
    object     TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX app_team_audit_team ON app_team_audit (team_id, audit_id);

-- Read and e-mail state of a notification for one account. No row, or an
-- empty read_at, means unread.
CREATE TABLE app_alert_deliveries (
    hit_id     INTEGER NOT NULL REFERENCES app_alert_hits (hit_id),
    account_id INTEGER NOT NULL REFERENCES app_accounts (account_id),
    read_at    TEXT,
    emailed_at TEXT,
    PRIMARY KEY (hit_id, account_id)
) WITHOUT ROWID;

INSERT INTO app_alert_deliveries (hit_id, account_id, read_at, emailed_at)
SELECT h.hit_id, al.account_id, h.read_at, h.emailed_at
FROM app_alert_hits h JOIN app_alerts al ON al.alert_id = h.alert_id
WHERE h.read_at IS NOT NULL OR h.emailed_at IS NOT NULL;

DROP INDEX app_alert_hits_unread;
ALTER TABLE app_alert_hits DROP COLUMN read_at;
ALTER TABLE app_alert_hits DROP COLUMN emailed_at;
CREATE INDEX app_alert_hits_alert_created ON app_alert_hits (alert_id, created_at);
