package store

import (
	"context"
	"database/sql"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// States implements output.StateRepo.
func (s *Store) States(ctx context.Context, source string) (map[string]domain.State, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT period, status, published_at, COALESCE(size, 0), COALESCE(content_hash, ''),
		COALESCE(parser_version, 0), attempts, next_attempt_at FROM cad_state WHERE source = ?`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]domain.State{}
	for rows.Next() {
		st := domain.State{Source: source}
		var pub, next sql.NullString
		if err := rows.Scan(&st.Period, &st.Status, &pub, &st.Size, &st.ContentHash, &st.ParserVersion, &st.Attempts, &next); err != nil {
			return nil, err
		}
		st.PublishedAt, st.NextAttemptAt = parseTS(pub), parseTS(next)
		out[st.Period] = st
	}
	return out, rows.Err()
}

// MarkFailed implements output.StateRepo (K24).
func (s *Store) MarkFailed(ctx context.Context, f output.Failure) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT attempts FROM cad_state WHERE source = ? AND period = ?`, f.Source, f.Period).Scan(&attempts)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	attempts++
	next := domain.NextAttempt(attempts, f.Now, f.RetryMaxHours)
	if _, err := tx.ExecContext(ctx, `INSERT INTO cad_state(source, period, status, attempts, next_attempt_at, last_error, last_http_status, fetched_at)
		VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(source, period) DO UPDATE SET status = excluded.status, attempts = excluded.attempts,
		  next_attempt_at = excluded.next_attempt_at, last_error = excluded.last_error,
		  last_http_status = excluded.last_http_status, fetched_at = excluded.fetched_at`,
		f.Source, f.Period, domain.StatusError, attempts, ts(next), nullStr(f.Error), nullInt(f.HTTPStatus), ts(f.Now)); err != nil {
		return err
	}
	return tx.Commit()
}

// putState upserts a successful outcome inside a save transaction: attempts
// and the retry schedule are cleared.
type stateRow struct {
	source, period, status string
	publishedAt            any
	size                   any
	hash                   string
	rows                   int
	parserVersion          int
	lastError              string
	fetchedAt              any
}

func putState(ctx context.Context, tx *sql.Tx, r stateRow) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO cad_state(source, period, status, published_at, size, content_hash, rows,
		parser_version, attempts, next_attempt_at, last_error, last_http_status, fetched_at)
		VALUES (?,?,?,?,?,?,?,?,0,NULL,?,NULL,?)
		ON CONFLICT(source, period) DO UPDATE SET status = excluded.status, published_at = excluded.published_at,
		  size = excluded.size, content_hash = excluded.content_hash, rows = excluded.rows,
		  parser_version = excluded.parser_version, attempts = 0, next_attempt_at = NULL,
		  last_error = excluded.last_error, last_http_status = NULL, fetched_at = excluded.fetched_at`,
		r.source, r.period, r.status, r.publishedAt, r.size, nullStr(r.hash), r.rows, nullInt(r.parserVersion),
		nullStr(r.lastError), r.fetchedAt)
	return err
}
