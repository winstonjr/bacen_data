package store

import (
	"context"
	"database/sql"
	"errors"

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
	return out, rows.Err()
}

// Lookup implements output.StatusReader (K26, K27, K29).
func (s *Store) Lookup(ctx context.Context, cnpjRaiz string) (*output.Institution, []output.NameHistory, error) {
	var in output.Institution
	var nome, seg, fonte, usrc, sit, sr, uf, ul, idf, idl sql.NullString
	var tc sql.NullInt64
	var em int
	err := s.r.QueryRowContext(ctx, `SELECT cnpj_raiz, nome, segmento, fonte_nome, unicad_source, em_funcionamento,
		situacao_ifdata, sr, tc, unicad_primeiro_periodo, unicad_ultimo_periodo, ifdata_primeiro_periodo, ifdata_ultimo_periodo
		FROM cad_instituicao WHERE cnpj_raiz = ?`, cnpjRaiz).Scan(&in.CNPJRaiz, &nome, &seg, &fonte, &usrc, &em,
		&sit, &sr, &tc, &uf, &ul, &idf, &idl)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	in.Nome, in.Segmento, in.FonteNome, in.UnicadSource = nome.String, seg.String, fonte.String, usrc.String
	in.EmFuncionamento, in.SituacaoIFData, in.SR, in.TC = em == 1, sit.String, sr.String, int(tc.Int64)
	in.UnicadFirst, in.UnicadLast, in.IFDataFirst, in.IFDataLast = uf.String, ul.String, idf.String, idl.String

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
