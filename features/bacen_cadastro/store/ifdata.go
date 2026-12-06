package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// SaveQuarter implements output.IFDataRepo (K18, K20, K21).
//
// Per row: same hash as the current row → unchanged (removed_at cleared if
// the row had disappeared); same hash as a deprecated row → restored;
// otherwise the current row is deprecated and the new one inserted. Current
// rows missing from the response get removed_at. An empty response only sets
// the state to empty.
func (s *Store) SaveQuarter(ctx context.Context, period string, rows []domain.IFDataRow, runID string, now time.Time) (output.QuarterResult, error) {
	var res output.QuarterResult
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	if len(rows) == 0 {
		if err := putState(ctx, tx, stateRow{source: domain.SourceIFData, period: period, status: domain.StatusEmpty,
			fetchedAt: ts(now)}); err != nil {
			return res, err
		}
		return res, tx.Commit()
	}

	current, err := currentHashes(ctx, tx, period)
	if err != nil {
		return res, err
	}
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		raiz := r.CNPJRaiz()
		if seen[raiz] {
			return output.QuarterResult{}, fmt.Errorf("IF.data %s: CNPJ raiz %s appears twice", period, raiz)
		}
		seen[raiz] = true
		cur, ok := current[raiz]
		switch {
		case ok && cur == r.Hash:
			res.Unchanged++
			if _, err := tx.ExecContext(ctx, `UPDATE cad_ifdata_cadastro SET removed_at = NULL
				WHERE period = ? AND cnpj_raiz = ? AND version_status = 'current' AND removed_at IS NOT NULL`, period, raiz); err != nil {
				return res, err
			}
			continue
		case ok:
			if _, err := tx.ExecContext(ctx, `UPDATE cad_ifdata_cadastro SET version_status = 'deprecated', deprecated_at = ?
				WHERE period = ? AND cnpj_raiz = ? AND version_status = 'current'`, ts(now), period, raiz); err != nil {
				return res, err
			}
		}
		restored, err := tx.ExecContext(ctx, `UPDATE cad_ifdata_cadastro SET version_status = 'current', deprecated_at = NULL,
			removed_at = NULL WHERE period = ? AND cnpj_raiz = ? AND content_hash = ?`, period, raiz, r.Hash)
		if err != nil {
			return res, err
		}
		if n, _ := restored.RowsAffected(); n > 0 {
			res.Restored++
			continue
		}
		if err := insertIFData(ctx, tx, period, raiz, r, runID, now); err != nil {
			return res, err
		}
		res.Inserted++
	}
	for raiz := range current {
		if seen[raiz] {
			continue
		}
		upd, err := tx.ExecContext(ctx, `UPDATE cad_ifdata_cadastro SET removed_at = ?
			WHERE period = ? AND cnpj_raiz = ? AND version_status = 'current' AND removed_at IS NULL`, ts(now), period, raiz)
		if err != nil {
			return res, err
		}
		if n, _ := upd.RowsAffected(); n > 0 {
			res.Removed++
		}
	}
	if err := putState(ctx, tx, stateRow{source: domain.SourceIFData, period: period, status: domain.StatusDone,
		rows: len(rows), fetchedAt: ts(now)}); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

func currentHashes(ctx context.Context, tx *sql.Tx, period string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT cnpj_raiz, content_hash FROM cad_ifdata_cadastro
		WHERE period = ? AND version_status = 'current'`, period)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, h string
		if err := rows.Scan(&k, &h); err != nil {
			return nil, err
		}
		out[k] = h
	}
	return out, rows.Err()
}

func insertIFData(ctx context.Context, tx *sql.Tx, period, raiz string, r domain.IFDataRow, runID string, now time.Time) error {
	if r.Hash == "" || len(r.Raw) == 0 {
		return errors.New("insert IF.data row without raw JSON or hash")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO cad_ifdata_cadastro(period, cnpj_raiz, nome, data_inicio_atividade, tcb, td,
		tc, segmento, atividade, uf, municipio, sr, cod_conglomerado_financeiro, cod_conglomerado_prudencial, cnpj_lider,
		situacao, raw_json, content_hash, run_id, fetched_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		period, raiz, nullStr(r.NomeInstituicao), nullIntPtr(r.DataInicioAtividade), nullStr(r.Tcb), nullStr(r.Td),
		nullIntPtr(r.Tc), nullStr(r.SegmentoTb), nullStr(r.Atividade), nullStr(r.Uf), nullStr(r.Municipio), nullStr(r.Sr),
		nullStr(r.CodConglomeradoFinanceiro), nullStr(r.CodConglomeradoPrudencial), nullStr(r.CnpjInstituicaoLider),
		nullStr(r.Situacao), string(r.Raw), r.Hash, runID, ts(now))
	if err != nil {
		return fmt.Errorf("insert IF.data %s %s: %w", period, raiz, err)
	}
	return nil
}
