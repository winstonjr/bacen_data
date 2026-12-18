-- Team alerts (docs/specs/bacen_app_equipes.md §3.3, §4, PR 2). A team alert
-- has team_id set; account_id stays its creator and the email column is not
-- used: each member opts in to e-mail in app_alert_email_optin (E-D4).

ALTER TABLE app_alerts ADD COLUMN team_id INTEGER REFERENCES app_teams (team_id);
CREATE INDEX app_alerts_team ON app_alerts (team_id) WHERE team_id IS NOT NULL;

CREATE TABLE app_alert_email_optin (
    alert_id   INTEGER NOT NULL REFERENCES app_alerts (alert_id),
    account_id INTEGER NOT NULL REFERENCES app_accounts (account_id),
    PRIMARY KEY (alert_id, account_id)
) WITHOUT ROWID;
CREATE INDEX app_alert_email_optin_account ON app_alert_email_optin (account_id);
