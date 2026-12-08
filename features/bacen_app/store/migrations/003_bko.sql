-- /bko access (docs/specs/bko_acesso.md §4): the back-office permission on
-- accounts and the audit log of back-office actions.

ALTER TABLE app_accounts ADD COLUMN bko INTEGER NOT NULL DEFAULT 0;

CREATE TABLE app_bko_audit (
    audit_id   INTEGER PRIMARY KEY,
    account_id INTEGER NOT NULL REFERENCES app_accounts (account_id),
    action     TEXT NOT NULL,                -- route pattern, e.g. "POST /bko/contas/criar"
    object     TEXT NOT NULL DEFAULT '',     -- account id, feed slug…; never e-mails or secrets
    created_at TEXT NOT NULL
);
CREATE INDEX app_bko_audit_created ON app_bko_audit (created_at);
