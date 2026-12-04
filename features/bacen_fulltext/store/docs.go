package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

// SaveDocument implements output.DocRepo (S13, S14, S15). One transaction:
// the version decision, the insert/deprecation and, with finalize, ft_state.
func (s *Store) SaveDocument(ctx context.Context, src domain.Source, ref domain.DocRef, v output.DocVersion, finalize bool) (output.SaveResult, error) {
	_, doc, _, err := tables(src)
	if err != nil {
		return output.SaveResult{}, err
	}
	if v.Content == nil || v.Hash == "" {
		return output.SaveResult{}, errors.New("save document: missing content or hash")
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return output.SaveResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	tipo := v.Content.Tipo
	if tipo == "" {
		tipo = ref.Tipo
	}
	var versao any
	if v.Content.Versao != nil {
		versao = *v.Content.Versao
	}
	insert := func() error {
		_, err := tx.ExecContext(ctx, `INSERT INTO `+doc+`(item_key, content_hash, ft_run_id, endpoint, tipo, numero,
			versao_normativo, revogado, cancelado, has_text, raw, fetched_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			ref.ItemKey, v.Hash, v.RunID, string(v.Endpoint), tipo, ref.Numero, versao,
			boolInt(v.Content.Revogado), boolInt(v.Content.Cancelado), boolInt(v.HasText), string(v.Content.Raw), ts(v.Now))
		return err
	}
	res, err := applyVersion(ctx, tx, doc, "item_key = ?", []any{ref.ItemKey}, v.Hash, v.Now, insert)
	if err != nil {
		return res, fmt.Errorf("save document %s/%s: %w", src.FeedSlug, ref.ItemKey, err)
	}
	if finalize {
		if err := markDone(ctx, tx, ref, domain.StatusDone, v.Endpoint, v.Now); err != nil {
			return res, err
		}
	}
	return res, tx.Commit()
}

// SaveFile implements output.DocRepo (S17). One transaction: the file version
// and ft_state = pdf_only.
func (s *Store) SaveFile(ctx context.Context, src domain.Source, ref domain.DocRef, endpoint domain.Endpoint, v output.FileVersion) (output.SaveResult, error) {
	_, _, file, err := tables(src)
	if err != nil {
		return output.SaveResult{}, err
	}
	if v.File.Name == "" || v.Hash == "" || len(v.Bytes) == 0 {
		return output.SaveResult{}, errors.New("save file: missing name, hash or bytes")
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return output.SaveResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	// A file version is (file_name, sha256); the item has one current file.
	insert := func() error {
		_, err := tx.ExecContext(ctx, `INSERT INTO `+file+`(item_key, file_name, content_hash, doc_version, variant,
			url, bytes, size, ft_run_id, fetched_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
			ref.ItemKey, v.File.Name, v.Hash, nullInt(v.File.Version), nullStr(v.File.Variant),
			v.URL, v.Bytes, len(v.Bytes), v.RunID, ts(v.Now))
		return err
	}
	res, err := applyVersionFile(ctx, tx, file, ref.ItemKey, v.File.Name, v.Hash, v.Now, insert)
	if err != nil {
		return res, fmt.Errorf("save file %s/%s: %w", src.FeedSlug, ref.ItemKey, err)
	}
	if err := markDone(ctx, tx, ref, domain.StatusPDFOnly, endpoint, v.Now); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// applyVersion runs the append-only version rule on a document table:
// same hash as current → skip; a deprecated row with this hash → restore it;
// otherwise deprecate the current row and insert.
func applyVersion(ctx context.Context, tx *sql.Tx, table, keyWhere string, keyArgs []any, hash string, now time.Time,
	insert func() error) (output.SaveResult, error) {

	var cur string
	err := tx.QueryRowContext(ctx, `SELECT content_hash FROM `+table+` WHERE `+keyWhere+` AND version_status = 'current'`,
		keyArgs...).Scan(&cur)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return output.SaveResult{}, err
	case cur == hash:
		return output.SaveResult{}, nil // S14
	}

	if cur != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET version_status = 'deprecated', deprecated_at = ?, superseded_by = ?
			WHERE `+keyWhere+` AND version_status = 'current'`, append([]any{ts(now), hash}, keyArgs...)...); err != nil {
			return output.SaveResult{}, err
		}
	}
	// Content flipped back to an earlier version: restore that row.
	r, err := tx.ExecContext(ctx, `UPDATE `+table+` SET version_status = 'current', deprecated_at = NULL, superseded_by = NULL
		WHERE `+keyWhere+` AND content_hash = ?`, append(append([]any{}, keyArgs...), hash)...)
	if err != nil {
		return output.SaveResult{}, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		if err := insert(); err != nil {
			return output.SaveResult{}, err
		}
	}
	return output.SaveResult{Inserted: true, NewVersion: cur != ""}, nil
}

// applyVersionFile is applyVersion for file tables, whose primary key also
// includes the file name.
func applyVersionFile(ctx context.Context, tx *sql.Tx, table, itemKey, name, hash string, now time.Time,
	insert func() error) (output.SaveResult, error) {

	var curName, curHash string
	err := tx.QueryRowContext(ctx, `SELECT file_name, content_hash FROM `+table+` WHERE item_key = ? AND version_status = 'current'`,
		itemKey).Scan(&curName, &curHash)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return output.SaveResult{}, err
	case curName == name && curHash == hash:
		return output.SaveResult{}, nil
	}
	if curHash != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET version_status = 'deprecated', deprecated_at = ?, superseded_by = ?
			WHERE item_key = ? AND version_status = 'current'`, ts(now), hash, itemKey); err != nil {
			return output.SaveResult{}, err
		}
	}
	r, err := tx.ExecContext(ctx, `UPDATE `+table+` SET version_status = 'current', deprecated_at = NULL, superseded_by = NULL
		WHERE item_key = ? AND file_name = ? AND content_hash = ?`, itemKey, name, hash)
	if err != nil {
		return output.SaveResult{}, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		if err := insert(); err != nil {
			return output.SaveResult{}, err
		}
	}
	return output.SaveResult{Inserted: true, NewVersion: curHash != ""}, nil
}

// markDone upserts ft_state for a successful fetch and clears the retry state.
func markDone(ctx context.Context, tx *sql.Tx, ref domain.DocRef, st domain.Status, ep domain.Endpoint, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO ft_state(feed_slug, item_key, status, source_content_hash, endpoint, tipo, numero,
			attempts, last_fetched_at, next_attempt_at, last_error, last_http_status)
		VALUES (?,?,?,?,?,?,?,0,?,NULL,NULL,NULL)
		ON CONFLICT(feed_slug, item_key) DO UPDATE SET status = excluded.status,
			source_content_hash = excluded.source_content_hash, endpoint = excluded.endpoint,
			tipo = excluded.tipo, numero = excluded.numero, attempts = 0,
			last_fetched_at = excluded.last_fetched_at, next_attempt_at = NULL,
			last_error = NULL, last_http_status = NULL`,
		ref.FeedSlug, ref.ItemKey, string(st), ref.SourceHash, nullStr(string(ep)), nullStr(ref.Tipo), nullStr(ref.Numero), ts(now))
	return err
}

// MarkFailed implements output.DocRepo (S11, S12, S20, S23).
func (s *Store) MarkFailed(ctx context.Context, ref domain.DocRef, f output.Failure) error {
	if !f.Status.Retryable() {
		return fmt.Errorf("mark failed: status %q is not a failure", f.Status)
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var attempts int
	err = tx.QueryRowContext(ctx, `SELECT attempts FROM ft_state WHERE feed_slug = ? AND item_key = ?`,
		ref.FeedSlug, ref.ItemKey).Scan(&attempts)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	attempts++
	next := domain.NextAttempt(attempts, f.Now, f.RetryMaxHours)
	_, err = tx.ExecContext(ctx, `INSERT INTO ft_state(feed_slug, item_key, status, source_content_hash, endpoint, tipo, numero,
			attempts, last_fetched_at, next_attempt_at, last_error, last_http_status)
		VALUES (?,?,?,?,?,?,?,?,NULL,?,?,?)
		ON CONFLICT(feed_slug, item_key) DO UPDATE SET status = excluded.status,
			source_content_hash = excluded.source_content_hash,
			endpoint = COALESCE(excluded.endpoint, ft_state.endpoint),
			tipo = COALESCE(excluded.tipo, ft_state.tipo), numero = COALESCE(excluded.numero, ft_state.numero),
			attempts = excluded.attempts, next_attempt_at = excluded.next_attempt_at,
			last_error = excluded.last_error, last_http_status = excluded.last_http_status`,
		ref.FeedSlug, ref.ItemKey, string(f.Status), ref.SourceHash, nullStr(string(f.Endpoint)),
		nullStr(ref.Tipo), nullStr(ref.Numero), attempts, ts(next), nullStr(f.Error), nullInt(f.HTTPStatus))
	if err != nil {
		return err
	}
	return tx.Commit()
}
