package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"bacen/features/bacen_fulltext/domain"
)

// DocumentosView is the read-only contract other slices (bacen_app) use for
// the full-text documents: one row per current document of every source.
// Título, data, assunto (ementa), texto and DOU come from the stored BCB JSON
// as published (assunto and texto are HTML; turning them into plain text is
// the reader's job). link is the bacen_rss item link; has_pdf says a current
// file is stored and pdf_url is its BCB address.
const DocumentosView = "ft_documentos"

// RebuildDocumentosView implements output.SourceRepo. It recreates
// ft_documentos over the given sources when its definition changed, in one
// transaction; the source tables must exist (EnsureTables, CheckFeedContract).
func (s *Store) RebuildDocumentosView(ctx context.Context, sources []domain.Source) error {
	var parts []string
	for _, src := range sources {
		feed, doc, file, err := tables(src)
		if err != nil {
			return fmt.Errorf("documentos view: %w", err)
		}
		parts = append(parts, fmt.Sprintf(`SELECT '%s' AS feed, d.item_key AS id, d.endpoint, d.tipo, d.numero,
       json_extract(d.raw, '$.Titulo') AS titulo, json_extract(d.raw, '$.Data') AS data,
       json_extract(d.raw, '$.Assunto') AS assunto, json_extract(d.raw, '$.Texto') AS texto,
       json_extract(d.raw, '$.DOU') AS dou, r.link, d.revogado, d.cancelado, d.has_text,
       EXISTS (SELECT 1 FROM %s f WHERE f.item_key = d.item_key AND f.version_status = 'current') AS has_pdf,
       (SELECT f.url FROM %s f WHERE f.item_key = d.item_key AND f.version_status = 'current' ORDER BY f.rowid LIMIT 1) AS pdf_url,
       d.content_hash, d.fetched_at
FROM %s d
LEFT JOIN %s r ON r.item_key = d.item_key AND r.version_status = 'current'
WHERE d.version_status = 'current'`, src.FeedSlug, file, file, doc, feed))
	}
	if len(parts) == 0 {
		parts = []string{`SELECT NULL AS feed, NULL AS id, NULL AS endpoint, NULL AS tipo, NULL AS numero, NULL AS titulo,
       NULL AS data, NULL AS assunto, NULL AS texto, NULL AS dou, NULL AS link, NULL AS revogado, NULL AS cancelado,
       NULL AS has_text, NULL AS has_pdf, NULL AS pdf_url, NULL AS content_hash, NULL AS fetched_at WHERE 0`}
	}
	ddl := "CREATE VIEW " + DocumentosView + " AS\n" + strings.Join(parts, "\nUNION ALL\n")

	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var cur string
	err = tx.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE type = 'view' AND name = ?`, DocumentosView).Scan(&cur)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	case cur == ddl:
		return nil
	default:
		if _, err := tx.ExecContext(ctx, "DROP VIEW "+DocumentosView); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, ddl); err != nil {
		return err
	}
	return tx.Commit()
}
