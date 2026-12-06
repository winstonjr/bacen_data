package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// SaveSnapshot implements output.SnapshotRepo (K22, K23).
//
// New key → inserted with first_seen_at; same key and hash → last_seen_at (and
// removed_at cleared if it had disappeared); same key, new hash → the current
// version is deprecated and the new one inserted (or an identical older one
// restored); current keys missing from the response → removed_at. An empty
// response only sets the state to empty.
func (s *Store) SaveSnapshot(ctx context.Context, source string, rows []domain.SnapshotRow, now time.Time) (output.SnapshotResult, error) {
	var res output.SnapshotResult
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	state := stateRow{source: source, period: domain.PeriodCurrent, status: domain.StatusEmpty, fetchedAt: ts(now)}
	if len(rows) == 0 {
		if err := putState(ctx, tx, state); err != nil {
			return res, err
		}
		return res, tx.Commit()
	}

	res, err = saveSnapshotRows(ctx, tx, source, rows, now)
	if err != nil {
		return output.SnapshotResult{}, err
	}
	state.status, state.rows = domain.StatusDone, len(rows)
	if err := putState(ctx, tx, state); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// saveSnapshotRows applies a full, non-empty set of rows to cad_snapshot_rows
// inside tx: new key → insert; same key and hash → last_seen_at (removed_at
// cleared); same key, new hash → new version (or an identical older one
// restored); current keys missing → removed_at. Shared by the Olinda snapshots
// and Crédito do Trabalhador.
func saveSnapshotRows(ctx context.Context, tx *sql.Tx, source string, rows []domain.SnapshotRow, now time.Time) (output.SnapshotResult, error) {
	var res output.SnapshotResult
	cur := map[string]string{}
	q, err := tx.QueryContext(ctx, `SELECT row_key, content_hash FROM cad_snapshot_rows WHERE source = ? AND version_status = 'current'`, source)
	if err != nil {
		return res, err
	}
	for q.Next() {
		var k, h string
		if err := q.Scan(&k, &h); err != nil {
			q.Close()
			return res, err
		}
		cur[k] = h
	}
	q.Close()
	if err := q.Err(); err != nil {
		return res, err
	}

	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		if seen[r.Key] {
			return res, fmt.Errorf("snapshot %s: duplicate key %q", source, r.Key)
		}
		seen[r.Key] = true
		h, ok := cur[r.Key]
		if ok && h == r.Hash {
			res.Seen++
			if _, err := tx.ExecContext(ctx, `UPDATE cad_snapshot_rows SET last_seen_at = ?, removed_at = NULL
				WHERE source = ? AND row_key = ? AND version_status = 'current'`, ts(now), source, r.Key); err != nil {
				return res, err
			}
			continue
		}
		if ok {
			res.NewVersions++
			if _, err := tx.ExecContext(ctx, `UPDATE cad_snapshot_rows SET version_status = 'deprecated', deprecated_at = ?
				WHERE source = ? AND row_key = ? AND version_status = 'current'`, ts(now), source, r.Key); err != nil {
				return res, err
			}
		} else {
			res.Inserted++
		}
		up, err := tx.ExecContext(ctx, `UPDATE cad_snapshot_rows SET version_status = 'current', deprecated_at = NULL,
			removed_at = NULL, last_seen_at = ? WHERE source = ? AND row_key = ? AND content_hash = ?`,
			ts(now), source, r.Key, r.Hash)
		if err != nil {
			return res, err
		}
		if n, _ := up.RowsAffected(); n > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO cad_snapshot_rows(source, row_key, content_hash, raw_json, cnpj_raiz,
			first_seen_at, last_seen_at) VALUES (?,?,?,?,?,?,?)`,
			source, r.Key, r.Hash, string(r.Raw), nullStr(r.CNPJRaiz), ts(now), ts(now)); err != nil {
			return res, fmt.Errorf("insert snapshot %s %q: %w", source, r.Key, err)
		}
	}
	for k := range cur {
		if seen[k] {
			continue
		}
		up, err := tx.ExecContext(ctx, `UPDATE cad_snapshot_rows SET removed_at = ?
			WHERE source = ? AND row_key = ? AND version_status = 'current' AND removed_at IS NULL`, ts(now), source, k)
		if err != nil {
			return res, err
		}
		if n, _ := up.RowsAffected(); n > 0 {
			res.Removed++
		}
	}
	return res, nil
}
