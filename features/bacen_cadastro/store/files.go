package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// SaveFile implements output.FileRepo (K05, K06, K15, K16).
//
// In one transaction: the file (inserted, or restored if this sha was stored
// before) becomes the current file of (source, period) and any other current
// file is deprecated; its rows are inserted unless that file already has rows;
// cad_state records done or parse_error.
func (s *Store) SaveFile(ctx context.Context, f output.FileSave) (output.FileResult, error) {
	var res output.FileResult
	if f.SHA256 == "" || len(f.Zip) == 0 {
		return res, errors.New("save file: empty zip or hash")
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	err = tx.QueryRowContext(ctx, `SELECT version_status FROM cad_unicad_files WHERE source = ? AND period = ? AND sha256 = ?`,
		f.Source, f.Period, f.SHA256).Scan(&status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res.NewFile = true
	case err != nil:
		return res, err
	}

	// Deprecate the other current file first: the partial unique index allows one current.
	dep, err := tx.ExecContext(ctx, `UPDATE cad_unicad_files SET version_status = 'deprecated', deprecated_at = ?
		WHERE source = ? AND period = ? AND version_status = 'current' AND sha256 <> ?`,
		ts(f.Now), f.Source, f.Period, f.SHA256)
	if err != nil {
		return res, err
	}
	n, _ := dep.RowsAffected()
	res.NewVersion = n > 0

	switch {
	case res.NewFile:
		if _, err := tx.ExecContext(ctx, `INSERT INTO cad_unicad_files(source, period, file_name, url, published_at, size,
			inner_name, sha256, bytes, run_id, fetched_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			f.Source, f.Period, f.Item.Name, f.Item.URL, ts(f.Item.PublishedAt), f.Item.Size, nullStr(f.Inner),
			f.SHA256, f.Zip, f.RunID, ts(f.Now)); err != nil {
			return res, fmt.Errorf("insert file: %w", err)
		}
	case status == "deprecated":
		res.Restored = true
		if _, err := tx.ExecContext(ctx, `UPDATE cad_unicad_files SET version_status = 'current', deprecated_at = NULL
			WHERE source = ? AND period = ? AND sha256 = ?`, f.Source, f.Period, f.SHA256); err != nil {
			return res, err
		}
	}
	// Listing metadata always follows the latest listing.
	if _, err := tx.ExecContext(ctx, `UPDATE cad_unicad_files SET published_at = ?, size = ?, url = ?, file_name = ?,
		inner_name = COALESCE(?, inner_name) WHERE source = ? AND period = ? AND sha256 = ?`,
		ts(f.Item.PublishedAt), f.Item.Size, f.Item.URL, f.Item.Name, nullStr(f.Inner), f.Source, f.Period, f.SHA256); err != nil {
		return res, err
	}

	st := stateRow{source: f.Source, period: f.Period, status: domain.StatusDone, publishedAt: ts(f.Item.PublishedAt),
		size: f.Item.Size, hash: f.SHA256, parserVersion: f.ParserVersion, fetchedAt: ts(f.Now)}
	if f.ParseError != "" {
		st.status, st.lastError = domain.StatusParseError, f.ParseError
	} else {
		existing, err := s.fileRowCount(ctx, tx, f.Source, f.Period, f.SHA256)
		if err != nil {
			return res, err
		}
		st.rows = existing
		if existing == 0 {
			if res.RowsInserted, err = insertRows(ctx, tx, f); err != nil {
				return res, err
			}
			st.rows = res.RowsInserted
		}
	}
	if err := putState(ctx, tx, st); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

func rowTable(source string) string {
	if source == domain.SourceUnicadConglomerado {
		return "cad_unicad_conglomerados"
	}
	return "cad_unicad_sedes"
}

func (s *Store) fileRowCount(ctx context.Context, tx *sql.Tx, source, period, sha string) (int, error) {
	var n int
	q := `SELECT COUNT(*) FROM cad_unicad_sedes WHERE source = ? AND period = ? AND file_sha256 = ?`
	args := []any{source, period, sha}
	if rowTable(source) == "cad_unicad_conglomerados" {
		q, args = `SELECT COUNT(*) FROM cad_unicad_conglomerados WHERE period = ? AND file_sha256 = ?`, args[1:]
	}
	err := tx.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

func extraJSON(m map[string]string) (any, error) {
	if len(m) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func insertRows(ctx context.Context, tx *sql.Tx, f output.FileSave) (int, error) {
	if f.Source == domain.SourceUnicadConglomerado {
		if len(f.Sedes) > 0 {
			return 0, errors.New("insert rows: sedes rows for the conglomerados source")
		}
		return insertConglomerados(ctx, tx, f)
	}
	if len(f.Conglomerados) > 0 {
		return 0, fmt.Errorf("insert rows: conglomerados rows for source %s", f.Source)
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO cad_unicad_sedes(source, period, file_sha256, sheet, row_no, posicao,
		cnpj_raiz, nome, segmento, endereco, complemento, bairro, cep, municipio, uf, ddd, telefone, email, site,
		municipio_ibge, carteira_comercial, cod_compensacao, tipo_cooperativa, classe, criterio_associacao,
		categoria_coop, filiacao, flags, extra_json)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	for _, r := range f.Sedes {
		extra, err := extraJSON(r.Extra)
		if err != nil {
			return 0, err
		}
		if _, err := stmt.ExecContext(ctx, f.Source, f.Period, f.SHA256, r.Sheet, r.RowNo, nullStr(r.Posicao),
			nullStr(r.CNPJRaiz), nullStr(r.Nome), nullStr(r.Segmento), nullStr(r.Endereco), nullStr(r.Complemento),
			nullStr(r.Bairro), nullStr(r.CEP), nullStr(r.Municipio), nullStr(r.UF), nullStr(r.DDD), nullStr(r.Telefone),
			nullStr(r.Email), nullStr(r.Site), nullStr(r.MunicipioIBGE), nullStr(r.CarteiraComercial),
			nullStr(r.CodCompensacao), nullStr(r.TipoCooperativa), nullStr(r.Classe), nullStr(r.CriterioAssociacao),
			nullStr(r.CategoriaCoop), nullStr(r.Filiacao), flags(r.Flags), extra); err != nil {
			return 0, fmt.Errorf("insert sede %s row %d: %w", r.Sheet, r.RowNo, err)
		}
	}
	return len(f.Sedes), nil
}

func insertConglomerados(ctx context.Context, tx *sql.Tx, f output.FileSave) (int, error) {
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO cad_unicad_conglomerados(period, file_sha256, sheet, row_no, posicao,
		tipo_conglomerado, conglomerado, classe, cnpj_raiz, participante, tipo_participacao, data_inicio, uf, flags, extra_json)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	for _, r := range f.Conglomerados {
		extra, err := extraJSON(r.Extra)
		if err != nil {
			return 0, err
		}
		if _, err := stmt.ExecContext(ctx, f.Period, f.SHA256, r.Sheet, r.RowNo, nullStr(r.Posicao), r.TipoConglomerado,
			nullStr(r.Conglomerado), nullStr(r.Classe), nullStr(r.CNPJRaiz), nullStr(r.Participante),
			nullStr(r.TipoParticipacao), nullStr(r.DataInicio), nullStr(r.UF), flags(r.Flags), extra); err != nil {
			return 0, fmt.Errorf("insert conglomerado %s row %d: %w", r.Sheet, r.RowNo, err)
		}
	}
	return len(f.Conglomerados), nil
}

// ReparseCandidates implements output.FileRepo (K16).
func (s *Store) ReparseCandidates(ctx context.Context, parserVersion int) ([]output.StoredFile, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT f.source, f.period, f.file_name, f.url, f.published_at, COALESCE(f.size, 0),
		f.sha256, f.bytes
		FROM cad_state st
		JOIN cad_unicad_files f ON f.source = st.source AND f.period = st.period AND f.version_status = 'current'
		WHERE st.status = ? AND COALESCE(st.parser_version, 0) < ?
		ORDER BY f.period DESC, f.source`, domain.StatusParseError, parserVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.StoredFile
	for rows.Next() {
		var sf output.StoredFile
		var pub sql.NullString
		if err := rows.Scan(&sf.Source, &sf.Period, &sf.Item.Name, &sf.Item.URL, &pub, &sf.Item.Size, &sf.SHA256, &sf.Zip); err != nil {
			return nil, err
		}
		sf.Item.PublishedAt, sf.Item.Period = parseTS(pub), sf.Period
		out = append(out, sf)
	}
	return out, rows.Err()
}
