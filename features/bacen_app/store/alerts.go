package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/output"
)

// Visibility (docs/specs/bacen_app_equipes.md §3.3, §5). Every alert read
// goes through these two fragments, so scoping lives in one place.
//
// visibleAlert: the scope's personal alerts and the alerts of its team while
// the team is active. Placeholders: account id, team id (alertArgs).
const visibleAlert = `al.deleted_at IS NULL AND ((al.team_id IS NULL AND al.account_id = ?)
  OR (al.team_id = ? AND EXISTS (SELECT 1 FROM app_teams t WHERE t.team_id = al.team_id AND t.active = 1)))`

// visibleHit: a team alert's hits count from when the account joined the team
// (E-D6), except for the alert's creator (E-D13). Placeholders: account id,
// joined at (hitArgs).
const visibleHit = `(al.team_id IS NULL OR al.account_id = ? OR h.created_at >= ?)`

func alertArgs(sc output.Scope) []any { return []any{sc.AccountID, sc.TeamID} }
func hitArgs(sc output.Scope) []any   { return []any{sc.AccountID, ts(sc.AddedAt)} }

// args flattens query arguments: slices of any are spread.
func args(parts ...any) []any {
	var out []any
	for _, p := range parts {
		if l, ok := p.([]any); ok {
			out = append(out, l...)
		} else {
			out = append(out, p)
		}
	}
	return out
}

// alertSelect lists an alert's columns. emailExpr is the "e-mail" column:
// al.email for the job, myEmail for a scope.
func alertSelect(emailExpr string) string {
	return `al.alert_id, al.account_id, al.name, al.rules_json, al.frequency, ` + emailExpr + `, al.active,
  al.created_at, al.updated_at, COALESCE(al.last_run_at, ''), COALESCE(al.team_id, 0), COALESCE(c.name, '')`
}

// myEmail is the scope's own e-mail choice: the alert's flag when personal,
// its opt-in when the alert is a team's (E-D4). Placeholder: account id.
const myEmail = `CASE WHEN al.team_id IS NULL THEN al.email
  ELSE EXISTS (SELECT 1 FROM app_alert_email_optin o WHERE o.alert_id = al.alert_id AND o.account_id = ?) END`

const alertFrom = `app_alerts al LEFT JOIN app_accounts c ON c.account_id = al.account_id`

func scanAlert(sc interface{ Scan(...any) error }, extra ...any) (domain.Alert, error) {
	var a domain.Alert
	var rules, created, updated, last string
	dest := append([]any{&a.ID, &a.AccountID, &a.Name, &rules, &a.Frequency, &a.Email, &a.Active, &created, &updated, &last,
		&a.TeamID, &a.CreatedBy}, extra...)
	if err := sc.Scan(dest...); err != nil {
		return a, err
	}
	if err := json.Unmarshal([]byte(rules), &a.Rules); err != nil {
		return a, err
	}
	a.CreatedAt, a.UpdatedAt, a.LastRunAt = parseTS(created), parseTS(updated), parseTS(last)
	return a, nil
}

// tagFilter keeps the alerts with a tag; its placeholders are the tag key
// twice ("" = no filter).
const tagFilter = `(? = '' OR EXISTS (SELECT 1 FROM app_alert_tags tg WHERE tg.alert_id = al.alert_id AND tg.tag_key = ?))`

func tagArgs(tag string) []any { k := domain.TagKey(tag); return []any{k, k} }

// setTags replaces the alert's tags.
func setTags(ctx context.Context, tx *sql.Tx, alertID int64, tags []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_alert_tags WHERE alert_id = ?`, alertID); err != nil {
		return err
	}
	for _, t := range tags {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_alert_tags (alert_id, tag, tag_key) VALUES (?, ?, ?)`,
			alertID, t, domain.TagKey(t)); err != nil {
			return err
		}
	}
	return nil
}

// loadTags fills the alerts' tags, in the order they were given.
func (s *Store) loadTags(ctx context.Context, alerts []domain.Alert) error {
	if len(alerts) == 0 {
		return nil
	}
	at := make(map[int64]int, len(alerts))
	ids := make([]any, len(alerts))
	for i, a := range alerts {
		at[a.ID], ids[i] = i, a.ID
	}
	rows, err := s.r.QueryContext(ctx, `SELECT alert_id, tag FROM app_alert_tags WHERE alert_id IN (?`+
		strings.Repeat(", ?", len(ids)-1)+`) ORDER BY rowid`, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var tag string
		if err := rows.Scan(&id, &tag); err != nil {
			return err
		}
		alerts[at[id]].Tags = append(alerts[at[id]].Tags, tag)
	}
	return rows.Err()
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// setOptin records the account's e-mail choice for a team alert.
func setOptin(ctx context.Context, tx *sql.Tx, alertID, accountID int64, on bool) error {
	q := `DELETE FROM app_alert_email_optin WHERE alert_id = ? AND account_id = ?`
	if on {
		q = `INSERT OR IGNORE INTO app_alert_email_optin (alert_id, account_id) VALUES (?, ?)`
	}
	_, err := tx.ExecContext(ctx, q, alertID, accountID)
	return err
}

// SaveAlert implements output.AlertRepo.
func (s *Store) SaveAlert(ctx context.Context, sc output.Scope, a domain.Alert, now time.Time) (int64, error) {
	rules, err := json.Marshal(a.Rules)
	if err != nil {
		return 0, err
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	id, team := a.ID, a.TeamID
	if id == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO app_alerts (account_id, team_id, name, rules_json, frequency, email, active, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, a.AccountID, nullID(team), a.Name, string(rules), a.Frequency, boolInt(a.Email && team == 0),
			boolInt(a.Active), ts(now), ts(now))
		if err != nil {
			return 0, err
		}
		if id, err = res.LastInsertId(); err != nil {
			return 0, err
		}
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE app_alerts SET name = ?, rules_json = ?, frequency = ?,
  email = CASE WHEN team_id IS NULL THEN ? ELSE email END, active = ?, updated_at = ?
WHERE alert_id = ? AND alert_id IN (SELECT al.alert_id FROM app_alerts al WHERE `+visibleAlert+`)`,
			args(a.Name, string(rules), a.Frequency, boolInt(a.Email), boolInt(a.Active), ts(now), id, alertArgs(sc))...)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return 0, domain.ErrAlertNotFound
		}
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(team_id, 0) FROM app_alerts WHERE alert_id = ?`, id).Scan(&team); err != nil {
			return 0, err
		}
	}
	if team != 0 {
		if err := setOptin(ctx, tx, id, sc.AccountID, a.Email); err != nil {
			return 0, err
		}
	}
	if err := setTags(ctx, tx, id, a.Tags); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// Alert implements output.AlertRepo.
func (s *Store) Alert(ctx context.Context, sc output.Scope, alertID int64) (domain.Alert, bool, error) {
	a, err := scanAlert(s.r.QueryRowContext(ctx, `SELECT `+alertSelect(myEmail)+` FROM `+alertFrom+`
WHERE al.alert_id = ? AND `+visibleAlert, args(sc.AccountID, alertID, alertArgs(sc))...))
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	list := []domain.Alert{a}
	err = s.loadTags(ctx, list)
	return list[0], err == nil, err
}

// Alerts implements output.AlertRepo (with the scope's unread counts).
func (s *Store) Alerts(ctx context.Context, sc output.Scope, tag string) ([]domain.Alert, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+alertSelect(myEmail)+`,
  (SELECT COUNT(*) FROM app_alert_hits h `+deliveryJoin+` WHERE h.alert_id = al.alert_id AND d.read_at IS NULL AND `+visibleHit+`)
FROM `+alertFrom+` WHERE `+visibleAlert+` AND `+tagFilter+` ORDER BY al.name`,
		args(sc.AccountID, sc.AccountID, hitArgs(sc), alertArgs(sc), tagArgs(tag))...)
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, s.loadTags(ctx, out)
}

// TagsInUse implements output.AlertRepo: from the alerts the scope sees, so a
// team's tags are suggested to its members only.
func (s *Store) TagsInUse(ctx context.Context, sc output.Scope) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT tg.tag FROM app_alert_tags tg JOIN app_alerts al ON al.alert_id = tg.alert_id
WHERE `+visibleAlert+` ORDER BY tg.rowid`, alertArgs(sc)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		all = append(all, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := domain.CleanTags(all)
	sort.Slice(out, func(i, j int) bool { return domain.TagKey(out[i]) < domain.TagKey(out[j]) })
	return out, nil
}

// DeleteAlert implements output.AlertRepo (soft delete; its hits stay for the
// record). Who may delete is the service's call (domain.CanDeleteAlert).
func (s *Store) DeleteAlert(ctx context.Context, sc output.Scope, alertID int64, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_alerts SET deleted_at = ?, active = 0
WHERE alert_id = ? AND alert_id IN (SELECT al.alert_id FROM app_alerts al WHERE `+visibleAlert+`)`,
		args(ts(now), alertID, alertArgs(sc))...)
	return err
}

// ShareAlert implements output.AlertRepo (E13, E-D7): the creator's e-mail
// choice becomes their opt-in; hits and deliveries stay as they are.
func (s *Store) ShareAlert(ctx context.Context, sc output.Scope, alertID int64, now time.Time) error {
	if sc.TeamID == 0 {
		return domain.ErrAlertNotFound
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	const mine = `alert_id = ? AND account_id = ? AND team_id IS NULL AND deleted_at IS NULL`
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_alert_email_optin (alert_id, account_id)
SELECT alert_id, account_id FROM app_alerts WHERE email = 1 AND `+mine, alertID, sc.AccountID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE app_alerts SET team_id = ?, email = 0, updated_at = ? WHERE `+mine,
		sc.TeamID, ts(now), alertID, sc.AccountID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrAlertNotFound
	}
	return tx.Commit()
}

// ActiveAlerts implements output.AlertRepo: personal alerts of active
// accounts, and team alerts of active teams whatever their creator's state.
func (s *Store) ActiveAlerts(ctx context.Context) ([]output.RunAlert, map[int64]domain.Account, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+alertSelect("al.email")+`, COALESCE(t.active_since, '')
FROM `+alertFrom+` LEFT JOIN app_teams t ON t.team_id = al.team_id
WHERE al.active = 1 AND al.deleted_at IS NULL
  AND ((al.team_id IS NULL AND c.active = 1) OR (al.team_id IS NOT NULL AND t.active = 1))
ORDER BY al.alert_id`)
	if err != nil {
		return nil, nil, err
	}
	var out []output.RunAlert
	recipients := map[int64]domain.Account{}
	index := map[int64]int{}
	for rows.Next() {
		var since string
		a, err := scanAlert(rows, &since)
		if err != nil {
			rows.Close()
			return nil, nil, err
		}
		ra := output.RunAlert{Alert: a, From: a.CreatedAt}
		if t := parseTS(since); t.After(ra.From) {
			ra.From = t // E-D14: no backfill for an inactive period
		}
		if a.TeamID == 0 {
			recipients[a.AccountID] = domain.Account{}
			if a.Email {
				ra.EmailTo = []int64{a.AccountID}
			}
		}
		index[a.ID] = len(out)
		out = append(out, ra)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	// Team alerts: the opted-in members still in the team, with active accounts.
	rows, err = s.r.QueryContext(ctx, `SELECT o.alert_id, o.account_id FROM app_alert_email_optin o
JOIN app_alerts al ON al.alert_id = o.alert_id
JOIN app_team_members m ON m.account_id = o.account_id AND m.team_id = al.team_id
JOIN app_accounts c ON c.account_id = o.account_id AND c.active = 1
ORDER BY o.alert_id, o.account_id`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var alertID, accountID int64
		if err := rows.Scan(&alertID, &accountID); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if i, ok := index[alertID]; ok {
			out[i].EmailTo = append(out[i].EmailTo, accountID)
			recipients[accountID] = domain.Account{}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for id := range recipients {
		acc, ok, err := s.Account(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			recipients[id] = acc
		} else {
			delete(recipients, id)
		}
	}
	return out, recipients, nil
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
  h.created_at, d.read_at IS NOT NULL, al.team_id IS NOT NULL`

// deliveryJoin attaches the account's read and e-mail state (E-D5); its one
// placeholder is the account id.
const deliveryJoin = `LEFT JOIN app_alert_deliveries d ON d.hit_id = h.hit_id AND d.account_id = ?`

// scopedHits is the FROM and WHERE of the hits a scope sees; its arguments
// are scopedHitArgs.
const scopedHits = `app_alert_hits h JOIN app_alerts al ON al.alert_id = h.alert_id
` + deliveryJoin + `
WHERE ` + visibleAlert + ` AND ` + visibleHit

func scopedHitArgs(sc output.Scope) []any { return args(sc.AccountID, alertArgs(sc), hitArgs(sc)) }

func scanHits(rows *sql.Rows) ([]output.Hit, error) {
	defer rows.Close()
	var out []output.Hit
	for rows.Next() {
		var h output.Hit
		var date, created string
		if err := rows.Scan(&h.ID, &h.AlertID, &h.AlertName, &h.ItemKey, &h.Kind, &date, &h.Label, &h.Title, &h.Link,
			&h.Reasons, &created, &h.Read, &h.Team); err != nil {
			return nil, err
		}
		h.ItemDate, h.CreatedAt = parseTS(date), parseTS(created)
		out = append(out, h)
	}
	return out, rows.Err()
}

// Hits implements output.AlertRepo: unread first, then newest.
func (s *Store) Hits(ctx context.Context, sc output.Scope, tag string, limit, offset int) ([]output.Hit, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+hitCols+` FROM `+scopedHits+` AND `+tagFilter+`
ORDER BY d.read_at IS NOT NULL, h.item_date DESC, h.hit_id DESC LIMIT ? OFFSET ?`, args(scopedHitArgs(sc), tagArgs(tag), limit, offset)...)
	if err != nil {
		return nil, err
	}
	return scanHits(rows)
}

// Unread implements output.AlertRepo.
func (s *Store) Unread(ctx context.Context, sc output.Scope) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+scopedHits+` AND d.read_at IS NULL`, scopedHitArgs(sc)...).Scan(&n)
	return n, err
}

// markRead upserts read state for the scope's visible hits matching cond.
func (s *Store) markRead(ctx context.Context, sc output.Scope, now time.Time, cond string, condArgs ...any) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_alert_deliveries (hit_id, account_id, read_at)
SELECT h.hit_id, ?, ? FROM `+scopedHits+cond+`
ON CONFLICT (hit_id, account_id) DO UPDATE SET read_at = COALESCE(read_at, excluded.read_at)`,
		args(sc.AccountID, ts(now), scopedHitArgs(sc), condArgs)...)
	return err
}

// MarkRead implements output.AlertRepo (E8: only the scope's own copy).
func (s *Store) MarkRead(ctx context.Context, sc output.Scope, hitID int64, now time.Time) error {
	return s.markRead(ctx, sc, now, ` AND h.hit_id = ?`, hitID)
}

// MarkAllRead implements output.AlertRepo.
func (s *Store) MarkAllRead(ctx context.Context, sc output.Scope, now time.Time) error {
	return s.markRead(ctx, sc, now, ` AND d.read_at IS NULL`)
}

// HitsForDigest implements output.AlertRepo.
func (s *Store) HitsForDigest(ctx context.Context, sc output.Scope, freq string, since time.Time) ([]output.Hit, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+hitCols+` FROM `+scopedHits+`
  AND al.frequency = ? AND d.emailed_at IS NULL AND h.created_at >= ? AND `+myEmail+`
ORDER BY al.name, h.item_date DESC`, args(scopedHitArgs(sc), freq, ts(since), sc.AccountID)...)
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
