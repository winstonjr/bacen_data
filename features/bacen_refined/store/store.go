// Package store implements the bacen_refined persistence ports on SQLite. It
// shares raw_bc_rss.db with the raw features, reads only their views
// (ft_documentos, cad_instituicao, cad_nome_historico, dou_eventos) and writes
// only ref_* tables (R16).
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"strings"
	"time"

	"bacen/features/bacen_refined/domain"
	"bacen/features/bacen_refined/port/output"
	"bacen/features/shared/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Namespace is this feature's key in schema_migrations.
const Namespace = "bacen_refined"

// Feed is the only source feed of this slice.
const Feed = "atosecomunicados"

const stateName = Feed

// Store implements the bacen_refined ports.
type Store struct {
	w *sql.DB
	r *sql.DB
}

// New wraps an opened database. Call Migrate before use.
func New(db *sqlite.DB) *Store { return &Store{w: db.Write, r: db.Read} }

// Migrate applies this feature's migrations.
func (s *Store) Migrate(ctx context.Context) error {
	return sqlite.Migrate(ctx, s.w, Namespace, migrations, "migrations")
}

func ts(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

func placeholders(vals []string) (string, []any) {
	args := make([]any, len(vals))
	for i, v := range vals {
		args[i] = v
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(vals)), ","), args
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// SourcesReady implements output.Repo.
func (s *Store) SourcesReady(ctx context.Context) (bool, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'view'
AND name IN ('ft_documentos', 'cad_instituicao', 'cad_nome_historico')`).Scan(&n)
	return n == 3, err
}

// State implements output.Repo and output.StatusReader.
func (s *Store) State(ctx context.Context) (output.State, bool, error) {
	var st output.State
	var last, lastErr sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT rules_version, last_run_at, docs, labels, queued, last_error
FROM ref_state WHERE name = ?`, stateName).Scan(&st.RulesVersion, &last, &st.Docs, &st.Labels, &st.Queued, &lastErr)
	if errors.Is(err, sql.ErrNoRows) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	st.LastRunAt, _ = time.Parse(time.RFC3339, last.String)
	st.LastError = lastErr.String
	return st, true, nil
}

// LastClassifiedAt implements output.StatusReader.
func (s *Store) LastClassifiedAt(ctx context.Context) (time.Time, error) {
	var last sql.NullString
	if err := s.r.QueryRowContext(ctx, `SELECT MAX(classified_at) FROM ref_documents`).Scan(&last); err != nil {
		return time.Time{}, err
	}
	t, _ := time.Parse(time.RFC3339, last.String)
	return t, nil
}

// SaveState implements output.Repo.
func (s *Store) SaveState(ctx context.Context, st output.State) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO ref_state (name, rules_version, last_run_at, docs, labels, queued, last_error)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (name) DO UPDATE SET rules_version = excluded.rules_version, last_run_at = excluded.last_run_at,
  docs = excluded.docs, labels = excluded.labels, queued = excluded.queued, last_error = excluded.last_error`,
		stateName, st.RulesVersion, ts(st.LastRunAt), st.Docs, st.Labels, st.Queued, nullStr(st.LastError))
	return err
}

// SourceHashes implements output.Repo.
func (s *Store) SourceHashes(ctx context.Context) (map[string]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, content_hash FROM ft_documentos WHERE feed = ?`, Feed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id string
		var h sql.NullString
		if err := rows.Scan(&id, &h); err != nil {
			return nil, err
		}
		out[Feed+":"+id] = h.String
	}
	return out, rows.Err()
}

// StoredHashes implements output.Repo.
func (s *Store) StoredHashes(ctx context.Context) (map[string]output.Hash, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT doc_key, content_hash, rules_version FROM ref_documents`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]output.Hash{}
	for rows.Next() {
		var k string
		var h output.Hash
		if err := rows.Scan(&k, &h.ContentHash, &h.RulesVersion); err != nil {
			return nil, err
		}
		out[k] = h
	}
	return out, rows.Err()
}

// SourceDocs implements output.Repo.
func (s *Store) SourceDocs(ctx context.Context, keys []string) ([]output.SourceDoc, error) {
	ids := make([]string, 0, len(keys))
	for _, k := range keys {
		if id, ok := strings.CutPrefix(k, Feed+":"); ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	ph, args := placeholders(ids)
	args = append([]any{Feed}, args...)
	rows, err := s.r.QueryContext(ctx, `SELECT feed, id, COALESCE(tipo, ''), COALESCE(numero, ''), COALESCE(titulo, ''),
  COALESCE(assunto, ''), COALESCE(texto, ''), COALESCE(data, ''), COALESCE(content_hash, '')
FROM ft_documentos WHERE feed = ? AND id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.SourceDoc
	for rows.Next() {
		var d output.SourceDoc
		if err := rows.Scan(&d.Feed, &d.ID, &d.Tipo, &d.Numero, &d.Titulo, &d.Ementa, &d.Texto, &d.Data, &d.ContentHash); err != nil {
			return nil, err
		}
		d.Key = d.Feed + ":" + d.ID
		out = append(out, d)
	}
	return out, rows.Err()
}

// RegistryNames implements output.Repo.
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

// KnownRoots implements output.Repo.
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

func deleteDoc(ctx context.Context, tx *sql.Tx, key string) error {
	for _, q := range []string{`DELETE FROM ref_labels WHERE doc_key = ?`, `DELETE FROM ref_mentions WHERE doc_key = ?`,
		`DELETE FROM ref_processos WHERE doc_key = ?`, `DELETE FROM ref_review_queue WHERE doc_key = ?`,
		`DELETE FROM ref_documents WHERE doc_key = ?`} {
		if _, err := tx.ExecContext(ctx, q, key); err != nil {
			return err
		}
	}
	return nil
}

// SaveClassified implements output.Repo: one transaction per batch.
func (s *Store) SaveClassified(ctx context.Context, docs []output.Classified, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	ver := domain.ExtractorVersion()
	for _, d := range docs {
		if err := deleteDoc(ctx, tx, d.Key); err != nil {
			return err
		}
		r := d.Result
		if _, err := tx.ExecContext(ctx, `INSERT INTO ref_documents (doc_key, feed, doc_id, tipo, numero, data, tema,
  content_hash, rules_version, classified_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			d.Key, d.Feed, d.ID, nullStr(d.Tipo), nullStr(d.Numero), d.Day, nullStr(r.Tema), d.ContentHash,
			domain.RulesVersion, ts(now)); err != nil {
			return err
		}
		for _, l := range r.Labels {
			if _, err := tx.ExecContext(ctx, `INSERT INTO ref_labels (doc_key, evento, evento_pai, estagio, polaridade,
  confianca, source, span, span_start, span_end, extractor_version) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				d.Key, l.Evento, nullStr(l.Parent), nullStr(l.Stage), l.Polarity, l.Confidence, l.Source, nullStr(l.Span),
				l.SpanStart, l.SpanEnd, ver); err != nil {
				return err
			}
		}
		for _, m := range r.Mentions {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO ref_mentions (doc_key, cnpj_raiz, how, source) VALUES (?, ?, ?, ?)`,
				d.Key, m.Raiz, m.How, m.Source); err != nil {
				return err
			}
		}
		for _, p := range r.Processos {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO ref_processos (doc_key, processo) VALUES (?, ?)`, d.Key, p); err != nil {
				return err
			}
		}
		if r.Review != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO ref_review_queue (doc_key, reason, queued_at) VALUES (?, ?, ?)`,
				d.Key, r.Review, ts(now)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// DeleteDocs implements output.Repo.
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

// Counts implements output.Repo.
func (s *Store) Counts(ctx context.Context) (int, int, int, error) {
	var d, l, q int
	err := s.r.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM ref_documents), (SELECT COUNT(*) FROM ref_labels),
  (SELECT COUNT(*) FROM ref_review_queue)`).Scan(&d, &l, &q)
	return d, l, q, err
}
