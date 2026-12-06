package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/output"
)

// PageSHA implements output.PageRepo.
func (s *Store) PageSHA(ctx context.Context, k domain.PageKey) (string, error) {
	var sha string
	err := s.r.QueryRowContext(ctx, `SELECT sha256 FROM dou_pages WHERE data = ? AND jornal = ? AND pagina = ? AND version_status = 'current'`,
		k.Data, k.Jornal, k.Pagina).Scan(&sha)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return sha, err
}

// PageText implements output.PageRepo.
func (s *Store) PageText(ctx context.Context, k domain.PageKey) (string, error) {
	var t string
	err := s.r.QueryRowContext(ctx, `SELECT text FROM dou_pages WHERE data = ? AND jornal = ? AND pagina = ? AND version_status = 'current'`,
		k.Data, k.Jornal, k.Pagina).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return t, err
}

// SavePage implements output.PageRepo (D6, D9, D14). Same bytes as the current
// version: only the candidate is marked done. New bytes: the current version
// is deprecated and the new one stored with its decisions.
func (s *Store) SavePage(ctx context.Context, p output.PageSave) (output.PageResult, error) {
	var res output.PageResult
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()
	k := p.Key
	var curID int64
	var curSHA string
	err = tx.QueryRowContext(ctx, `SELECT page_id, sha256 FROM dou_pages WHERE data = ? AND jornal = ? AND pagina = ? AND version_status = 'current'`,
		k.Data, k.Jornal, k.Pagina).Scan(&curID, &curSHA)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return res, err
	}
	if curSHA != p.SHA256 {
		if curID != 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE dou_pages SET version_status = 'deprecated', deprecated_at = ? WHERE page_id = ?`,
				ts(p.Now), curID); err != nil {
				return res, err
			}
		}
		// An older identical version comes back: restore it instead of inserting.
		up, err := tx.ExecContext(ctx, `UPDATE dou_pages SET version_status = 'current', deprecated_at = NULL
			WHERE data = ? AND jornal = ? AND pagina = ? AND sha256 = ?`, k.Data, k.Jornal, k.Pagina, p.SHA256)
		if err != nil {
			return res, err
		}
		if n, _ := up.RowsAffected(); n == 0 {
			ins, err := tx.ExecContext(ctx, `INSERT INTO dou_pages(data, jornal, pagina, sha256, edicao, pdf, text, relevant, cut,
				parser_version, fetched_at, run_id) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
				k.Data, k.Jornal, k.Pagina, p.SHA256, nullStr(p.Edicao), p.PDF, p.Text, boolInt(p.Block.Relevant),
				boolInt(p.Block.Cut), p.ParserVersion, ts(p.Now), nullStr(p.RunID))
			if err != nil {
				return res, fmt.Errorf("insert page %v: %w", k, err)
			}
			id, _ := ins.LastInsertId()
			if err := insertDecisions(ctx, tx, id, p.Block.Decisions); err != nil {
				return res, err
			}
			res.Decisions = len(p.Block.Decisions)
		}
		res.NewVersion = true
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO dou_candidates(data, jornal, pagina, month, status, found_at)
		VALUES (?,?,?,?, 'done', ?)
		ON CONFLICT(data, jornal, pagina) DO UPDATE SET status = 'done', next_attempt_at = NULL, last_error = NULL`,
		k.Data, k.Jornal, k.Pagina, k.Data[:7], ts(p.Now)); err != nil {
		return res, err
	}
	if err := refreshMonth(ctx, tx, k.Data[:7], p.Now, false); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// insertDecisions writes the decisions and their types of one page version,
// flagging CNPJs unknown to the cadastro (D14).
func insertDecisions(ctx context.Context, tx *sql.Tx, pageID int64, ds []domain.Decision) error {
	known := knownRoots(ctx, tx, ds)
	for _, d := range ds {
		flags := append([]string(nil), d.Flags...)
		if known != nil && d.CNPJRaiz != "" && !known[d.CNPJRaiz] {
			flags = append(flags, domain.FlagCNPJUnknown)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO dou_decisoes(page_id, ordem, processo, instituicao, cnpj_raiz, orgao, decisao,
			data_decisao, texto, flags) VALUES (?,?,?,?,?,?,?,?,?,?)`,
			pageID, d.Ordem, d.Processo, d.Instituicao, nullStr(d.CNPJRaiz), d.Orgao, nullStr(d.Decisao),
			nullStr(d.DataDecisao), d.Texto, joinFlags(flags)); err != nil {
			return fmt.Errorf("insert decision %s: %w", d.Processo, err)
		}
		for i, a := range d.Assuntos {
			if _, err := tx.ExecContext(ctx, `INSERT INTO dou_decisao_tipos(page_id, ordem, n, tipo, assunto, capital_de, capital_para)
				VALUES (?,?,?,?,?,?,?)`, pageID, d.Ordem, i+1, a.Tipo, a.Texto, nullInt64(a.CapitalDe), nullInt64(a.CapitalPara)); err != nil {
				return err
			}
		}
	}
	return nil
}

// knownRoots returns which decision roots exist in cad_instituicao, or nil
// when the cadastro is not available (nothing is flagged then).
func knownRoots(ctx context.Context, tx *sql.Tx, ds []domain.Decision) map[string]bool {
	var roots []any
	for _, d := range ds {
		if d.CNPJRaiz != "" {
			roots = append(roots, d.CNPJRaiz)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	q := `SELECT cnpj_raiz FROM cad_instituicao WHERE cnpj_raiz IN (?` + strings.Repeat(",?", len(roots)-1) + `)`
	rows, err := tx.QueryContext(ctx, q, roots...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var r string
		if rows.Scan(&r) == nil {
			out[r] = true
		}
	}
	return out
}

// ReparseCandidates implements output.PageRepo (D8).
func (s *Store) ReparseCandidates(ctx context.Context, version, limit int) ([]output.StoredPage, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT p.data, p.jornal, p.pagina, p.sha256, p.text, p.cut,
		COALESCE((SELECT n.text FROM dou_pages n WHERE n.data = p.data AND n.jornal = p.jornal AND n.pagina = p.pagina + 1
		  AND n.version_status = 'current'), '')
		FROM dou_pages p WHERE p.version_status = 'current' AND p.relevant = 1 AND p.parser_version < ?
		ORDER BY p.data, p.pagina LIMIT ?`, version, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.StoredPage
	for rows.Next() {
		var sp output.StoredPage
		var cut int
		var next string
		if err := rows.Scan(&sp.Key.Data, &sp.Key.Jornal, &sp.Key.Pagina, &sp.SHA256, &sp.Text, &cut, &next); err != nil {
			return nil, err
		}
		if cut == 1 {
			sp.NextText = next
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// SaveReparse implements output.PageRepo: the decisions of the current page
// version are replaced by the new parse.
func (s *Store) SaveReparse(ctx context.Context, sha string, b domain.Block, version int) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT page_id FROM dou_pages WHERE sha256 = ? AND version_status = 'current'`, sha).Scan(&id); err != nil {
		return fmt.Errorf("reparse %s: %w", sha, err)
	}
	for _, q := range []string{`DELETE FROM dou_decisao_tipos WHERE page_id = ?`, `DELETE FROM dou_decisoes WHERE page_id = ?`} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	if err := insertDecisions(ctx, tx, id, b.Decisions); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE dou_pages SET parser_version = ?, relevant = ?, cut = ? WHERE page_id = ?`,
		version, boolInt(b.Relevant), boolInt(b.Cut), id); err != nil {
		return err
	}
	return tx.Commit()
}
