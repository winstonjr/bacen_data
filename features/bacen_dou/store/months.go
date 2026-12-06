package store

import (
	"context"
	"database/sql"
	"time"

	"bacen/features/bacen_dou/domain"
)

// MonthStates implements output.MonthRepo.
func (s *Store) MonthStates(ctx context.Context) (map[string]domain.MonthState, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT month, status, candidates, fetched, attempts, next_attempt_at, searched_at FROM dou_months`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]domain.MonthState{}
	for rows.Next() {
		var m domain.MonthState
		var next, searched sql.NullString
		if err := rows.Scan(&m.Month, &m.Status, &m.Candidates, &m.Fetched, &m.Attempts, &next, &searched); err != nil {
			return nil, err
		}
		m.NextAttemptAt, m.SearchedAt = parseTS(next), parseTS(searched)
		out[m.Month] = m
	}
	return out, rows.Err()
}

func insertCandidates(ctx context.Context, tx *sql.Tx, hits []domain.Candidate, now time.Time) (int, error) {
	n := 0
	for _, h := range hits {
		k := h.Key()
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO dou_candidates(data, jornal, pagina, month, status, found_at)
			VALUES (?,?,?,?,?,?)`, k.Data, k.Jornal, k.Pagina, k.Data[:7], domain.CandPending, ts(now))
		if err != nil {
			return n, err
		}
		if c, _ := res.RowsAffected(); c > 0 {
			n++
		}
	}
	return n, nil
}

// refreshMonth recomputes a month's counts and status from its candidates.
// searched marks the month as searched now.
func refreshMonth(ctx context.Context, tx *sql.Tx, month string, now time.Time, searched bool) error {
	var total, done int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(status = 'done'), 0) FROM dou_candidates WHERE month = ?`,
		month).Scan(&total, &done); err != nil {
		return err
	}
	status := domain.MonthPartial
	if total == done {
		status = domain.MonthDone
	}
	if searched {
		_, err := tx.ExecContext(ctx, `INSERT INTO dou_months(month, status, candidates, fetched, attempts, next_attempt_at, last_error, searched_at)
			VALUES (?,?,?,?,0,NULL,NULL,?)
			ON CONFLICT(month) DO UPDATE SET status = excluded.status, candidates = excluded.candidates, fetched = excluded.fetched,
			  attempts = 0, next_attempt_at = NULL, last_error = NULL, searched_at = excluded.searched_at`,
			month, status, total, done, ts(now))
		return err
	}
	// Not searched yet: keep it pending; only the counts move.
	_, err := tx.ExecContext(ctx, `UPDATE dou_months SET candidates = ?, fetched = ?,
		status = CASE WHEN searched_at IS NULL THEN 'pending' ELSE ? END WHERE month = ?`, total, done, status, month)
	return err
}

// SaveSearch implements output.MonthRepo.
func (s *Store) SaveSearch(ctx context.Context, month string, hits []domain.Candidate, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := insertCandidates(ctx, tx, hits, now); err != nil {
		return err
	}
	if err := refreshMonth(ctx, tx, month, now, true); err != nil {
		return err
	}
	return tx.Commit()
}

// AddCandidates implements output.MonthRepo (daily check).
func (s *Store) AddCandidates(ctx context.Context, hits []domain.Candidate, now time.Time) (int, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := insertCandidates(ctx, tx, hits, now)
	if err != nil {
		return 0, err
	}
	months := map[string]bool{}
	for _, h := range hits {
		months[h.Key().Data[:7]] = true
	}
	for m := range months {
		if err := refreshMonth(ctx, tx, m, now, false); err != nil {
			return 0, err
		}
	}
	return n, tx.Commit()
}

// FailSearch implements output.MonthRepo.
func (s *Store) FailSearch(ctx context.Context, month, msg string, now time.Time, maxHours int) error {
	var attempts int
	err := s.r.QueryRowContext(ctx, `SELECT attempts FROM dou_months WHERE month = ?`, month).Scan(&attempts)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	attempts++
	_, err = s.w.ExecContext(ctx, `INSERT INTO dou_months(month, status, attempts, next_attempt_at, last_error)
		VALUES (?, 'pending', ?, ?, ?)
		ON CONFLICT(month) DO UPDATE SET attempts = excluded.attempts, next_attempt_at = excluded.next_attempt_at,
		  last_error = excluded.last_error, status = CASE WHEN dou_months.searched_at IS NULL THEN 'pending' ELSE dou_months.status END`,
		month, attempts, ts(domain.NextAttempt(attempts, now, maxHours)), msg)
	return err
}

// DueCandidates implements output.MonthRepo.
func (s *Store) DueCandidates(ctx context.Context, limit int, now time.Time) ([]domain.Candidate, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT data, jornal, pagina, month, status, attempts, next_attempt_at FROM dou_candidates
		WHERE status = 'pending' OR (status = 'error' AND (next_attempt_at IS NULL OR next_attempt_at <= ?))
		ORDER BY month, data, pagina LIMIT ?`, ts(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Candidate
	for rows.Next() {
		var c domain.Candidate
		var data string
		var next sql.NullString
		if err := rows.Scan(&data, &c.Jornal, &c.Pagina, &c.Month, &c.Status, &c.Attempts, &next); err != nil {
			return nil, err
		}
		c.Data, _ = time.ParseInLocation("2006-01-02", data, domain.BRT)
		c.NextAttemptAt = parseTS(next)
		out = append(out, c)
	}
	return out, rows.Err()
}

// FailCandidate implements output.MonthRepo.
func (s *Store) FailCandidate(ctx context.Context, k domain.PageKey, msg string, httpStatus int, now time.Time, maxHours int) error {
	var attempts int
	err := s.r.QueryRowContext(ctx, `SELECT attempts FROM dou_candidates WHERE data = ? AND jornal = ? AND pagina = ?`,
		k.Data, k.Jornal, k.Pagina).Scan(&attempts)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	attempts++
	var hs any
	if httpStatus != 0 {
		hs = httpStatus
	}
	_, err = s.w.ExecContext(ctx, `INSERT INTO dou_candidates(data, jornal, pagina, month, status, attempts, next_attempt_at,
		last_error, last_http_status, found_at) VALUES (?,?,?,?, 'error', ?,?,?,?,?)
		ON CONFLICT(data, jornal, pagina) DO UPDATE SET status = 'error', attempts = excluded.attempts,
		  next_attempt_at = excluded.next_attempt_at, last_error = excluded.last_error, last_http_status = excluded.last_http_status`,
		k.Data, k.Jornal, k.Pagina, k.Data[:7], attempts, ts(domain.NextAttempt(attempts, now, maxHours)), msg, hs, ts(now))
	return err
}
