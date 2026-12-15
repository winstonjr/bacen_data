package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/output"
)

const alertCols = `alert_id, account_id, name, rules_json, frequency, email, active, created_at, updated_at,
  COALESCE(last_run_at, '')`

func scanAlert(sc interface{ Scan(...any) error }, extra ...any) (domain.Alert, error) {
	var a domain.Alert
	var rules, created, updated, last string
	dest := append([]any{&a.ID, &a.AccountID, &a.Name, &rules, &a.Frequency, &a.Email, &a.Active, &created, &updated, &last}, extra...)
	if err := sc.Scan(dest...); err != nil {
		return a, err
	}
	if err := json.Unmarshal([]byte(rules), &a.Rules); err != nil {
		return a, err
	}
	a.CreatedAt, a.UpdatedAt, a.LastRunAt = parseTS(created), parseTS(updated), parseTS(last)
	return a, nil
}

// SaveAlert implements output.AlertRepo: inserts when a.ID is 0, else updates
// the owner's alert.
func (s *Store) SaveAlert(ctx context.Context, a domain.Alert, now time.Time) (int64, error) {
	rules, err := json.Marshal(a.Rules)
	if err != nil {
		return 0, err
	}
	if a.ID == 0 {
		res, err := s.w.ExecContext(ctx, `INSERT INTO app_alerts (account_id, name, rules_json, frequency, email, active, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, a.AccountID, a.Name, string(rules), a.Frequency, boolInt(a.Email), boolInt(a.Active), ts(now), ts(now))
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	_, err = s.w.ExecContext(ctx, `UPDATE app_alerts SET name = ?, rules_json = ?, frequency = ?, email = ?, active = ?, updated_at = ?
WHERE alert_id = ? AND account_id = ? AND deleted_at IS NULL`, a.Name, string(rules), a.Frequency, boolInt(a.Email),
		boolInt(a.Active), ts(now), a.ID, a.AccountID)
	return a.ID, err
}

// Alert implements output.AlertRepo (only the owner's).
func (s *Store) Alert(ctx context.Context, accountID, alertID int64) (domain.Alert, bool, error) {
	a, err := scanAlert(s.r.QueryRowContext(ctx, `SELECT `+alertCols+` FROM app_alerts
WHERE alert_id = ? AND account_id = ? AND deleted_at IS NULL`, alertID, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	return a, err == nil, err
}

// Alerts implements output.AlertRepo (with unread counts).
func (s *Store) Alerts(ctx context.Context, accountID int64) ([]domain.Alert, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+alertCols+`,
  (SELECT COUNT(*) FROM app_alert_hits h `+deliveryJoin+` WHERE h.alert_id = al.alert_id AND d.read_at IS NULL)
FROM app_alerts al WHERE account_id = ? AND deleted_at IS NULL ORDER BY name`, accountID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Alert
	for rows.Next() {
		var n int
		a, err := scanAlert(rows, &n)
		if err != nil {
			return nil, err
		}
		a.Unread = n
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAlert implements output.AlertRepo (soft delete; its hits stay for the record).
func (s *Store) DeleteAlert(ctx context.Context, accountID, alertID int64, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_alerts SET deleted_at = ?, active = 0 WHERE alert_id = ? AND account_id = ?`,
		ts(now), alertID, accountID)
	return err
}

// ActiveAlerts implements output.AlertRepo.
func (s *Store) ActiveAlerts(ctx context.Context) ([]domain.Alert, map[int64]domain.Account, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+alertCols+` FROM app_alerts al
WHERE active = 1 AND deleted_at IS NULL
  AND account_id IN (SELECT account_id FROM app_accounts WHERE active = 1) ORDER BY alert_id`)
	if err != nil {
		return nil, nil, err
	}
	var out []domain.Alert
	owners := map[int64]domain.Account{}
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			rows.Close()
			return nil, nil, err
		}
		out = append(out, a)
		owners[a.AccountID] = domain.Account{}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for id := range owners {
		acc, ok, err := s.Account(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			owners[id] = acc
		}
	}
	return out, owners, nil
}

// AddHits implements output.AlertRepo.
func (s *Store) AddHits(ctx context.Context, alertID int64, hits []output.Hit, now time.Time) ([]output.Hit, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var added []output.Hit
	for _, h := range hits {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_alert_hits (alert_id, item_key, kind, item_date, label, title, link, reasons, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, alertID, h.ItemKey, h.Kind, ts(h.ItemDate), h.Label, h.Title, h.Link, h.Reasons, ts(now))
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			id, _ := res.LastInsertId()
			h.ID, h.AlertID, h.CreatedAt = id, alertID, now
			added = append(added, h)
		}
	}
	return added, tx.Commit()
}

// MarkAlertRun implements output.AlertRepo.
func (s *Store) MarkAlertRun(ctx context.Context, alertID int64, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_alerts SET last_run_at = ? WHERE alert_id = ?`, ts(now), alertID)
	return err
}

const hitCols = `h.hit_id, h.alert_id, al.name, h.item_key, h.kind, h.item_date, h.label, h.title, h.link, h.reasons,
  h.created_at, d.read_at IS NOT NULL`

// deliveryJoin attaches the viewer's read and e-mail state (E-D5); its one
// placeholder is the account id.
const deliveryJoin = `LEFT JOIN app_alert_deliveries d ON d.hit_id = h.hit_id AND d.account_id = ?`

func scanHits(rows *sql.Rows) ([]output.Hit, error) {
	defer rows.Close()
	var out []output.Hit
	for rows.Next() {
		var h output.Hit
		var date, created string
		if err := rows.Scan(&h.ID, &h.AlertID, &h.AlertName, &h.ItemKey, &h.Kind, &date, &h.Label, &h.Title, &h.Link,
			&h.Reasons, &created, &h.Read); err != nil {
			return nil, err
		}
		h.ItemDate, h.CreatedAt = parseTS(date), parseTS(created)
		out = append(out, h)
	}
	return out, rows.Err()
}

// Hits implements output.AlertRepo: unread first, then newest.
func (s *Store) Hits(ctx context.Context, accountID int64, limit, offset int) ([]output.Hit, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+hitCols+` FROM app_alert_hits h JOIN app_alerts al ON al.alert_id = h.alert_id
`+deliveryJoin+`
WHERE al.account_id = ? ORDER BY d.read_at IS NOT NULL, h.item_date DESC, h.hit_id DESC LIMIT ? OFFSET ?`, accountID, accountID, limit, offset)
	if err != nil {
		return nil, err
	}
	return scanHits(rows)
}

// Unread implements output.AlertRepo.
func (s *Store) Unread(ctx context.Context, accountID int64) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_alert_hits h JOIN app_alerts al ON al.alert_id = h.alert_id
`+deliveryJoin+`
WHERE al.account_id = ? AND al.deleted_at IS NULL AND d.read_at IS NULL`, accountID, accountID).Scan(&n)
	return n, err
}

// MarkRead implements output.AlertRepo.
func (s *Store) MarkRead(ctx context.Context, accountID, hitID int64, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_alert_deliveries (hit_id, account_id, read_at)
SELECT hit_id, ?, ? FROM app_alert_hits WHERE hit_id = ?
  AND alert_id IN (SELECT alert_id FROM app_alerts WHERE account_id = ?)
ON CONFLICT (hit_id, account_id) DO UPDATE SET read_at = COALESCE(read_at, excluded.read_at)`,
		accountID, ts(now), hitID, accountID)
	return err
}

// MarkAllRead implements output.AlertRepo.
func (s *Store) MarkAllRead(ctx context.Context, accountID int64, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_alert_deliveries (hit_id, account_id, read_at)
SELECT hit_id, ?, ? FROM app_alert_hits WHERE alert_id IN (SELECT alert_id FROM app_alerts WHERE account_id = ?)
ON CONFLICT (hit_id, account_id) DO UPDATE SET read_at = COALESCE(read_at, excluded.read_at)`,
		accountID, ts(now), accountID)
	return err
}

// HitsForDigest implements output.AlertRepo.
func (s *Store) HitsForDigest(ctx context.Context, accountID int64, freq string, since time.Time) ([]output.Hit, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+hitCols+` FROM app_alert_hits h JOIN app_alerts al ON al.alert_id = h.alert_id
`+deliveryJoin+`
WHERE al.account_id = ? AND al.frequency = ? AND al.email = 1 AND al.deleted_at IS NULL AND d.emailed_at IS NULL
  AND h.created_at >= ? ORDER BY al.name, h.item_date DESC`, accountID, accountID, freq, ts(since))
	if err != nil {
		return nil, err
	}
	return scanHits(rows)
}

// MarkEmailed implements output.AlertRepo: the hits were e-mailed to the account.
func (s *Store) MarkEmailed(ctx context.Context, accountID int64, hitIDs []int64, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range hitIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_alert_deliveries (hit_id, account_id, emailed_at) VALUES (?, ?, ?)
ON CONFLICT (hit_id, account_id) DO UPDATE SET emailed_at = excluded.emailed_at`, id, accountID, ts(now)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// QueueEmail implements output.OutboxRepo.
func (s *Store) QueueEmail(ctx context.Context, e output.Email, now time.Time) (int64, error) {
	var next any
	if e.Status == "pendente" {
		next = ts(now)
	}
	res, err := s.w.ExecContext(ctx, `INSERT INTO app_email_outbox (account_id, to_addr, subject, body, kind, status, created_at, next_try_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, e.AccountID, e.To, e.Subject, e.Body, e.Kind, e.Status, ts(now), next)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func scanEmails(rows *sql.Rows) ([]output.Email, error) {
	defer rows.Close()
	var out []output.Email
	for rows.Next() {
		var e output.Email
		var created string
		if err := rows.Scan(&e.ID, &e.AccountID, &e.To, &e.Subject, &e.Body, &e.Kind, &e.Status, &e.Attempts, &created); err != nil {
			return nil, err
		}
		e.CreatedAt = parseTS(created)
		out = append(out, e)
	}
	return out, rows.Err()
}

const emailCols = `email_id, account_id, to_addr, subject, body, kind, status, attempts, created_at`

// DueEmails implements output.OutboxRepo.
func (s *Store) DueEmails(ctx context.Context, now time.Time, limit int) ([]output.Email, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+emailCols+` FROM app_email_outbox
WHERE status = 'pendente' AND next_try_at <= ? ORDER BY email_id LIMIT ?`, ts(now), limit)
	if err != nil {
		return nil, err
	}
	return scanEmails(rows)
}

// EmailResult implements output.OutboxRepo.
func (s *Store) EmailResult(ctx context.Context, id int64, status, errText string, attempts int, next, now time.Time) error {
	var sent, nextTry, errVal any
	if status == "enviado" {
		sent = ts(now)
	}
	if status == "pendente" {
		nextTry = ts(next)
	}
	if errText != "" {
		errVal = errText
	}
	_, err := s.w.ExecContext(ctx, `UPDATE app_email_outbox SET status = ?, attempts = ?, next_try_at = ?, sent_at = ?, error = ?
WHERE email_id = ?`, status, attempts, nextTry, sent, errVal, id)
	return err
}

// LastDigest implements output.OutboxRepo: when the last digest of that kind
// was queued for the account (zero = never).
func (s *Store) LastDigest(ctx context.Context, accountID int64, kind string) (time.Time, error) {
	var t sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT MAX(created_at) FROM app_email_outbox WHERE account_id = ? AND kind = ?`,
		accountID, kind).Scan(&t)
	return parseTS(t.String), err
}

// Outbox implements output.OutboxRepo: the latest messages, for the back office.
func (s *Store) Outbox(ctx context.Context, limit int) ([]output.Email, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+emailCols+` FROM app_email_outbox ORDER BY email_id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	return scanEmails(rows)
}
