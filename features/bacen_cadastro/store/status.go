package store

import (
	"context"
	"database/sql"
	"errors"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// SourceStatuses implements output.StatusReader (K29): cad_state counts per
// source and status, the latest done period and the stored row count.
func (s *Store) SourceStatuses(ctx context.Context) ([]output.SourceStatus, error) {
	sources, err := s.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]output.SourceStatus, len(sources))
	idx := map[string]int{}
	for i, src := range sources {
		out[i] = output.SourceStatus{Source: src, ByStatus: map[string]int{}}
		idx[src.Name] = i
	}
	rows, err := s.r.QueryContext(ctx, `SELECT source, status, COUNT(*), COALESCE(SUM(rows), 0),
		MAX(CASE WHEN status = 'done' THEN period END), MAX(fetched_at)
		FROM cad_state GROUP BY source, status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var source, status string
		var n, nrows int
		var latest, fetched sql.NullString
		if err := rows.Scan(&source, &status, &n, &nrows, &latest, &fetched); err != nil {
			return nil, err
		}
		i, ok := idx[source]
		if !ok {
			continue
		}
		st := &out[i]
		st.ByStatus[status] = n
		st.Rows += nrows
		if latest.String > st.LatestDone {
			st.LatestDone = latest.String
		}
		if t := parseTS(fetched); t.After(st.LastFetched) {
			st.LastFetched = t
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if i, ok := idx[domain.SourceCTrab]; ok {
		if err := s.ctrabStatus(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ctrabStatus replaces the cad_state sums, which add up every Wayback capture,
// with the current rows, the newest page date and the unresolved names.
func (s *Store) ctrabStatus(ctx context.Context, st *output.SourceStatus) error {
	var upd sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM cad_credito_trabalhador_current),
		(SELECT MAX(page_updated) FROM cad_html_pages WHERE source = ? AND parse_error IS NULL),
		(SELECT COUNT(*) FROM cad_snapshot_rows WHERE source = ? AND version_status = 'current'
		   AND (raw_json LIKE '%"name_unresolved"%' OR raw_json LIKE '%"name_ambiguous"%'))`,
		domain.SourceCTrab, domain.SourceCTrab).Scan(&st.Rows, &upd, &st.Unresolved)
	st.PageUpdated, st.LatestDone = upd.String, upd.String
	return err
}

// CTrab implements output.StatusReader (T16).
func (s *Store) CTrab(ctx context.Context, cnpjRaiz string) ([]output.CTrabCurrent, []output.Event, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT cnpj, COALESCE(nome, ''), COALESCE(data_habilitacao, ''), COALESCE(canal, ''),
		COALESCE(site, ''), first_seen_at FROM cad_credito_trabalhador_current WHERE cnpj_raiz = ? ORDER BY cnpj`, cnpjRaiz)
	if err != nil {
		return nil, nil, err
	}
	var cur []output.CTrabCurrent
	for rows.Next() {
		var c output.CTrabCurrent
		var first sql.NullString
		if err := rows.Scan(&c.CNPJ, &c.Nome, &c.DataHabilitacao, &c.Canal, &c.Site, &first); err != nil {
			rows.Close()
			return nil, nil, err
		}
		c.FirstSeen = parseTS(first)
		cur = append(cur, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	ev, err := s.r.QueryContext(ctx, `SELECT evento, COALESCE(event_date, ''), date_kind, COALESCE(date_from, ''),
		COALESCE(date_to, ''), origin, observed_at, COALESCE(detail_json, '')
		FROM cad_eventos WHERE cnpj_raiz = ? ORDER BY observed_at, id`, cnpjRaiz)
	if err != nil {
		return nil, nil, err
	}
	defer ev.Close()
	var events []output.Event
	for ev.Next() {
		var e output.Event
		var obs sql.NullString
		if err := ev.Scan(&e.Evento, &e.EventDate, &e.DateKind, &e.DateFrom, &e.DateTo, &e.Origin, &obs, &e.Detail); err != nil {
			return nil, nil, err
		}
		e.ObservedAt = parseTS(obs)
		events = append(events, e)
	}
	return cur, events, ev.Err()
}

// Lookup implements output.StatusReader (K26, K27, K29).
func (s *Store) Lookup(ctx context.Context, cnpjRaiz string) (*output.Institution, []output.NameHistory, error) {
	var in output.Institution
	var nome, seg, fonte, usrc, sit, sr, uf, ul, idf, idl sql.NullString
	var tc sql.NullInt64
	var em, ct int
	var ctDesde sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT cnpj_raiz, nome, segmento, fonte_nome, unicad_source, em_funcionamento,
		situacao_ifdata, sr, tc, unicad_primeiro_periodo, unicad_ultimo_periodo, ifdata_primeiro_periodo, ifdata_ultimo_periodo,
		credito_trabalhador, credito_trabalhador_desde
		FROM cad_instituicao WHERE cnpj_raiz = ?`, cnpjRaiz).Scan(&in.CNPJRaiz, &nome, &seg, &fonte, &usrc, &em,
		&sit, &sr, &tc, &uf, &ul, &idf, &idl, &ct, &ctDesde)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	in.Nome, in.Segmento, in.FonteNome, in.UnicadSource = nome.String, seg.String, fonte.String, usrc.String
	in.EmFuncionamento, in.SituacaoIFData, in.SR, in.TC = em == 1, sit.String, sr.String, int(tc.Int64)
	in.UnicadFirst, in.UnicadLast, in.IFDataFirst, in.IFDataLast = uf.String, ul.String, idf.String, idl.String
	in.CreditoTrabalhador, in.CreditoTrabalhadorDesde = ct == 1, ctDesde.String

	rows, err := s.r.QueryContext(ctx, `SELECT nome, fonte, primeiro_periodo, ultimo_periodo FROM cad_nome_historico
		WHERE cnpj_raiz = ? ORDER BY primeiro_periodo, fonte, nome`, cnpjRaiz)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var names []output.NameHistory
	for rows.Next() {
		var h output.NameHistory
		if err := rows.Scan(&h.Nome, &h.Fonte, &h.First, &h.Last); err != nil {
			return nil, nil, err
		}
		names = append(names, h)
	}
	return &in, names, rows.Err()
}
