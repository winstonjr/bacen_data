-- Tags on alerts (docs/specs/bacen_app_equipes.md §3.5, PR 4). tag keeps the
-- spelling as typed; tag_key is its Unicode lower case, computed in Go
-- (domain.TagKey), because COLLATE NOCASE only folds ASCII ("AÇÃO" ≠ "ação").
-- rowid order is the order the tags were given in.

CREATE TABLE app_alert_tags (
    alert_id INTEGER NOT NULL REFERENCES app_alerts (alert_id),
    tag      TEXT NOT NULL,
    tag_key  TEXT NOT NULL
);
CREATE UNIQUE INDEX app_alert_tags_alert ON app_alert_tags (alert_id, tag_key);
CREATE INDEX app_alert_tags_key ON app_alert_tags (tag_key);
