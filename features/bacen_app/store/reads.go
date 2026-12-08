package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/output"
)

const docCols = `d.doc_key, d.kind, d.feed, d.doc_id, COALESCE(d.tipo, ''), COALESCE(d.numero, ''), COALESCE(d.titulo, ''),
  COALESCE(d.ementa, ''), COALESCE(d.link, ''), d.published_at, d.revogado, d.cancelado, d.has_pdf,
  COALESCE(d.pdf_url, '')`

// docQuery builds the FROM/WHERE of a document list.
func docQuery(f output.DocFilter) (string, []any) {
	var where []string
	var args []any
	from := `app_docs d`
	if f.FTS != "" {
		from = `app_search s JOIN app_docs d ON d.rowid = s.rowid`
		where = append(where, `app_search MATCH ?`)
		args = append(args, f.FTS)
	}
	if len(f.Kinds) > 0 {
		ph, a := placeholders(f.Kinds)
		where = append(where, `d.kind IN (`+ph+`)`)
		args = append(args, a...)
	}
	if len(f.Tipos) > 0 {
		ph, a := placeholders(f.Tipos)
		where = append(where, `d.tipo IN (`+ph+`)`)
		args = append(args, a...)
	}
	if f.OnlyActive {
		where = append(where, `d.revogado = 0 AND d.cancelado = 0`)
	}
	if len(f.Roots) > 0 {
		ph, a := placeholders(f.Roots)
		where = append(where, `d.doc_key IN (SELECT doc_key FROM app_mentions WHERE cnpj_raiz IN (`+ph+`))`)
		args = append(args, a...)
	}
	if !f.Since.IsZero() {
		where = append(where, `d.published_at >= ?`)
		args = append(args, ts(f.Since))
	}
	if f.Evento != "" {
		where = append(where, `d.doc_key IN (SELECT doc_key FROM ref_eventos WHERE fonte = 'ato_comunicado'
  AND (evento = ? OR evento_pai = ?))`)
		args = append(args, f.Evento, f.Evento)
	}
	if len(f.Keys) > 0 {
		ph, a := placeholders(f.Keys)
		where = append(where, `d.doc_key IN (`+ph+`)`)
		args = append(args, a...)
	}
	if !f.Until.IsZero() {
		where = append(where, `d.published_at < ?`)
		args = append(args, ts(f.Until))
	}
	if f.Day != "" {
		where = append(where, `d.day = ?`)
		args = append(args, f.Day)
	}
	q := " FROM " + from
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	return q, args
}

// Docs implements output.Reader.
func (s *Store) Docs(ctx context.Context, f output.DocFilter) ([]output.DocRow, error) {
	from, args := docQuery(f)
	cols := docCols + `, ''`
	order := ` ORDER BY d.published_at DESC, d.doc_key`
	if f.FTS != "" {
		cols = docCols + `, snippet(app_search, 3, '', '', '…', 24)`
		if f.Rank {
			order = ` ORDER BY bm25(app_search, 0, 10.0, 4.0, 1.0), d.published_at DESC`
		}
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	q := `SELECT ` + cols + from + order + ` LIMIT ? OFFSET ?`
	args = append(args, limit, f.Offset)
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanDocRows(rows, true)
}

func scanDocRows(rows *sql.Rows, snippet bool) ([]output.DocRow, error) {
	var out []output.DocRow
	for rows.Next() {
		var d output.DocRow
		var pub string
		dest := []any{&d.Key, &d.Kind, &d.Feed, &d.ID, &d.Tipo, &d.Numero, &d.Titulo, &d.Ementa, &d.Link, &pub,
			&d.Revogado, &d.Cancelado, &d.HasPDF, &d.PDFURL}
		if snippet {
			dest = append(dest, &d.Snippet)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		d.PublishedAt = parseTS(pub).In(domain.BRT)
		out = append(out, d)
	}
	return out, rows.Err()
}

// CountDocs implements output.Reader.
func (s *Store) CountDocs(ctx context.Context, f output.DocFilter) (int, error) {
	from, args := docQuery(f)
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*)`+from, args...).Scan(&n)
	return n, err
}

// Doc implements output.Reader: list metadata plus the full text as published.
func (s *Store) Doc(ctx context.Context, feed, id string) (output.DocFull, bool, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+docCols+` FROM app_docs d WHERE d.doc_key = ?`, feed+":"+id)
	if err != nil {
		return output.DocFull{}, false, err
	}
	list, err := scanDocRows(rows, false)
	rows.Close()
	if err != nil || len(list) == 0 {
		return output.DocFull{}, false, err
	}
	out := output.DocFull{DocRow: list[0]}
	var texto sql.NullString
	if feed == "normativos" || feed == "atosecomunicados" {
		err = s.r.QueryRowContext(ctx, `SELECT texto FROM ft_documentos WHERE feed = ? AND id = ?`, feed, id).Scan(&texto)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return out, true, err
		}
	}
	out.Texto = texto.String
	return out, true, nil
}

// DocByNumber implements output.Reader (search by type and number, A4).
func (s *Store) DocByNumber(ctx context.Context, tipo, numero string) ([]output.DocRow, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+docCols+` FROM app_docs d WHERE d.tipo = ? AND d.numero = ?
ORDER BY d.published_at DESC LIMIT 5`, tipo, numero)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanDocRows(rows, false)
}

// Mentions implements output.Reader.
func (s *Store) Mentions(ctx context.Context, docKeys []string) ([]output.MentionRow, error) {
	if len(docKeys) == 0 {
		return nil, nil
	}
	ph, args := placeholders(docKeys)
	// Names come from the service's cached registry; joining the
	// cad_instituicao view here would cost ~90 ms per page.
	rows, err := s.r.QueryContext(ctx, `SELECT m.doc_key, m.cnpj_raiz, m.how, ''
FROM app_mentions m WHERE m.doc_key IN (`+ph+`) ORDER BY m.doc_key, m.how, m.cnpj_raiz`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.MentionRow
	for rows.Next() {
		var m output.MentionRow
		if err := rows.Scan(&m.DocKey, &m.Raiz, &m.How, &m.Name); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// CountMentions implements output.Reader.
func (s *Store) CountMentions(ctx context.Context, raiz string) (int, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM app_mentions WHERE cnpj_raiz = ?`, raiz).Scan(&n)
	return n, err
}

func rootsWhere(col string, f output.EventFilter, where []string, args []any) ([]string, []any) {
	if !f.AllRoots {
		if len(f.Roots) == 0 {
			return append(where, "0"), args
		}
		ph, a := placeholders(f.Roots)
		where = append(where, col+` IN (`+ph+`)`)
		args = append(args, a...)
	}
	return where, args
}

// RegistryEvents implements output.Reader.
func (s *Store) RegistryEvents(ctx context.Context, f output.EventFilter) ([]output.RegistryEvent, error) {
	where, args := rootsWhere("e.cnpj_raiz", f, nil, nil)
	if !f.Since.IsZero() {
		where = append(where, `e.event_date >= ?`)
		args = append(args, f.Since.In(domain.BRT).Format("2006-01-02"))
	}
	// The registry name is resolved by the service (cached); the Crédito do
	// Trabalhador name is the fallback for institutions outside the registry.
	q := `SELECT e.id, e.cnpj_raiz, COALESCE((SELECT c.nome FROM cad_credito_trabalhador_current c
    WHERE c.cnpj_raiz = e.cnpj_raiz LIMIT 1), e.cnpj_raiz), e.evento, COALESCE(e.event_date, ''), COALESCE(e.detail_json, ''), e.fonte
FROM cad_eventos e`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	q += ` ORDER BY e.event_date DESC, e.id DESC`
	if f.Limit > 0 {
		q += ` LIMIT ?`
		args = append(args, f.Limit)
	}
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.RegistryEvent
	for rows.Next() {
		var e output.RegistryEvent
		if err := rows.Scan(&e.ID, &e.Raiz, &e.Name, &e.Evento, &e.Date, &e.Detail, &e.Fonte); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// DOUEvents implements output.Reader: every row of the newest f.Limit
// decisions matching the filter (a decision matches when one of its tipos is
// in f.Tipos).
func (s *Store) DOUEvents(ctx context.Context, f output.EventFilter) ([]domain.DOURow, error) {
	where, args := rootsWhere("cnpj_raiz", f, nil, nil)
	if len(f.Tipos) > 0 {
		ph, a := placeholders(f.Tipos)
		where = append(where, `tipo IN (`+ph+`)`)
		args = append(args, a...)
	}
	if !f.Since.IsZero() {
		where = append(where, `data_publicacao >= ?`)
		args = append(args, f.Since.In(domain.BRT).Format("2006-01-02"))
	}
	k := `SELECT DISTINCT page_id, ordem, data_publicacao FROM dou_eventos`
	if len(where) > 0 {
		k += ` WHERE ` + strings.Join(where, " AND ")
	}
	k += ` ORDER BY data_publicacao DESC, page_id DESC, ordem`
	if f.Limit > 0 {
		k += ` LIMIT ?`
		args = append(args, f.Limit)
	}
	q := `WITH k AS (` + k + `)
SELECT e.page_id, e.ordem, COALESCE(e.cnpj_raiz, ''), COALESCE(e.tipo, ''), COALESCE(e.data_decisao, ''),
  e.data_publicacao, e.capital_de, e.capital_para, COALESCE(e.processo, ''), COALESCE(e.instituicao, ''),
  COALESCE(e.orgao, ''), COALESCE(e.assunto, ''), COALESCE(e.link, ''), COALESCE(e.flags, '')
FROM dou_eventos e JOIN k ON k.page_id = e.page_id AND k.ordem = e.ordem
ORDER BY e.data_publicacao DESC, e.page_id DESC, e.ordem`
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DOURow
	for rows.Next() {
		var r domain.DOURow
		var de, para sql.NullFloat64
		if err := rows.Scan(&r.PageID, &r.Ordem, &r.CNPJRaiz, &r.Tipo, &r.DataDecisao, &r.DataPublicacao, &de, &para,
			&r.Processo, &r.Instituicao, &r.Orgao, &r.Assunto, &r.Link, &r.Flags); err != nil {
			return nil, err
		}
		if de.Valid {
			v := de.Float64
			r.CapitalDe = &v
		}
		if para.Valid {
			v := para.Float64
			r.CapitalPara = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LastDocDay implements output.Reader.
func (s *Store) LastDocDay(ctx context.Context, kinds []string) (string, error) {
	ph, args := placeholders(kinds)
	var d sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT MAX(day) FROM app_docs WHERE kind IN (`+ph+`)`, args...).Scan(&d)
	return d.String, err
}

// LatestCT implements output.Reader: when the Crédito do Trabalhador list was
// last seen and how many institutions it has.
func (s *Store) LatestCT(ctx context.Context) (string, int, error) {
	var d sql.NullString
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT MAX(last_seen_at), COUNT(*) FROM cad_credito_trabalhador_current`).Scan(&d, &n)
	return d.String, n, err
}

// LatestUnicad implements output.Reader (YYYYMM).
func (s *Store) LatestUnicad(ctx context.Context) (string, error) {
	var d sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT MAX(unicad_ultimo_periodo) FROM cad_instituicao`).Scan(&d)
	return d.String, err
}

// AllInstitutions implements output.Reader.
func (s *Store) AllInstitutions(ctx context.Context) ([]output.Institution, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT i.cnpj_raiz, COALESCE(i.nome, ''), COALESCE(i.segmento, ''), COALESCE(i.sr, ''),
  i.em_funcionamento, COALESCE(i.situacao_ifdata, ''), COALESCE(i.unicad_primeiro_periodo, ''),
  COALESCE(i.unicad_ultimo_periodo, ''), i.credito_trabalhador, COALESCE(i.credito_trabalhador_desde, ''),
  COALESCE(b.n, 0)
FROM cad_instituicao i
LEFT JOIN (SELECT provedor_cnpj_raiz AS raiz, COUNT(*) AS n FROM cad_baas_current WHERE data_fim IS NULL
           GROUP BY provedor_cnpj_raiz) b ON b.raiz = i.cnpj_raiz`)
	if err != nil {
		return nil, err
	}
	var out []output.Institution
	idx := map[string]int{}
	for rows.Next() {
		var in output.Institution
		var em, ct sql.NullInt64
		if err := rows.Scan(&in.Raiz, &in.Nome, &in.Segmento, &in.Porte, &em, &in.SituacaoIFData, &in.UnicadPrimeiro,
			&in.UnicadUltimo, &ct, &in.CTDesde, &in.BaaSClients); err != nil {
			rows.Close()
			return nil, err
		}
		in.EmFuncionamento, in.CreditoTrabalhador = em.Int64 == 1, ct.Int64 == 1
		idx[in.Raiz] = len(out)
		out = append(out, in)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// City/UF: the latest Unicad row, else the latest IF.data quarter.
	for _, q := range []string{
		`SELECT cnpj_raiz, COALESCE(municipio, ''), COALESCE(uf, ''), MAX(period) FROM cad_ifdata_current
WHERE cnpj_raiz IS NOT NULL GROUP BY cnpj_raiz`,
		`SELECT cnpj_raiz, COALESCE(municipio, ''), COALESCE(uf, ''), MAX(period) FROM cad_unicad_sedes_current
WHERE cnpj_raiz IS NOT NULL GROUP BY cnpj_raiz`,
	} {
		rows, err := s.r.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var raiz, mun, uf string
			var period sql.NullString
			if err := rows.Scan(&raiz, &mun, &uf, &period); err != nil {
				rows.Close()
				return nil, err
			}
			if i, ok := idx[raiz]; ok && mun != "" {
				out[i].Municipio, out[i].UF = mun, uf
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Names implements output.Reader.
func (s *Store) Names(ctx context.Context, raiz string) ([]output.NameRow, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT nome, fonte, COALESCE(primeiro_periodo, ''), COALESCE(ultimo_periodo, '')
FROM cad_nome_historico WHERE cnpj_raiz = ? ORDER BY primeiro_periodo, fonte`, raiz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.NameRow
	for rows.Next() {
		var n output.NameRow
		if err := rows.Scan(&n.Nome, &n.Fonte, &n.Primeiro, &n.Ultimo); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// BaaSClients implements output.Reader (current clients first).
func (s *Store) BaaSClients(ctx context.Context, raiz string) ([]output.BaaSClient, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT COALESCE(cliente_cnpj_raiz, ''), COALESCE(cliente_nome, ''),
  COALESCE(data_inicio, ''), COALESCE(data_fim, '')
FROM cad_baas_current WHERE provedor_cnpj_raiz = ? ORDER BY data_fim IS NOT NULL, cliente_nome`, raiz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.BaaSClient
	for rows.Next() {
		var c output.BaaSClient
		if err := rows.Scan(&c.Raiz, &c.Nome, &c.Inicio, &c.Fim); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConglomeradoMembers implements output.ConglomeradoRepo: the members of the
// prudential conglomerado(s) the root belongs to in the latest Unicad month.
func (s *Store) ConglomeradoMembers(ctx context.Context, raiz string) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, `WITH last AS (SELECT MAX(period) AS p FROM cad_unicad_conglomerados_current),
c AS (SELECT DISTINCT conglomerado FROM cad_unicad_conglomerados_current, last
      WHERE period = last.p AND cnpj_raiz = ? AND tipo_conglomerado LIKE '%rudencial%')
SELECT DISTINCT m.cnpj_raiz FROM cad_unicad_conglomerados_current m, last
WHERE m.period = last.p AND m.conglomerado IN (SELECT conglomerado FROM c) AND m.cnpj_raiz IS NOT NULL
  AND m.tipo_conglomerado LIKE '%rudencial%' AND m.cnpj_raiz <> ?
ORDER BY m.cnpj_raiz`, raiz, raiz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// NormaTipos implements output.Reader: the norm types, most frequent first.
func (s *Store) NormaTipos(ctx context.Context) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT tipo FROM app_docs WHERE kind = ? AND tipo IS NOT NULL
GROUP BY tipo ORDER BY COUNT(*) DESC`, domain.KindNorma)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DocEvents implements output.Reader: the classified events of documents (one
// row per document and evento).
func (s *Store) DocEvents(ctx context.Context, docKeys []string) ([]output.EventRow, error) {
	if len(docKeys) == 0 {
		return nil, nil
	}
	ph, args := placeholders(docKeys)
	return s.eventRows(ctx, `SELECT fonte, doc_key, COALESCE(tipo, ''), COALESCE(numero, ''), data, evento,
  COALESCE(estagio, ''), polaridade, '' FROM ref_eventos WHERE doc_key IN (`+ph+`)
GROUP BY doc_key, evento ORDER BY doc_key, evento`, args...)
}

// Events implements output.Reader.
func (s *Store) Events(ctx context.Context, q output.EventQuery) ([]output.EventRow, error) {
	var where []string
	var args []any
	if len(q.Eventos) > 0 {
		var ors []string
		for _, e := range q.Eventos {
			if e == "ma" {
				ors = append(ors, `evento_pai = 'ma'`)
				continue
			}
			ors = append(ors, `evento = ?`)
			args = append(args, e)
		}
		where = append(where, "("+strings.Join(ors, " OR ")+")")
	}
	if q.Fonte != "" {
		where = append(where, `fonte = ?`)
		args = append(args, q.Fonte)
	}
	if q.Polaridade != "" {
		where = append(where, `polaridade = ?`)
		args = append(args, q.Polaridade)
	}
	if !q.AllRoots {
		if len(q.Roots) == 0 {
			return nil, nil
		}
		ph, a := placeholders(q.Roots)
		where = append(where, `cnpj_raiz IN (`+ph+`)`)
		args = append(args, a...)
	}
	if !q.Since.IsZero() {
		where = append(where, `data >= ?`)
		args = append(args, q.Since.In(domain.BRT).Format("2006-01-02"))
	}
	sqlq := `SELECT fonte, doc_key, COALESCE(tipo, ''), COALESCE(numero, ''), data, evento, COALESCE(estagio, ''),
  polaridade, COALESCE(cnpj_raiz, '') FROM ref_eventos`
	if len(where) > 0 {
		sqlq += ` WHERE ` + strings.Join(where, " AND ")
	}
	sqlq += ` ORDER BY data DESC, doc_key DESC`
	if q.Limit > 0 {
		sqlq += ` LIMIT ?`
		args = append(args, q.Limit)
	}
	return s.eventRows(ctx, sqlq, args...)
}

func (s *Store) eventRows(ctx context.Context, q string, args ...any) ([]output.EventRow, error) {
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.EventRow
	for rows.Next() {
		var e output.EventRow
		if err := rows.Scan(&e.Fonte, &e.DocKey, &e.Tipo, &e.Numero, &e.Data, &e.Evento, &e.Estagio, &e.Polaridade, &e.Raiz); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
