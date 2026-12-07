package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// PublicacoesView is the read-only contract other slices (bacen_app) use for
// the publication feeds. It unions the current rows of every publication feed
// table that exists, except the feeds whose documents bacen_fulltext exposes
// through ft_documentos.
const PublicacoesView = "rss_publicacoes"

// fulltextFeeds are covered by bacen_fulltext's ft_documentos view.
var fulltextFeeds = map[string]bool{"atosecomunicados": true, "normativos": true}

// RebuildPublicacoesView implements output.FeedTables. It recreates
// rss_publicacoes when the set of publication tables changed, in one
// transaction, and does nothing otherwise. With no table yet the view is
// empty but queryable.
func (s *Store) RebuildPublicacoesView(ctx context.Context) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT f.slug, f.table_name FROM feeds f
		JOIN sqlite_master m ON m.type = 'table' AND m.name = f.table_name
		WHERE f.kind = 'publication' ORDER BY f.slug`)
	if err != nil {
		return err
	}
	var parts []string
	for rows.Next() {
		var slug, table string
		if err := rows.Scan(&slug, &table); err != nil {
			rows.Close()
			return err
		}
		if fulltextFeeds[slug] {
			continue
		}
		q, err := quoted(table)
		if err != nil {
			rows.Close()
			return fmt.Errorf("publicacoes view: %w", err)
		}
		parts = append(parts, fmt.Sprintf(`SELECT '%s' AS feed, item_key, content_hash, title, link, published_at,
       raw_format, raw, fetched_at FROM %s WHERE version_status = 'current'`, slug, q))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(parts) == 0 {
		parts = []string{`SELECT NULL AS feed, NULL AS item_key, NULL AS content_hash, NULL AS title, NULL AS link,
       NULL AS published_at, NULL AS raw_format, NULL AS raw, NULL AS fetched_at WHERE 0`}
	}
	ddl := "CREATE VIEW " + PublicacoesView + " AS\n" + strings.Join(parts, "\nUNION ALL\n")

	var cur string
	err = tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'view' AND name = ?`, PublicacoesView).Scan(&cur)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	case cur == ddl:
		return nil
	default:
		if _, err := tx.ExecContext(ctx, "DROP VIEW "+PublicacoesView); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, ddl); err != nil {
		return err
	}
	return tx.Commit()
}
