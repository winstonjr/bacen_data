package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/output"
)

const stateName = "documents"

// SourcesReady implements output.IndexRepo.
func (s *Store) SourcesReady(ctx context.Context) (bool, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'view'
AND name IN ('ft_documentos', 'rss_publicacoes', 'cad_instituicao', 'dou_eventos')`).Scan(&n)
	return n == 4, err
}

// IndexState implements output.IndexRepo.
func (s *Store) IndexState(ctx context.Context) (output.IndexState, bool, error) {
	var st output.IndexState
	var last, lastErr sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT version, last_run_at, docs, mentions, names, last_error
FROM app_index_state WHERE name = ?`, stateName).Scan(&st.Version, &last, &st.Docs, &st.Mentions, &st.Names, &lastErr)
	if errors.Is(err, sql.ErrNoRows) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	st.LastRunAt = parseTS(last.String)
	st.LastError = lastErr.String
	return st, true, nil
}

// LastIndexedAt implements output.IndexHealthReader.
func (s *Store) LastIndexedAt(ctx context.Context) (time.Time, error) {
	var last sql.NullString
	if err := s.r.QueryRowContext(ctx, `SELECT MAX(indexed_at) FROM app_docs`).Scan(&last); err != nil {
		return time.Time{}, err
	}
	return parseTS(last.String), nil
}

// SaveIndexState implements output.IndexRepo.
func (s *Store) SaveIndexState(ctx context.Context, st output.IndexState) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO app_index_state (name, version, last_run_at, docs, mentions, names, last_error)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (name) DO UPDATE SET version = excluded.version, last_run_at = excluded.last_run_at, docs = excluded.docs,
  mentions = excluded.mentions, names = excluded.names, last_error = excluded.last_error`,
		stateName, st.Version, ts(st.LastRunAt), st.Docs, st.Mentions, st.Names, nullIfEmpty(st.LastError))
	return err
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ResetIndex implements output.IndexRepo: empties both indexes (version bump).
func (s *Store) ResetIndex(ctx context.Context) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{`DELETE FROM app_mentions`, `DELETE FROM app_search`, `DELETE FROM app_docs`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SourceHashes implements output.IndexRepo.
func (s *Store) SourceHashes(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	for _, q := range []string{
		`SELECT feed || ':' || id, content_hash FROM ft_documentos WHERE feed IS NOT NULL`,
		`SELECT feed || ':' || item_key, content_hash FROM rss_publicacoes WHERE feed IS NOT NULL`,
	} {
		if err := scanPairs(ctx, s.r, q, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// IndexedHashes implements output.IndexRepo.
func (s *Store) IndexedHashes(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	return out, scanPairs(ctx, s.r, `SELECT doc_key, content_hash FROM app_docs`, out)
}

func scanPairs(ctx context.Context, db *sql.DB, q string, out map[string]string) error {
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v sql.NullString
		if err := rows.Scan(&k, &v); err != nil {
			return err
		}
		out[k] = v.String
	}
	return rows.Err()
}

// SourceDocs implements output.IndexRepo: the full rows of the given keys.
func (s *Store) SourceDocs(ctx context.Context, keys []string) ([]output.SourceDoc, error) {
	byFeed := map[string][]string{}
	for _, k := range keys {
		feed, id, ok := strings.Cut(k, ":")
		if ok {
			byFeed[feed] = append(byFeed[feed], id)
		}
	}
	var out []output.SourceDoc
	for feed, ids := range byFeed {
		ph, args := placeholders(ids)
		args = append([]any{feed}, args...)
		var q string
		rss := feed != "normativos" && feed != "atosecomunicados"
		if rss {
			q = `SELECT feed, item_key, '', '', title, published_at, '', '', link, 0, 0, 0, NULL, content_hash
FROM rss_publicacoes WHERE feed = ? AND item_key IN (` + ph + `)`
		} else {
			q = `SELECT feed, id, tipo, numero, titulo, data, assunto, texto, link, revogado, cancelado, has_pdf, pdf_url, content_hash
FROM ft_documentos WHERE feed = ? AND id IN (` + ph + `)`
		}
		rows, err := s.r.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var d output.SourceDoc
			var tipo, numero, titulo, data, assunto, texto, link, pdfURL, hash sql.NullString
			var rev, canc, pdf sql.NullInt64
			if err := rows.Scan(&d.Feed, &d.ID, &tipo, &numero, &titulo, &data, &assunto, &texto, &link, &rev, &canc, &pdf, &pdfURL, &hash); err != nil {
				rows.Close()
				return nil, err
			}
			d.Key = d.Feed + ":" + d.ID
			d.Tipo, d.Numero, d.Titulo, d.Data = tipo.String, numero.String, titulo.String, data.String
			d.Assunto, d.Texto, d.Link, d.ContentHash, d.PDFURL = assunto.String, texto.String, link.String, hash.String, pdfURL.String
			d.Revogado, d.Cancelado, d.HasPDF, d.RSS = rev.Int64 == 1, canc.Int64 == 1, pdf.Int64 == 1, rss
			out = append(out, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RegistryNames implements output.IndexRepo: current and old names.
func (s *Store) RegistryNames(ctx context.Context) ([]domain.NameEntry, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT cnpj_raiz, nome, 1 FROM cad_instituicao WHERE nome IS NOT NULL
UNION SELECT cnpj_raiz, nome, 0 FROM cad_nome_historico WHERE nome IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.NameEntry
	for rows.Next() {
		var e domain.NameEntry
		if err := rows.Scan(&e.Raiz, &e.Name, &e.Current); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// KnownRoots implements output.IndexRepo.
func (s *Store) KnownRoots(ctx context.Context) (map[string]bool, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT cnpj_raiz FROM cad_instituicao`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		out[r] = true
	}
	return out, rows.Err()
}

// SaveDocs implements output.IndexRepo: one short transaction per batch.
func (s *Store) SaveDocs(ctx context.Context, docs []output.IndexedDoc, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, d := range docs {
		if err := deleteDoc(ctx, tx, d.Key); err != nil {
			return err
		}
		day := d.PublishedAt.In(domain.BRT).Format("2006-01-02")
		res, err := tx.ExecContext(ctx, `INSERT INTO app_docs (doc_key, kind, feed, doc_id, tipo, numero, titulo, ementa,
  published_at, day, link, revogado, cancelado, has_pdf, pdf_url, content_hash, indexed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			d.Key, d.Kind, d.Feed, d.ID, d.Tipo, d.Numero, d.Titulo, d.Ementa, ts(d.PublishedAt), day, d.Link,
			boolInt(d.Revogado), boolInt(d.Cancelado), boolInt(d.HasPDF), nullIfEmpty(d.PDFURL), d.ContentHash, ts(now))
		if err != nil {
			return err
		}
		rowid, err := res.LastInsertId()
		if err != nil {
			return err
		}
		// app_search rows share the rowid of their app_docs row, so lookups
		// and deletes never scan the FTS table.
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_search (rowid, doc_key, titulo, ementa, texto) VALUES (?, ?, ?, ?, ?)`,
			rowid, d.Key, d.Titulo, d.Ementa, d.Texto); err != nil {
			return err
		}
		for _, m := range d.Mentions {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_mentions (doc_key, cnpj_raiz, how) VALUES (?, ?, ?)`,
				d.Key, m.Raiz, m.How); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func deleteDoc(ctx context.Context, tx *sql.Tx, key string) error {
	for _, q := range []string{`DELETE FROM app_mentions WHERE doc_key = ?`,
		`DELETE FROM app_search WHERE rowid = (SELECT rowid FROM app_docs WHERE doc_key = ?)`,
		`DELETE FROM app_docs WHERE doc_key = ?`} {
		if _, err := tx.ExecContext(ctx, q, key); err != nil {
			return err
		}
	}
	return nil
}

// DeleteDocs implements output.IndexRepo (documents no longer current).
func (s *Store) DeleteDocs(ctx context.Context, keys []string) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, k := range keys {
		if err := deleteDoc(ctx, tx, k); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CountIndex implements output.IndexRepo.
func (s *Store) CountIndex(ctx context.Context) (int, int, error) {
	var d, m int
	err := s.r.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM app_docs), (SELECT COUNT(*) FROM app_mentions)`).Scan(&d, &m)
	return d, m, err
}
