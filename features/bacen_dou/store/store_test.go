package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/output"
	"bacen/features/bacen_dou/store"
	"bacen/features/shared/sqlite"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

type env struct {
	t   *testing.T
	ctx context.Context
	db  *sqlite.DB
	st  *store.Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "raw.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	return &env{t: t, ctx: ctx, db: db, st: st}
}

func (e *env) count(q string, args ...any) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, e.db.Read.QueryRow(q, args...).Scan(&n))
	return n
}

func (e *env) str(q string, args ...any) string {
	e.t.Helper()
	var s string
	require.NoError(e.t, e.db.Read.QueryRow(q, args...).Scan(&s))
	return s
}

func text(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../testdata/text/" + name)
	require.NoError(t, err)
	return string(b)
}

func cand(data string, pagina int) domain.Candidate {
	d, _ := time.ParseInLocation("2006-01-02", data, domain.BRT)
	return domain.Candidate{Data: d, Jornal: "530", Pagina: pagina}
}

func (e *env) save(k domain.PageKey, txt, sha string) output.PageResult {
	e.t.Helper()
	res, err := e.st.SavePage(e.ctx, output.PageSave{Key: k, Edicao: "228", PDF: []byte("%PDF-" + sha), SHA256: sha,
		Text: txt, Block: domain.ParsePage(txt), ParserVersion: 1, Now: now})
	require.NoError(e.t, err)
	return res
}

func TestSchemaAndSettings_D1(t *testing.T) {
	e := newEnv(t)
	for _, tbl := range []string{"dou_settings", "dou_runs", "dou_months", "dou_candidates", "dou_pages", "dou_decisoes", "dou_decisao_tipos"} {
		assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl), tbl)
	}
	for _, v := range []string{"dou_decisoes_current", "dou_eventos"} {
		assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM sqlite_master WHERE type='view' AND name=?`, v), v)
	}
	n, err := e.st.SeedSettings(e.ctx, domain.DefaultSettingsMap(), now)
	require.NoError(t, err)
	assert.Equal(t, len(domain.DefaultSettingsMap()), n)
	_, err = e.db.Write.Exec(`UPDATE dou_settings SET value = '2024-01' WHERE key = 'from_month'`)
	require.NoError(t, err)
	n, err = e.st.SeedSettings(e.ctx, domain.DefaultSettingsMap(), now)
	require.NoError(t, err)
	assert.Zero(t, n)
	kv, err := e.st.LoadSettings(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, "2024-01", kv[domain.SettingFromMonth])
	require.NoError(t, e.st.Migrate(e.ctx))
}

func TestMonthFlow_D2_D10(t *testing.T) {
	e := newEnv(t)
	hits := []domain.Candidate{cand("2026-12-04", 150), cand("2026-12-04", 151), cand("2026-12-02", 98)}
	require.NoError(t, e.st.SaveSearch(e.ctx, "2026-12", hits, now))
	st, err := e.st.MonthStates(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, domain.MonthState{Month: "2026-12", Status: domain.MonthPartial, Candidates: 3, SearchedAt: now}, st["2026-12"])

	due, err := e.st.DueCandidates(e.ctx, 2, now)
	require.NoError(t, err)
	require.Len(t, due, 2)
	assert.Equal(t, 98, due[0].Pagina, "oldest date first")

	// A failure backs off.
	k := due[0].Key()
	require.NoError(t, e.st.FailCandidate(e.ctx, k, "HTTP 503", 503, now, 168))
	due, _ = e.st.DueCandidates(e.ctx, 10, now)
	assert.Len(t, due, 2)
	due, _ = e.st.DueCandidates(e.ctx, 10, now.Add(2*time.Hour))
	assert.Len(t, due, 3)

	for _, c := range hits {
		e.save(c.Key(), "EXTRATO DE CONTRATO nada aqui", "sha-"+c.Key().Data+string(rune('a'+c.Pagina%26)))
	}
	st, _ = e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthDone, st["2026-12"].Status)
	assert.Equal(t, 3, st["2026-12"].Fetched)

	// Daily check adds a new page: the month is partial again; known pages are ignored.
	n, err := e.st.AddCandidates(e.ctx, []domain.Candidate{cand("2026-12-04", 150), cand("2026-12-07", 120)}, now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	st, _ = e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthPartial, st["2026-12"].Status)

	// A failed search keeps the month pending with backoff.
	require.NoError(t, e.st.FailSearch(e.ctx, "2020-01", "blocked", now, 168))
	st, _ = e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthPending, st["2020-01"].Status)
	assert.Equal(t, 1, st["2020-01"].Attempts)
	assert.False(t, st["2020-01"].NextAttemptAt.IsZero())
}

func TestPageDecisionsAndEvents_D3_D6_D15(t *testing.T) {
	e := newEnv(t)
	k := domain.PageKey{Data: "2026-12-04", Jornal: "530", Pagina: 150}
	res := e.save(k, text(t, "dou3_20261204_p150.txt"), "sha150")
	assert.True(t, res.NewVersion)
	assert.Equal(t, 3, res.Decisions)
	assert.Equal(t, 3, e.count(`SELECT COUNT(*) FROM dou_decisoes_current`))
	assert.Equal(t, "capital|2026-12-02|2026-12-04|1040000000.0|2254266048.0|228|https://pesquisa.in.gov.br/imprensa/jsp/visualiza/index.jsp?jornal=530&pagina=150&data=04/12/2026",
		e.str(`SELECT tipo||'|'||data_decisao||'|'||data_publicacao||'|'||capital_de||'|'||capital_para||'|'||edicao||'|'||link FROM dou_eventos WHERE cnpj_raiz = '92874270'`))
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM dou_eventos WHERE cnpj_raiz = '40429946'`), "controle and denominacao")
	assert.Equal(t, 1, e.count(`SELECT COUNT(DISTINCT page_id || '|' || ordem) FROM dou_eventos WHERE cnpj_raiz = '40429946'`),
		"both rows carry the same decision key (A26)")
	assert.Equal(t, 3, e.count(`SELECT COUNT(DISTINCT page_id || '|' || ordem) FROM dou_eventos`))

	// D6: irrelevant page, kept with no decisions.
	k2 := domain.PageKey{Data: "2026-12-04", Jornal: "530", Pagina: 151}
	e.save(k2, "EXTRATO DE CONTRATO", "sha151")
	assert.Equal(t, 0, e.count(`SELECT relevant FROM dou_pages WHERE pagina = 151`))
	sha, err := e.st.PageSHA(e.ctx, k2)
	require.NoError(t, err)
	assert.Equal(t, "sha151", sha)

	views, err := e.st.DecisionsByCNPJ(e.ctx, "92874270")
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.Equal(t, []string{domain.TipoCapital}, views[0].Tipos)
	assert.Equal(t, int64(225426604800), views[0].CapitalPara)
	assert.Contains(t, views[0].Link, "pagina=150")
}

func TestRepublishedPage_D9(t *testing.T) {
	e := newEnv(t)
	k := domain.PageKey{Data: "2026-12-04", Jornal: "530", Pagina: 150}
	e.save(k, text(t, "dou3_20261204_p150.txt"), "v1")
	res := e.save(k, text(t, "dou3_20261204_p150.txt"), "v1")
	assert.False(t, res.NewVersion, "same bytes: nothing new")
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM dou_pages`))

	res = e.save(k, text(t, "dou3_20200131_p31.txt"), "v2")
	assert.True(t, res.NewVersion)
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM dou_pages`))
	assert.Equal(t, "v2", e.str(`SELECT sha256 FROM dou_pages WHERE version_status = 'current'`))
	assert.Equal(t, 1, e.count(`SELECT COUNT(*) FROM dou_decisoes_current`), "the new version's decisions replace the old")
	assert.Equal(t, 4, e.count(`SELECT COUNT(*) FROM dou_decisoes`), "old decisions kept with the old version")

	res = e.save(k, text(t, "dou3_20261204_p150.txt"), "v1")
	assert.True(t, res.NewVersion)
	assert.Equal(t, 2, e.count(`SELECT COUNT(*) FROM dou_pages`), "an older version is restored, not duplicated")
	assert.Equal(t, 3, e.count(`SELECT COUNT(*) FROM dou_decisoes_current`))
}

func TestCNPJUnknown_D14(t *testing.T) {
	e := newEnv(t)
	_, err := e.db.Write.Exec(`CREATE TABLE cad_instituicao(cnpj_raiz TEXT PRIMARY KEY)`)
	require.NoError(t, err)
	_, err = e.db.Write.Exec(`INSERT INTO cad_instituicao VALUES ('92874270'), ('40429946')`)
	require.NoError(t, err)
	e.save(domain.PageKey{Data: "2026-12-04", Jornal: "530", Pagina: 150}, text(t, "dou3_20261204_p150.txt"), "sha")
	assert.Equal(t, "cnpj_unknown", e.str(`SELECT flags FROM dou_decisoes WHERE cnpj_raiz = '56103171'`))
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM dou_decisoes WHERE cnpj_raiz = '92874270' AND flags IS NOT NULL`))
}

func TestReparse_D8(t *testing.T) {
	e := newEnv(t)
	cut := domain.PageKey{Data: "2026-11-05", Jornal: "530", Pagina: 180}
	e.save(cut, text(t, "dou3_20261105_p180_cut.txt"), "cut")
	next := domain.PageKey{Data: "2026-11-05", Jornal: "530", Pagina: 181}
	e.save(next, "Poupança e Investimento Grandes Rios (AGE de 1.10.2026). Decisão: Gerente-Técnico da GTPAR. Data: 3.11.2026. FULANO DE TAL Chefe", "next")
	e.save(domain.PageKey{Data: "2020-01-31", Jornal: "530", Pagina: 31}, text(t, "dou3_20200131_p31.txt"), "y2020")

	got, err := e.st.ReparseCandidates(e.ctx, 2, 10)
	require.NoError(t, err)
	require.Len(t, got, 2, "only relevant pages")
	var c output.StoredPage
	for _, g := range got {
		if g.SHA256 == "cut" {
			c = g
		}
	}
	assert.Contains(t, c.NextText, "GTPAR", "the next page's text comes with a cut page")
	b := domain.ParseWithNext(c.Text, c.NextText)
	require.NoError(t, e.st.SaveReparse(e.ctx, c.SHA256, b, 2))
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM dou_decisoes_current WHERE flags LIKE '%parse_error%'`))
	assert.Equal(t, 1, e.count(`SELECT cut FROM dou_pages WHERE sha256 = 'cut'`), "cut describes the page alone")
	got, _ = e.st.ReparseCandidates(e.ctx, 2, 10)
	assert.Len(t, got, 1)
}

func TestRunsAndStatus_D16(t *testing.T) {
	e := newEnv(t)
	id, err := e.st.StartRun(e.ctx, domain.RunKindBackfill, now)
	require.NoError(t, err)
	stale, err := e.st.StartRun(e.ctx, domain.RunKindDaily, now)
	require.NoError(t, err)
	var sum domain.RunSummary
	sum.PagesFetched = 2
	require.NoError(t, e.st.FinishRun(e.ctx, output.RunResult{ID: id, Status: domain.RunOK, Summary: sum, Finished: now}))
	n, err := e.st.CloseStaleRuns(e.ctx, now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	runs, err := e.st.LatestRuns(e.ctx, 5)
	require.NoError(t, err)
	assert.Len(t, runs, 2)
	_ = stale

	require.NoError(t, e.st.SaveSearch(e.ctx, "2026-12", []domain.Candidate{cand("2026-12-04", 150)}, now))
	require.NoError(t, e.st.SaveSearch(e.ctx, "2020-01", nil, now))
	e.save(domain.PageKey{Data: "2026-12-04", Jornal: "530", Pagina: 150}, text(t, "dou3_20261204_p150.txt"), "sha")
	years, err := e.st.Years(e.ctx)
	require.NoError(t, err)
	require.Len(t, years, 2)
	assert.Equal(t, 2020, years[0].Year)
	assert.Equal(t, 1, years[0].Done)
	y26 := years[1]
	assert.Equal(t, 1, y26.Done)
	assert.Equal(t, 1, y26.PagesRelevant)
	assert.Equal(t, 3, y26.Decisions)
	assert.Equal(t, 2, y26.ByTipo[domain.TipoCapital])
	last, err := e.st.LatestPublication(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, "2026-12-04", last.Format("2006-01-02"))
}
