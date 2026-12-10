-- Accounts have no company (docs/specs/bacen_app_alertas.md §12, L-D6).
-- Alerts keep their institutions in rules_json, so nothing else changes.

ALTER TABLE app_accounts DROP COLUMN company_raiz;
