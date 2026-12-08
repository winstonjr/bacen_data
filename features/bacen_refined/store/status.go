package store

import (
	"context"
	"database/sql"
	"errors"

	"bacen/features/bacen_refined/port/output"
)

// LabelCounts implements output.StatusReader.
func (s *Store) LabelCounts(ctx context.Context) ([]output.LabelCount, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT evento, COUNT(*), SUM(polaridade = 'adverso') FROM ref_labels
GROUP BY evento ORDER BY COUNT(*) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.LabelCount
	for rows.Next() {
		var c output.LabelCount
		if err := rows.Scan(&c.Evento, &c.Docs, &c.Adverse); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// TemaCounts implements output.StatusReader.
func (s *Store) TemaCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT COALESCE(tema, ''), COUNT(*) FROM ref_documents GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var t string
		var n int
		if err := rows.Scan(&t, &n); err != nil {
			return nil, err
		}
		out[t] = n
	}
	return out, rows.Err()
}

// QueueCounts implements output.StatusReader.
func (s *Store) QueueCounts(ctx context.Context) ([]output.ReasonCount, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT reason, COUNT(*) FROM ref_review_queue GROUP BY reason ORDER BY 2 DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.ReasonCount
	for rows.Next() {
		var c output.ReasonCount
		if err := rows.Scan(&c.Reason, &c.Docs); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const labelCols = `l.doc_key, COALESCE(d.tipo, ''), COALESCE(d.numero, ''), d.data, l.evento, COALESCE(l.estagio, ''),
  l.polaridade, l.source, COALESCE(l.span, ''), l.confianca`

func scanLabels(rows *sql.Rows) ([]output.DocLabel, error) {
	defer rows.Close()
	var out []output.DocLabel
	for rows.Next() {
		var l output.DocLabel
		if err := rows.Scan(&l.DocKey, &l.Tipo, &l.Numero, &l.Data, &l.Evento, &l.Estagio, &l.Polaridade, &l.Source,
			&l.Span, &l.Confianca); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// institutions lists a document's institutions. Names are fetched with an IN
// filter: a join on the cad_instituicao view would scan it (~75 ms a row).
func (s *Store) institutions(ctx context.Context, key string) ([]output.MentionRow, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT cnpj_raiz, how, source FROM ref_mentions WHERE doc_key = ?
ORDER BY source, cnpj_raiz`, key)
	if err != nil {
		return nil, err
	}
	var out []output.MentionRow
	var roots []string
	for rows.Next() {
		var m output.MentionRow
		if err := rows.Scan(&m.Raiz, &m.How, &m.Source); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, m)
		roots = append(roots, m.Raiz)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(roots) == 0 {
		return out, err
	}
	ph, args := placeholders(roots)
	nrows, err := s.r.QueryContext(ctx, `SELECT cnpj_raiz, COALESCE(nome, '') FROM cad_instituicao WHERE cnpj_raiz IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer nrows.Close()
	names := map[string]string{}
	for nrows.Next() {
		var r, n string
		if err := nrows.Scan(&r, &n); err != nil {
			return nil, err
		}
		names[r] = n
	}
	for i := range out {
		out[i].Nome = names[out[i].Raiz]
	}
	return out, nrows.Err()
}

// Samples implements output.StatusReader: the latest documents with a label.
func (s *Store) Samples(ctx context.Context, evento string, limit int) ([]output.DocLabel, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+labelCols+` FROM ref_labels l JOIN ref_documents d ON d.doc_key = l.doc_key
WHERE l.evento = ? ORDER BY d.data DESC, d.doc_key DESC LIMIT ?`, evento, limit)
	if err != nil {
		return nil, err
	}
	out, err := scanLabels(rows)
	if err != nil {
		return nil, err
	}
	for i := range out {
		ms, err := s.institutions(ctx, out[i].DocKey)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			out[i].Institutions = append(out[i].Institutions, m.Raiz+" "+m.Nome)
		}
	}
	return out, nil
}

// Doc implements output.StatusReader.
func (s *Store) Doc(ctx context.Context, key string) (output.DocDetail, bool, error) {
	var d output.DocDetail
	var tema, review sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT doc_key, feed, doc_id, COALESCE(tipo, ''), COALESCE(numero, ''), data, tema,
  rules_version, (SELECT reason FROM ref_review_queue q WHERE q.doc_key = ref_documents.doc_key)
FROM ref_documents WHERE doc_key = ?`, key).Scan(&d.DocKey, &d.Feed, &d.ID, &d.Tipo, &d.Numero, &d.Data, &tema,
		&d.RulesVersion, &review)
	if errors.Is(err, sql.ErrNoRows) {
		return d, false, nil
	}
	if err != nil {
		return d, false, err
	}
	d.Tema, d.Review = tema.String, review.String
	rows, err := s.r.QueryContext(ctx, `SELECT `+labelCols+` FROM ref_labels l JOIN ref_documents d ON d.doc_key = l.doc_key
WHERE l.doc_key = ? ORDER BY l.source, l.span_start`, key)
	if err != nil {
		return d, true, err
	}
	if d.Labels, err = scanLabels(rows); err != nil {
		return d, true, err
	}
	if d.Mentions, err = s.institutions(ctx, key); err != nil {
		return d, true, err
	}
	prow, err := s.r.QueryContext(ctx, `SELECT processo FROM ref_processos WHERE doc_key = ? ORDER BY processo`, key)
	if err != nil {
		return d, true, err
	}
	defer prow.Close()
	for prow.Next() {
		var p string
		if err := prow.Scan(&p); err != nil {
			return d, true, err
		}
		d.Processos = append(d.Processos, p)
	}
	return d, true, prow.Err()
}

// DocKeyByNumber implements output.StatusReader.
func (s *Store) DocKeyByNumber(ctx context.Context, tipo, numero string) (string, bool, error) {
	var k string
	err := s.r.QueryRowContext(ctx, `SELECT doc_key FROM ref_documents WHERE tipo = ? COLLATE NOCASE AND numero = ?
ORDER BY data DESC LIMIT 1`, tipo, numero).Scan(&k)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return k, err == nil, err
}
