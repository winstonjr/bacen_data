package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// SaveCTrab implements output.CTrabRepo (spec cadastro_credito_trabalhador
// §4.3–§4.5; T2, T4–T10, T12, T13).
func (s *Store) SaveCTrab(ctx context.Context, in output.CTrabSave) (output.CTrabResult, error) {
	var res output.CTrabResult
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	state := stateRow{source: domain.SourceCTrab, period: in.Period, hash: in.SHA256,
		parserVersion: in.ParserVersion, fetchedAt: ts(in.Now)}
	if in.ParseError != "" {
		if err := putPage(ctx, tx, in); err != nil {
			return res, err
		}
		state.status, state.lastError = domain.StatusParseError, in.ParseError
		if err := putState(ctx, tx, state); err != nil {
			return res, err
		}
		return res, tx.Commit()
	}

	prev, err := ctrabPrev(ctx, tx)
	if err != nil {
		return res, err
	}
	if err := domain.GuardPage(len(prev.Present), len(domain.PageRoots(in.Page.Rows))); err != nil {
		return res, err
	}
	if err := putPage(ctx, tx, in); err != nil {
		return res, err
	}
	res.Changes = domain.Diff(prev, in.Page.Rows, in.Now)
	if res.Snapshot, err = saveSnapshotRows(ctx, tx, domain.SourceCTrab, in.Rows, in.Now); err != nil {
		return output.CTrabResult{}, err
	}
	for _, c := range res.Changes {
		var detail any
		if len(c.Detail) > 0 {
			b, err := json.Marshal(c.Detail)
			if err != nil {
				return output.CTrabResult{}, err
			}
			detail = string(b)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO cad_presence_log(source, cnpj_raiz, change, observed_at,
			prev_observed_at, origin, page_sha256, detail_json, run_id) VALUES (?,?,?,?,?,?,?,?,?)`,
			domain.SourceCTrab, c.CNPJRaiz, c.Change, ts(c.ObservedAt), ts(c.PrevObservedAt), in.Origin,
			in.SHA256, detail, nullStr(in.RunID)); err != nil {
			return output.CTrabResult{}, fmt.Errorf("presence log %s: %w", c.CNPJRaiz, err)
		}
	}
	state.status, state.rows = domain.StatusDone, len(in.Rows)
	if err := putState(ctx, tx, state); err != nil {
		return output.CTrabResult{}, err
	}
	return res, tx.Commit()
}

// putPage keeps one copy of each distinct page; a re-parse updates its outcome.
func putPage(ctx context.Context, tx *sql.Tx, in output.CTrabSave) error {
	var layout any
	if in.ParseError == "" {
		layout = in.Page.Layout
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO cad_html_pages(source, sha256, origin, url, captured_at, page_updated,
		layout, parser_version, parse_error, html, run_id) VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(source, sha256) DO UPDATE SET page_updated = excluded.page_updated, layout = excluded.layout,
		  parser_version = excluded.parser_version, parse_error = excluded.parse_error`,
		domain.SourceCTrab, in.SHA256, in.Origin, in.URL, ts(in.Now), nullStr(in.Page.PageUpdated), layout,
		in.ParserVersion, nullStr(in.ParseError), in.HTML, nullStr(in.RunID))
	return err
}

// ctrabPrev reads the previous snapshots of the source (plan §2.2).
func ctrabPrev(ctx context.Context, tx *sql.Tx) (domain.PresencePrev, error) {
	p := domain.PresencePrev{Present: map[string]bool{}, EverSeen: map[string]bool{}, LastDate: map[string]string{}}
	scan := func(q string, fn func(*sql.Rows) error) error {
		rows, err := tx.QueryContext(ctx, q, domain.SourceCTrab)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := fn(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if err := scan(`SELECT DISTINCT cnpj_raiz FROM cad_snapshot_rows WHERE source = ? AND version_status = 'current'
		AND removed_at IS NULL AND cnpj_raiz IS NOT NULL`, func(r *sql.Rows) error {
		var root string
		err := r.Scan(&root)
		p.Present[root] = true
		return err
	}); err != nil {
		return p, err
	}
	if err := scan(`SELECT DISTINCT cnpj_raiz FROM cad_presence_log WHERE source = ?`, func(r *sql.Rows) error {
		var root string
		err := r.Scan(&root)
		p.EverSeen[root] = true
		return err
	}); err != nil {
		return p, err
	}
	// Latest known date per root: the version seen last wins.
	if err := scan(`SELECT cnpj_raiz, json_extract(raw_json, '$.data_habilitacao') FROM cad_snapshot_rows
		WHERE source = ? AND cnpj_raiz IS NOT NULL AND json_extract(raw_json, '$.data_habilitacao') IS NOT NULL
		ORDER BY last_seen_at, first_seen_at`, func(r *sql.Rows) error {
		var root, d string
		err := r.Scan(&root, &d)
		p.LastDate[root] = d
		return err
	}); err != nil {
		return p, err
	}
	var last sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT MAX(last_seen_at) FROM cad_snapshot_rows WHERE source = ?`,
		domain.SourceCTrab).Scan(&last); err != nil {
		return p, err
	}
	p.PrevObservedAt = parseTS(last)
	return p, nil
}

// CTrabNames implements output.CTrabRepo.
func (s *Store) CTrabNames(ctx context.Context) ([][2]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT DISTINCT cnpj_raiz, nome FROM cad_nome_historico`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var p [2]string
		if err := rows.Scan(&p[0], &p[1]); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CTrabLiveExists implements output.CTrabRepo.
func (s *Store) CTrabLiveExists(ctx context.Context) (bool, error) {
	var n int
	err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM cad_html_pages WHERE source = ? AND origin = 'live'
		AND parse_error IS NULL`, domain.SourceCTrab).Scan(&n)
	return n > 0, err
}
