package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cadparse "bacen/features/bacen_cadastro/parse"
	rssdomain "bacen/features/bacen_rss/domain"
)

const (
	cadJSON = "../../features/bacen_cadastro/adapter/output/testdata"
	cadZips = "../../features/bacen_cadastro/parse/testdata"
)

// cadastro serves the bacen_cadastro endpoints from its fixtures. Unicad
// files missing from the fixtures get a 404, like a file BCB has not
// published yet. It reports whether it handled the request.
func (f *bcbFake) cadastro(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	serve := func(file string) {
		b, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}
	switch {
	case p == "/api/servico/sitebcb/conteudosite":
		serve(filepath.Join(cadJSON, "conteudosite.json"))
	case p == "/api/servico/sitebcb/Documentos/byListGuid":
		pasta := r.URL.Query().Get("pasta")
		if b, ok := (*f.cadLists.Load())[pasta]; ok {
			_, _ = w.Write(b)
			return true
		}
		serve(filepath.Join(cadJSON, "list_"+pasta+".json"))
	case strings.HasPrefix(p, "/content/estabilidadefinanceira/relacao_instituicoes_funcionamento/"):
		name := path.Base(p)
		if b, ok := (*f.cadFiles.Load())[name]; ok {
			_, _ = w.Write(b)
			return true
		}
		serve(filepath.Join(cadZips, name))
	case strings.HasPrefix(p, "/olinda/servico/IFDATA/"):
		if strings.Contains(p, "AnoMes=202606") {
			serve(filepath.Join(cadJSON, "ifdata_cadastro_202606.json"))
		} else {
			serve(filepath.Join(cadJSON, "ifdata_cadastro_empty.json"))
		}
	case strings.HasSuffix(p, "/TomadoresDeServicosBaas()"):
		serve(filepath.Join(cadJSON, "baas.json"))
	case strings.HasSuffix(p, "/DominiosVerificados"):
		serve(filepath.Join(cadJSON, "dominios.json"))
	// Crédito do Trabalhador: the gov.br page and the Wayback Machine.
	case strings.HasPrefix(p, "/trabalho-e-emprego/pt-br/assuntos/credito-do-trabalhador/"):
		if b, ok := (*f.cadFiles.Load())["ctrab_live.html"]; ok {
			_, _ = w.Write(b)
			return true
		}
		serve(filepath.Join(cadZips, "ctrab_live.html"))
	case p == "/cdx/search/cdx":
		_, _ = w.Write([]byte(`[["timestamp","statuscode"],["20261125041728","200"],["20250425201308","200"]]`))
	case strings.HasPrefix(p, "/web/20250425201308id_/"):
		serve(filepath.Join(cadZips, "ctrab_wb_v1.html"))
	case strings.HasPrefix(p, "/web/20261125041728id_/"):
		serve(filepath.Join(cadZips, "ctrab_wb_v2.html.gz"))
	default:
		return false
	}
	return true
}

// TestEndToEndCadastro: K01, K03, K05, K15/K24 (missing files), K18, K22, K26, K29.
func TestEndToEndCadastro(t *testing.T) {
	a, fake, ctx := setup(t)
	require.NoError(t, a.cad.Bootstrap(ctx))
	fast := rssdomain.DefaultSettings()
	fast.RateLimitPerSec = 1000
	a.client.Configure(fast)
	_, err := a.db.Write.Exec(`UPDATE cad_settings SET value = '202603' WHERE key = 'ifdata_from'`)
	require.NoError(t, err)

	a.cadSched.Tick(ctx) // bootstrap, first check, first batch
	r := a.db.Read

	// K01
	for _, tbl := range []string{"cad_sources", "cad_settings", "cad_state", "cad_runs", "cad_unicad_files",
		"cad_unicad_sedes", "cad_unicad_conglomerados", "cad_ifdata_cadastro", "cad_snapshot_rows"} {
		assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl), tbl)
	}
	assert.Equal(t, 9, count(t, r, `SELECT COUNT(*) FROM cad_sources`))

	// K03: every listed file was tried; the five 2026-10 files are in the fixtures.
	assert.Equal(t, 15, count(t, r, `SELECT COUNT(*) FROM cad_state WHERE source LIKE 'unicad_%'`))
	assert.Equal(t, 5, count(t, r, `SELECT COUNT(*) FROM cad_state WHERE source LIKE 'unicad_%' AND status = 'done' AND period = '202610'`))
	assert.Equal(t, 5, count(t, r, `SELECT COUNT(*) FROM cad_unicad_files`))
	assert.Greater(t, count(t, r, `SELECT COUNT(*) FROM cad_unicad_sedes_current WHERE source = 'unicad_sociedades'`), 700)
	assert.Greater(t, count(t, r, `SELECT COUNT(*) FROM cad_unicad_conglomerados_current WHERE tipo_conglomerado = 'prudencial'`), 1000)
	// The others got a 404: error with backoff.
	assert.Equal(t, 10, count(t, r, `SELECT COUNT(*) FROM cad_state WHERE status = 'error' AND last_http_status = 404 AND next_attempt_at IS NOT NULL`))

	// K18 and K17: 202606 stored, the other quarters not published yet.
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM cad_state WHERE source = 'ifdata_cadastro' AND status = 'done'`))
	assert.Equal(t, 3, count(t, r, `SELECT COUNT(*) FROM cad_state WHERE source = 'ifdata_cadastro' AND status = 'empty'`))
	assert.Equal(t, 16, count(t, r, `SELECT COUNT(*) FROM cad_ifdata_current WHERE period = '202606'`))
	// K22: both snapshots.
	assert.Equal(t, 10, count(t, r, `SELECT COUNT(*) FROM cad_snapshot_rows WHERE source = 'olinda_baas'`))
	assert.Equal(t, 9, count(t, r, `SELECT COUNT(*) FROM cad_snapshot_rows WHERE source = 'olinda_dominios'`))
	// Runs: one check, one partial batch (the missing files), nothing left running.
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM cad_runs WHERE kind = 'check' AND status = 'ok'`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM cad_runs WHERE kind = 'batch' AND status = 'partial'`))
	assert.Zero(t, count(t, r, `SELECT COUNT(*) FROM cad_runs WHERE status = 'running'`))

	// K26, K29: the page and the lookup.
	page := get(t, a, "/bko/cadastro")
	for _, want := range []string{`href="/bko/feeds"`, `href="/bko/fulltext"`, `href="/bko/cadastro"`, "Conglomerados", "10/2026", "Tomadores de serviços BaaS"} {
		assert.Contains(t, page, want)
	}
	lookup := get(t, a, "/bko/cadastro/lookup?cnpj=65.815.966%2F0001-56")
	for _, want := range []string{"TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", "Sociedade de Crédito Direto", ">sim<", "I (inativa)", "S5"} {
		assert.Contains(t, lookup, want)
	}

	// K05: BCB republishes 202610SOCIEDADES with new content.
	list, err := os.ReadFile(filepath.Join(cadJSON, "list_Bancos-investimentos-desenvolvimento-sociedade-corretoras.json"))
	require.NoError(t, err)
	newZip, err := os.ReadFile(filepath.Join(cadZips, "200709SOCIEDADES.zip"))
	require.NoError(t, err)
	oldRows := count(t, r, `SELECT COUNT(*) FROM cad_unicad_sedes WHERE source = 'unicad_sociedades'`)
	republished := strings.Replace(string(list), `"DataPublicacao": "2026-11-`, `"DataPublicacao": "2026-12-`, 1)
	require.NotEqual(t, string(list), republished)
	lists := map[string][]byte{"Bancos-investimentos-desenvolvimento-sociedade-corretoras": []byte(republished)}
	files := map[string][]byte{"202610SOCIEDADES.zip": newZip}
	fake.cadLists.Store(&lists)
	fake.cadFiles.Store(&files)

	_, err = a.cad.Check(ctx)
	require.NoError(t, err)
	_, err = a.cad.RunBatch(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, count(t, r, `SELECT COUNT(*) FROM cad_unicad_files WHERE source = 'unicad_sociedades' AND period = '202610'`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM cad_unicad_files WHERE source = 'unicad_sociedades' AND period = '202610' AND version_status = 'deprecated'`))
	newRows, _, err := cadparse.Sedes(newZip)
	require.NoError(t, err)
	assert.Equal(t, len(newRows), count(t, r, `SELECT COUNT(*) FROM cad_unicad_sedes_current WHERE source = 'unicad_sociedades' AND period = '202610'`))
	assert.Equal(t, oldRows+len(newRows), count(t, r, `SELECT COUNT(*) FROM cad_unicad_sedes WHERE source = 'unicad_sociedades'`), "old rows kept")
	assert.Equal(t, 0, count(t, r, `SELECT COUNT(*) FROM cad_unicad_sedes_current WHERE cnpj_raiz = '65815966'`), "TMB is not in the 2007 file")
}

func get(t *testing.T, a *app, target string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	require.Equal(t, http.StatusOK, rec.Code, target)
	return rec.Body.String()
}

// TestEndToEndCTrab: T4, T6, T11, T12, T13, T16 through the real app, with the
// gov.br page and the Wayback Machine served from fixtures.
func TestEndToEndCTrab(t *testing.T) {
	a, fake, ctx := setup(t)
	require.NoError(t, a.cad.Bootstrap(ctx))
	fast := rssdomain.DefaultSettings()
	fast.RateLimitPerSec = 1000
	a.client.Configure(fast)
	// Only this source, so the test is about it.
	_, err := a.db.Write.Exec(`UPDATE cad_sources SET active = CASE WHEN source IN ('mte_credito_trabalhador', 'unicad_sociedades', 'unicad_bancos') THEN 1 ELSE 0 END`)
	require.NoError(t, err)
	r := a.db.Read

	// T11: first check queues the two captures and no live item; the batch
	// stores them oldest first with their capture time.
	a.cadSched.Tick(ctx)
	assert.Equal(t, 2, count(t, r, `SELECT COUNT(*) FROM cad_html_pages WHERE origin = 'wayback'`))
	assert.Zero(t, count(t, r, `SELECT COUNT(*) FROM cad_html_pages WHERE origin = 'live'`))
	assert.Equal(t, "v1|v2", str(t, r, `SELECT GROUP_CONCAT(layout, '|') FROM (SELECT layout FROM cad_html_pages ORDER BY captured_at)`))
	// T12: the v1 names resolved through the Unicad name history got events.
	resolved := count(t, r, `SELECT COUNT(*) FROM cad_presence_log WHERE origin = 'wayback' AND observed_at LIKE '2025-04-25%'`)
	assert.Positive(t, resolved)

	// Next check: the live page.
	_, err = a.cad.Check(ctx)
	require.NoError(t, err)
	_, err = a.cad.RunBatch(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM cad_html_pages WHERE origin = 'live'`))
	assert.Equal(t, 10, count(t, r, `SELECT COUNT(*) FROM cad_credito_trabalhador_current`))
	// Pefisa joined after the 2026-11 capture (T4). Pine was on the 2025 list,
	// missing from the 2026-11 capture and is back (T7, T13).
	assert.Equal(t, "43180355", str(t, r, `SELECT GROUP_CONCAT(cnpj_raiz) FROM cad_presence_log WHERE origin = 'live' AND change = 'appeared'`))
	assert.Equal(t, "62144175", str(t, r, `SELECT GROUP_CONCAT(cnpj_raiz) FROM cad_presence_log WHERE origin = 'live' AND change = 'reappeared'`))
	assert.Equal(t, "2025-04-25|2026-11-25", str(t, r, `SELECT date_from || '|' || date_to FROM cad_eventos
		WHERE cnpj_raiz = '62144175' AND evento = 'credito_trabalhador.descredenciamento'`))
	// Minuano's date changed between the capture and today (T8).
	assert.Equal(t, `{"cnpj":"88325113000108","data_habilitacao":"2025-06-24","new":"2025-06-24","old":"2025-03-27"}`,
		str(t, r, `SELECT detail_json FROM cad_presence_log WHERE change = 'date_changed' AND cnpj_raiz = '88325113'`))

	// T6: the next day Zema is no longer listed.
	live, err := os.ReadFile(filepath.Join(cadZips, "ctrab_live.html"))
	require.NoError(t, err)
	page := string(live)
	i := strings.Index(page, "05.351.887/0001-86")
	require.Positive(t, i)
	start := strings.LastIndex(page[:i], "<tr")
	end := i + strings.Index(page[i:], "</tr>") + len("</tr>")
	files := map[string][]byte{"ctrab_live.html": []byte(page[:start] + page[end:])}
	fake.cadFiles.Store(&files)
	_, err = a.cad.Check(ctx)
	require.NoError(t, err)
	_, err = a.cad.RunBatch(ctx)
	require.NoError(t, err)
	assert.Equal(t, 9, count(t, r, `SELECT COUNT(*) FROM cad_credito_trabalhador_current`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM cad_eventos WHERE cnpj_raiz = '05351887'
		AND evento = 'credito_trabalhador.descredenciamento' AND origin = 'live' AND date_from IS NOT NULL`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM cad_runs WHERE kind = 'check' AND summary LIKE '%wayback_skipped:live_exists%'`))

	// T16: page and lookup.
	body := get(t, a, "/bko/cadastro")
	for _, want := range []string{"Crédito do Trabalhador (MTE)", "mte_credito_trabalhador", "01/12/2026"} {
		assert.Contains(t, body, want)
	}
	lookup := get(t, a, "/bko/cadastro/lookup?cnpj=54.647.259%2F0001-58")
	for _, want := range []string{"habilitada desde 20/03/2025", "54.647.259/0001-58", "Eventos", "Habilitação no Crédito do Trabalhador"} {
		assert.Contains(t, lookup, want)
	}
}

func str(t *testing.T, db *sql.DB, q string, args ...any) string {
	t.Helper()
	var s sql.NullString
	require.NoError(t, db.QueryRow(q, args...).Scan(&s))
	return s.String
}
