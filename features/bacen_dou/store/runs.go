package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/output"
)

// StartRun implements output.RunLog.
func (s *Store) StartRun(ctx context.Context, kind string, now time.Time) (string, error) {
	id := uuid.NewString()
	_, err := s.w.ExecContext(ctx, `INSERT INTO dou_runs(id, kind, started_at, status) VALUES (?,?,?,?)`, id, kind, ts(now), domain.RunRunning)
	return id, err
}

// FinishRun implements output.RunLog.
func (s *Store) FinishRun(ctx context.Context, r output.RunResult) error {
	res, err := s.w.ExecContext(ctx, `UPDATE dou_runs SET finished_at = ?, status = ?, summary = ? WHERE id = ?`,
		ts(r.Finished), r.Status, r.Summary.JSON(), r.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("finish run: unknown run %s", r.ID)
	}
	return nil
}

// CloseStaleRuns implements output.RunLog.
func (s *Store) CloseStaleRuns(ctx context.Context, now time.Time) (int, error) {
	var sum domain.RunSummary
	sum.Warn(domain.WarnInterrupted)
	res, err := s.w.ExecContext(ctx, `UPDATE dou_runs SET finished_at = ?, status = ?, summary = COALESCE(summary, ?) WHERE status = ?`,
		ts(now), domain.RunPartial, sum.JSON(), domain.RunRunning)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// LatestRuns implements output.StatusReader.
func (s *Store) LatestRuns(ctx context.Context, n int) ([]output.RunView, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, kind, status, started_at, finished_at, COALESCE(summary, '') FROM dou_runs
		ORDER BY started_at DESC LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.RunView
	for rows.Next() {
		var v output.RunView
		var st, fin sql.NullString
		if err := rows.Scan(&v.ID, &v.Kind, &v.Status, &st, &fin, &v.Summary); err != nil {
			return nil, err
		}
		v.Started, v.Finished = parseTS(st), parseTS(fin)
		out = append(out, v)
	}
	return out, rows.Err()
}

// Years implements output.StatusReader (D16).
func (s *Store) Years(ctx context.Context) ([]output.YearStatus, error) {
	by := map[int]*output.YearStatus{}
	get := func(y int) *output.YearStatus {
		if by[y] == nil {
			by[y] = &output.YearStatus{Year: y, ByTipo: map[string]int{}}
		}
		return by[y]
	}
	scan := func(q string, fn func(rows *sql.Rows) error) error {
		rows, err := s.r.QueryContext(ctx, q)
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
	if err := scan(`SELECT substr(month, 1, 4), status, COUNT(*) FROM dou_months GROUP BY 1, 2`, func(r *sql.Rows) error {
		var y, st string
		var n int
		if err := r.Scan(&y, &st, &n); err != nil {
			return err
		}
		ys := get(atoi(y))
		switch st {
		case domain.MonthDone:
			ys.Done = n
		case domain.MonthPartial:
			ys.Partial = n
		default:
			ys.Pending = n
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := scan(`SELECT substr(data, 1, 4), relevant, COUNT(*) FROM dou_pages WHERE version_status = 'current' GROUP BY 1, 2`, func(r *sql.Rows) error {
		var y string
		var rel, n int
		if err := r.Scan(&y, &rel, &n); err != nil {
			return err
		}
		if rel == 1 {
			get(atoi(y)).PagesRelevant = n
		} else {
			get(atoi(y)).PagesOther = n
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := scan(`SELECT substr(data_publicacao, 1, 4), COUNT(*), COALESCE(SUM(flags LIKE '%parse_error%'), 0) FROM dou_decisoes_current GROUP BY 1`, func(r *sql.Rows) error {
		var y string
		var n, pe int
		if err := r.Scan(&y, &n, &pe); err != nil {
			return err
		}
		get(atoi(y)).Decisions, get(atoi(y)).ParseErrors = n, pe
		return nil
	}); err != nil {
		return nil, err
	}
	if err := scan(`SELECT substr(data_publicacao, 1, 4), tipo, COUNT(*) FROM dou_eventos GROUP BY 1, 2`, func(r *sql.Rows) error {
		var y, t string
		var n int
		if err := r.Scan(&y, &t, &n); err != nil {
			return err
		}
		get(atoi(y)).ByTipo[t] = n
		return nil
	}); err != nil {
		return nil, err
	}
	var out []output.YearStatus
	for y := 2000; y <= 2100; y++ {
		if v, ok := by[y]; ok {
			out = append(out, *v)
		}
	}
	return out, nil
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// LatestPublication implements output.StatusReader.
func (s *Store) LatestPublication(ctx context.Context) (time.Time, error) {
	var d sql.NullString
	if err := s.r.QueryRowContext(ctx, `SELECT MAX(data) FROM dou_pages WHERE version_status = 'current' AND relevant = 1`).Scan(&d); err != nil {
		return time.Time{}, err
	}
	if !d.Valid {
		return time.Time{}, nil
	}
	t, _ := time.ParseInLocation("2006-01-02", d.String, domain.BRT)
	return t, nil
}

// DecisionsByCNPJ implements output.StatusReader (D16).
func (s *Store) DecisionsByCNPJ(ctx context.Context, raiz string) ([]output.DecisionView, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT d.processo, d.instituicao, COALESCE(d.cnpj_raiz, ''), d.orgao, COALESCE(d.decisao, ''),
		COALESCE(d.data_decisao, ''), d.data_publicacao, COALESCE(d.edicao, ''), d.jornal, d.pagina, COALESCE(d.flags, ''),
		COALESCE((SELECT group_concat(t.tipo, ',') FROM dou_decisao_tipos t WHERE t.page_id = d.page_id AND t.ordem = d.ordem), ''),
		COALESCE((SELECT MAX(t.capital_de) FROM dou_decisao_tipos t WHERE t.page_id = d.page_id AND t.ordem = d.ordem), 0),
		COALESCE((SELECT MAX(t.capital_para) FROM dou_decisao_tipos t WHERE t.page_id = d.page_id AND t.ordem = d.ordem), 0)
		FROM dou_decisoes_current d WHERE d.cnpj_raiz = ? ORDER BY d.data_publicacao DESC, d.ordem`, raiz)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []output.DecisionView
	for rows.Next() {
		var v output.DecisionView
		var flags, tipos, jornal string
		if err := rows.Scan(&v.Processo, &v.Instituicao, &v.CNPJRaiz, &v.Orgao, &v.Decisao, &v.DataDecisao, &v.DataPublicacao,
			&v.Edicao, &jornal, &v.Pagina, &flags, &tipos, &v.CapitalDe, &v.CapitalPara); err != nil {
			return nil, err
		}
		v.Link = viewerURL(v.DataPublicacao, jornal, v.Pagina)
		if flags != "" {
			v.Flags = strings.Split(flags, ",")
		}
		if tipos != "" {
			v.Tipos = strings.Split(tipos, ",")
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// viewerURL is the portal's public page viewer (same as the dou_eventos link).
func viewerURL(data, jornal string, pagina int) string {
	d, err := time.Parse("2006-01-02", data)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("https://pesquisa.in.gov.br/imprensa/jsp/visualiza/index.jsp?jornal=%s&pagina=%d&data=%s", jornal, pagina, d.Format("02/01/2006"))
}

// LastFinished implements output.RunLog.
func (s *Store) LastFinished(ctx context.Context, kind string) (time.Time, error) {
	var t sql.NullString
	err := s.r.QueryRowContext(ctx, `SELECT MAX(finished_at) FROM dou_runs WHERE kind = ? AND finished_at IS NOT NULL`, kind).Scan(&t)
	return parseTS(t), err
}
