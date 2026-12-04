package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

// ApplyBatch implements output.ItemRepo. Everything happens in one IMMEDIATE
// transaction on the single writer connection.
func (s *Store) ApplyBatch(ctx context.Context, f domain.Feed, src domain.Source, runID string,
	hashCompatible bool, now time.Time, items []domain.Candidate) ([]output.Applied, error) {

	t, err := quoted(f.TableName)
	if err != nil {
		return nil, err
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	out := make([]output.Applied, 0, len(items))
	for _, c := range items {
		if c.Key == "" {
			return nil, fmt.Errorf("apply %s: candidate without key (entry %q)", f.Slug, c.EntryID)
		}
		hash := c.Hash(f.Kind)

		var cur *domain.StoredVersion
		var curHash, curSrc string
		err := tx.QueryRowContext(ctx,
			`SELECT content_hash, source FROM `+t+` WHERE item_key = ? AND version_status = 'current'`, string(c.Key),
		).Scan(&curHash, &curSrc)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return nil, err
		default:
			cur = &domain.StoredVersion{Hash: domain.ContentHash(curHash), Source: domain.Source(curSrc)}
		}

		var same int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM `+t+` WHERE item_key = ? AND content_hash = ?`, string(c.Key), string(hash),
		).Scan(&same); err != nil {
			return nil, err
		}

		dec := domain.Decide(src, hash, cur, same > 0, hashCompatible)
		switch dec {
		case domain.DecisionInsert:
			err = insertItem(ctx, tx, t, c, hash, src, runID, now)
		case domain.DecisionNewVersion:
			if err = deprecateCurrent(ctx, tx, t, c.Key, hash, now); err == nil {
				err = insertItem(ctx, tx, t, c, hash, src, runID, now)
			}
		case domain.DecisionRestore:
			if cur != nil {
				err = deprecateCurrent(ctx, tx, t, c.Key, hash, now)
			}
			if err == nil {
				_, err = tx.ExecContext(ctx, `UPDATE `+t+` SET version_status = 'current', deprecated_at = NULL,
					superseded_by = NULL WHERE item_key = ? AND content_hash = ?`, string(c.Key), string(hash))
			}
		case domain.DecisionSkip, domain.DecisionCrossSourceMismatch:
		}
		if err != nil {
			return nil, fmt.Errorf("apply %s/%s (%s): %w", f.Slug, c.Key, dec, err)
		}
		out = append(out, output.Applied{Key: c.Key, Title: c.Title, Decision: dec})
	}
	return out, tx.Commit()
}

func deprecateCurrent(ctx context.Context, tx *sql.Tx, t string, key domain.ItemKey, by domain.ContentHash, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE `+t+` SET version_status = 'deprecated', deprecated_at = ?, superseded_by = ?
		WHERE item_key = ? AND version_status = 'current'`, ts(now), string(by), string(key))
	return err
}

func insertItem(ctx context.Context, tx *sql.Tx, t string, c domain.Candidate, hash domain.ContentHash,
	src domain.Source, runID string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO `+t+`(item_key, content_hash, source, sync_run_id, entry_id, title, link,
		published_at, published_raw, raw_format, raw, fetched_at, version_status)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?, 'current')`,
		string(c.Key), string(hash), string(src), runID, nullStr(c.EntryID), c.Title, nullStr(c.Link),
		ts(c.PublishedAt), nullStr(c.PublishedRaw), string(c.RawFormat), c.Raw, ts(now))
	return err
}

// KnownKeys implements output.ItemRepo.
func (s *Store) KnownKeys(ctx context.Context, f domain.Feed, keys []domain.ItemKey) (map[domain.ItemKey]bool, error) {
	t, err := quoted(f.TableName)
	if err != nil {
		return nil, err
	}
	out := map[domain.ItemKey]bool{}
	const chunk = 500
	for i := 0; i < len(keys); i += chunk {
		part := keys[i:min(i+chunk, len(keys))]
		args := make([]any, len(part))
		for j, k := range part {
			args[j] = string(k)
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		rows, err := s.r.QueryContext(ctx, `SELECT DISTINCT item_key FROM `+t+` WHERE item_key IN (`+ph+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				rows.Close()
				return nil, err
			}
			out[domain.ItemKey(k)] = true
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// CountCurrent implements output.ItemRepo.
func (s *Store) CountCurrent(ctx context.Context, f domain.Feed) (int, error) {
	t, err := quoted(f.TableName)
	if err != nil {
		return 0, err
	}
	var n int
	err = s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+t+` WHERE version_status = 'current'`).Scan(&n)
	return n, err
}
