-- bacen_app phase 4: accounts, sessions, alerts, notifications and the e-mail
-- outbox (docs/specs/bacen_app_alertas.md §4).

CREATE TABLE app_accounts (
    account_id    INTEGER PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE,          -- lower case
    name          TEXT NOT NULL,
    company_raiz  TEXT NOT NULL,
    password_hash TEXT,                          -- bcrypt; NULL until the invite is used
    active        INTEGER NOT NULL DEFAULT 1,
    created_at    TEXT NOT NULL,
    last_login_at TEXT,
    failed_logins INTEGER NOT NULL DEFAULT 0,
    locked_until  TEXT
);

CREATE TABLE app_account_tokens (
    token_hash TEXT PRIMARY KEY,                 -- SHA-256 of the raw token
    account_id INTEGER NOT NULL REFERENCES app_accounts (account_id),
    kind       TEXT NOT NULL CHECK (kind IN ('convite', 'redefinicao')),
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    used_at    TEXT
);

CREATE TABLE app_sessions (
    token_hash   TEXT PRIMARY KEY,
    account_id   INTEGER NOT NULL REFERENCES app_accounts (account_id),
    csrf         TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    expires_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL
);
CREATE INDEX app_sessions_account ON app_sessions (account_id);

CREATE TABLE app_alerts (
    alert_id    INTEGER PRIMARY KEY,
    account_id  INTEGER NOT NULL REFERENCES app_accounts (account_id),
    name        TEXT NOT NULL,
    rules_json  TEXT NOT NULL,
    frequency   TEXT NOT NULL CHECK (frequency IN ('imediato', 'diario', 'semanal')),
    email       INTEGER NOT NULL DEFAULT 0,
    active      INTEGER NOT NULL DEFAULT 1,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    last_run_at TEXT,
    deleted_at  TEXT
);
CREATE INDEX app_alerts_account ON app_alerts (account_id);

CREATE TABLE app_alert_hits (
    hit_id     INTEGER PRIMARY KEY,
    alert_id   INTEGER NOT NULL REFERENCES app_alerts (alert_id),
    item_key   TEXT NOT NULL,
    kind       TEXT NOT NULL,
    item_date  TEXT NOT NULL,
    label      TEXT NOT NULL,
    title      TEXT NOT NULL DEFAULT '',
    link       TEXT NOT NULL DEFAULT '',
    reasons    TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    read_at    TEXT,
    emailed_at TEXT,
    UNIQUE (alert_id, item_key)
);
CREATE INDEX app_alert_hits_unread ON app_alert_hits (alert_id, read_at);

CREATE TABLE app_email_outbox (
    email_id   INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES app_accounts (account_id),
    to_addr    TEXT NOT NULL,
    subject    TEXT NOT NULL,
    body       TEXT NOT NULL,
    kind       TEXT NOT NULL,                    -- imediato | diario | semanal
    status     TEXT NOT NULL CHECK (status IN ('pendente', 'enviado', 'falhou', 'desativado')),
    attempts   INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    next_try_at TEXT,
    sent_at    TEXT,
    error      TEXT
);
CREATE INDEX app_email_outbox_status ON app_email_outbox (status, next_try_at);
CREATE INDEX app_email_outbox_digest ON app_email_outbox (account_id, kind, created_at);
