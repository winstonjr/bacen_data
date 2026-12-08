package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"bacen/features/bacen_app/domain"
)

const accountCols = `account_id, email, name, company_raiz, active, created_at, COALESCE(last_login_at, ''),
  failed_logins, COALESCE(locked_until, ''), bko`

func scanAccount(sc interface{ Scan(...any) error }, extra ...any) (domain.Account, error) {
	var a domain.Account
	var created, last, locked string
	dest := append([]any{&a.ID, &a.Email, &a.Name, &a.CompanyRaiz, &a.Active, &created, &last, &a.FailedLogins, &locked, &a.Bko}, extra...)
	if err := sc.Scan(dest...); err != nil {
		return a, err
	}
	a.CreatedAt, a.LastLoginAt, a.LockedUntil = parseTS(created), parseTS(last), parseTS(locked)
	return a, nil
}

// CreateAccount implements output.AccountRepo.
func (s *Store) CreateAccount(ctx context.Context, a domain.Account, now time.Time) (int64, error) {
	res, err := s.w.ExecContext(ctx, `INSERT INTO app_accounts (email, name, company_raiz, active, created_at)
VALUES (?, ?, ?, 1, ?)`, a.Email, a.Name, a.CompanyRaiz, ts(now))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Account implements output.AccountRepo.
func (s *Store) Account(ctx context.Context, id int64) (domain.Account, bool, error) {
	a, err := scanAccount(s.r.QueryRowContext(ctx, `SELECT `+accountCols+` FROM app_accounts WHERE account_id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	return a, err == nil, err
}

// AccountByEmail implements output.AccountRepo.
func (s *Store) AccountByEmail(ctx context.Context, email string) (domain.Account, string, bool, error) {
	var hash sql.NullString
	a, err := scanAccount(s.r.QueryRowContext(ctx, `SELECT `+accountCols+`, password_hash FROM app_accounts WHERE email = ?`, email), &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return a, "", false, nil
	}
	return a, hash.String, err == nil, err
}

// Accounts implements output.AccountRepo (with alert counts).
func (s *Store) Accounts(ctx context.Context) ([]domain.Account, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+accountCols+`,
  (SELECT COUNT(*) FROM app_alerts al WHERE al.account_id = a.account_id AND al.deleted_at IS NULL)
FROM app_accounts a ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Account
	for rows.Next() {
		var n int
		a, err := scanAccount(rows, &n)
		if err != nil {
			return nil, err
		}
		a.Alerts = n
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetAccountActive implements output.AccountRepo.
func (s *Store) SetAccountActive(ctx context.Context, id int64, active bool) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_accounts SET active = ? WHERE account_id = ?`, boolInt(active), id)
	return err
}

// SetPassword implements output.AccountRepo; it also clears the lockout.
func (s *Store) SetPassword(ctx context.Context, id int64, hash string) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_accounts SET password_hash = ?, failed_logins = 0, locked_until = NULL
WHERE account_id = ?`, hash, id)
	return err
}

// RecordLogin implements output.AccountRepo.
func (s *Store) RecordLogin(ctx context.Context, id int64, ok bool, now time.Time, lockAfter int, lockFor time.Duration) error {
	if ok {
		_, err := s.w.ExecContext(ctx, `UPDATE app_accounts SET last_login_at = ?, failed_logins = 0, locked_until = NULL
WHERE account_id = ?`, ts(now), id)
		return err
	}
	// The counter restarts once the account locks (every SET expression reads
	// the old row).
	_, err := s.w.ExecContext(ctx, `UPDATE app_accounts SET
  locked_until = CASE WHEN failed_logins + 1 >= ? THEN ? ELSE locked_until END,
  failed_logins = CASE WHEN failed_logins + 1 >= ? THEN 0 ELSE failed_logins + 1 END
WHERE account_id = ?`, lockAfter, ts(now.Add(lockFor)), lockAfter, id)
	return err
}

// CreateToken implements output.AccountRepo.
func (s *Store) CreateToken(ctx context.Context, hash string, accountID int64, kind string, now, expires time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_account_tokens (token_hash, account_id, kind, created_at, expires_at)
VALUES (?, ?, ?, ?, ?)`, hash, accountID, kind, ts(now), ts(expires))
	return err
}

// UseToken implements output.AccountRepo.
func (s *Store) UseToken(ctx context.Context, hash string, now time.Time) (int64, bool, error) {
	var id int64
	err := s.w.QueryRowContext(ctx, `UPDATE app_account_tokens SET used_at = ?
WHERE token_hash = ? AND used_at IS NULL AND expires_at > ? RETURNING account_id`, ts(now), hash, ts(now)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// PeekToken implements output.AccountRepo.
func (s *Store) PeekToken(ctx context.Context, hash string, now time.Time) (int64, bool, error) {
	var id int64
	err := s.r.QueryRowContext(ctx, `SELECT account_id FROM app_account_tokens
WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`, hash, ts(now)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// CreateSession implements output.AccountRepo.
func (s *Store) CreateSession(ctx context.Context, hash string, accountID int64, csrf string, now, expires time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_sessions (token_hash, account_id, csrf, created_at, expires_at, last_seen_at)
VALUES (?, ?, ?, ?, ?, ?)`, hash, accountID, csrf, ts(now), ts(expires), ts(now))
	return err
}

// Session implements output.AccountRepo: a live session of an active account.
func (s *Store) Session(ctx context.Context, hash string, now time.Time) (int64, string, bool, error) {
	var id int64
	var csrf string
	err := s.r.QueryRowContext(ctx, `SELECT s.account_id, s.csrf FROM app_sessions s
JOIN app_accounts a ON a.account_id = s.account_id AND a.active = 1
WHERE s.token_hash = ? AND s.expires_at > ?`, hash, ts(now)).Scan(&id, &csrf)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	return id, csrf, err == nil, err
}

// TouchSession implements output.AccountRepo.
func (s *Store) TouchSession(ctx context.Context, hash string, now, expires time.Time) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?`,
		ts(now), ts(expires), hash)
	return err
}

// DeleteSession implements output.AccountRepo.
func (s *Store) DeleteSession(ctx context.Context, hash string) error {
	_, err := s.w.ExecContext(ctx, `DELETE FROM app_sessions WHERE token_hash = ?`, hash)
	return err
}

// DeleteSessions implements output.AccountRepo.
func (s *Store) DeleteSessions(ctx context.Context, accountID int64) error {
	_, err := s.w.ExecContext(ctx, `DELETE FROM app_sessions WHERE account_id = ?`, accountID)
	return err
}

// SetOperator implements output.AccountRepo.
func (s *Store) SetOperator(ctx context.Context, id int64, on bool) error {
	_, err := s.w.ExecContext(ctx, `UPDATE app_accounts SET bko = ? WHERE account_id = ?`, boolInt(on), id)
	return err
}

// HasOperator implements output.AccountRepo: an active account with the
// back-office permission exists.
func (s *Store) HasOperator(ctx context.Context) (bool, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM app_accounts WHERE bko = 1 AND active = 1)`).Scan(&n)
	return n == 1, err
}

// RecordBkoAction implements output.AccountRepo.
func (s *Store) RecordBkoAction(ctx context.Context, accountID int64, action, object string, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_bko_audit (account_id, action, object, created_at) VALUES (?, ?, ?, ?)`,
		accountID, action, object, ts(now))
	return err
}

// BkoAudit implements output.AccountRepo: the latest entries, newest first.
func (s *Store) BkoAudit(ctx context.Context, limit int) ([]domain.AuditEntry, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT l.created_at, a.name, l.action, l.object FROM app_bko_audit l
JOIN app_accounts a ON a.account_id = l.account_id ORDER BY l.audit_id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AuditEntry
	for rows.Next() {
		var e domain.AuditEntry
		var at string
		if err := rows.Scan(&at, &e.Account, &e.Action, &e.Object); err != nil {
			return nil, err
		}
		e.At = parseTS(at)
		out = append(out, e)
	}
	return out, rows.Err()
}
