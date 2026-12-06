package controller_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/adapter/input/controller"
	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/input"
	"bacen/features/bacen_cadastro/port/output"
)

type fakeStatus struct {
	snap    input.Snapshot
	err     error
	queries []string
}

func (f *fakeStatus) Snapshot(context.Context, int) (input.Snapshot, error) { return f.snap, f.err }

func (f *fakeStatus) Lookup(_ context.Context, q string) (input.LookupResult, error) {
	f.queries = append(f.queries, q)
	q = strings.TrimSpace(q)
	res := input.LookupResult{Query: q}
	switch q {
	case "":
	case "65815966", "65.815.966/0001-56":
		res.CNPJRaiz = "65815966"
		res.Institution = &output.Institution{CNPJRaiz: "65815966", Nome: "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.",
			Segmento: "Sociedade de Crédito Direto", FonteNome: "unicad", UnicadSource: domain.SourceUnicadSociedades,
			EmFuncionamento: true, SituacaoIFData: "I", SR: "S5", TC: 1, UnicadFirst: "202608", UnicadLast: "202610",
			IFDataFirst: "202606", IFDataLast: "202606", CreditoTrabalhador: true, CreditoTrabalhadorDesde: "2025-03-20"}
		res.CTrab = []output.CTrabCurrent{{CNPJ: "65815966000156", Nome: "TMB SCD S/A", DataHabilitacao: "2025-03-20",
			Canal: "0800 000 0000", Site: "www.tmb.com.br"}}
		res.Events = []output.Event{
			{Evento: "credito_trabalhador.habilitacao", EventDate: "2025-03-20", DateKind: "habilitacao", Origin: "wayback",
				Detail: `{"cnpj":"65815966000156","data_habilitacao":"2025-03-20"}`},
			{Evento: "credito_trabalhador.descredenciamento", DateKind: "observado", DateFrom: "2025-04-25", DateTo: "2026-11-25", Origin: "wayback"},
			{Evento: "credito_trabalhador.data_alterada", EventDate: "2025-06-24", DateKind: "habilitacao", Origin: "live",
				Detail: `{"old":"2025-03-27","new":"2025-06-24"}`},
		}
		res.Names = []output.NameHistory{{Nome: "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", Fonte: "unicad", First: "202608", Last: "202610"}}
	case "99999999":
		res.CNPJRaiz = q
	case "boom":
		return res, errors.New("db down")
	}
	return res, nil
}

func snapshot() input.Snapshot {
	started := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	src := func(name string, k domain.Kind) domain.Source {
		return domain.Source{Name: name, Kind: k, Active: true}
	}
	return input.Snapshot{
		Enabled: true, Queued: 905, LastCheck: started,
		Sources: []output.SourceStatus{
			{Source: src(domain.SourceIFData, domain.KindOlindaQuarter), ByStatus: map[string]int{"done": 105, "empty": 1}, LatestDone: "202606", Rows: 500000},
			{Source: src(domain.SourceUnicadSociedades, domain.KindUnicadFile), ByStatus: map[string]int{"done": 229, "parse_error": 1, "error": 2}, LatestDone: "202610", Rows: 110098, LastFetched: started},
			{Source: src(domain.SourceBaaS, domain.KindOlindaSnapshot), ByStatus: map[string]int{"done": 1}, LatestDone: domain.PeriodCurrent, Rows: 3717},
			{Source: domain.Source{Name: domain.SourceDominios, Kind: domain.KindOlindaSnapshot}, ByStatus: map[string]int{}},
			{Source: src(domain.SourceCTrab, domain.KindHTMLSnapshot), ByStatus: map[string]int{"done": 3}, LatestDone: "2026-12-01",
				PageUpdated: "2026-12-01", Rows: 163, Unresolved: 11},
		},
		Runs: []output.RunView{{ID: "r1", Kind: "batch", Status: "partial", Started: started, Finished: started.Add(3 * time.Minute),
			ItemsSeen: 200, ItemsChanged: 199, RowsInserted: 98000,
			Summary: `{"counts":{"done":199,"parse_error":1},"errors":[{"source":"unicad_bancos","period":"200803","status":"parse_error","error":"zip must contain exactly one .xls or .xlsx"}],"warnings":["cnpj_invalid:unicad_bancos/200709:1"]}`}},
	}
}

func serve(t *testing.T, st input.Status, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	controller.RegisterRoutes(mux, st)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestPage_K29(t *testing.T) {
	rec := serve(t, &fakeStatus{snap: snapshot()}, "/bko/cadastro")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "<!doctype html>")
	for _, href := range []string{`href="/bko/feeds"`, `href="/bko/fulltext"`, `href="/bko/cadastro"`} {
		assert.Contains(t, body, href, "sidebar")
	}
	for _, want := range []string{
		"Bancos de investimento, desenvolvimento e sociedades", "unicad_sociedades", "IF.data cadastro (trimestral)",
		"10/2026", "06/2026", "110098", "905 itens na fila", "06/12/2026 12:00:00",
		"Domínios verificados (inativa)", `hx-get="/bko/cadastro/table"`, `hx-trigger="every 10s"`,
		`hx-get="/bko/cadastro/lookup"`, "parse_error: 1", "cnpj_invalid:unicad_bancos/200709:1",
		"ex.: unicad_bancos 200803: zip must contain exactly one", "3m0s", "bg-yellow-500",
		"Crédito do Trabalhador (MTE)", "01/12/2026", "163", "11 nomes da captura de 2025 sem CNPJ raiz",
	} {
		assert.Contains(t, body, want)
	}
	// The lookup lives outside the refreshing fragment.
	assert.Less(t, strings.Index(body, `id="cadastro-lookup"`), strings.Index(body, `id="cadastro-table"`))
}

func TestPage_WithQueryRendersLookup(t *testing.T) {
	rec := serve(t, &fakeStatus{snap: snapshot()}, "/bko/cadastro?cnpj=65815966")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.")
	assert.Contains(t, body, `value="65815966"`)
}

func TestTableFragment(t *testing.T) {
	rec := serve(t, &fakeStatus{snap: snapshot()}, "/bko/cadastro/table")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.NotContains(t, body, "<!doctype html>")
	assert.True(t, strings.HasPrefix(strings.TrimSpace(body), `<div id="cadastro-table"`))
}

func TestLookup_Found_K26_K27(t *testing.T) {
	st := &fakeStatus{snap: snapshot()}
	rec := serve(t, st, "/bko/cadastro/lookup?cnpj="+url.QueryEscape("65.815.966/0001-56"))
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.NotContains(t, body, "<!doctype html>")
	for _, want := range []string{
		"TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", "Sociedade de Crédito Direto", ">sim<", "I (inativa)", "S5",
		"08/2026 – 10/2026", "Histórico de nomes", "Bancos de investimento, desenvolvimento e sociedades",
		"habilitada desde 20/03/2025", "65.815.966/0001-56", "0800 000 0000", "www.tmb.com.br", "Eventos",
		"Habilitação no Crédito do Trabalhador", "Saiu da lista do Crédito do Trabalhador", "entre 25/04/2025 e 25/11/2026",
		"de 27/03/2025 para 24/06/2025", "Wayback Machine", "página do MTE",
	} {
		assert.Contains(t, body, want)
	}
	assert.Equal(t, []string{"65.815.966/0001-56"}, st.queries)
}

func TestLookup_NotFoundInvalidAndEmpty(t *testing.T) {
	body := serve(t, &fakeStatus{}, "/bko/cadastro/lookup?cnpj=99999999").Body.String()
	assert.Contains(t, body, "Nenhuma instituição com CNPJ raiz 99999999")
	body = serve(t, &fakeStatus{}, "/bko/cadastro/lookup?cnpj="+url.QueryEscape(`<script>x</script>`)).Body.String()
	assert.Contains(t, body, "não é um CNPJ")
	assert.NotContains(t, body, "<script>x", "escaped")
	body = serve(t, &fakeStatus{}, "/bko/cadastro/lookup").Body.String()
	assert.Equal(t, `<div id="cadastro-lookup"></div>`, strings.TrimSpace(body))

	st := &fakeStatus{}
	serve(t, st, "/bko/cadastro/lookup?cnpj="+strings.Repeat("1", 500))
	assert.Len(t, st.queries[0], 64, "long queries are cut")
}

func TestErrors(t *testing.T) {
	for _, path := range []string{"/bko/cadastro", "/bko/cadastro/table"} {
		rec := serve(t, &fakeStatus{err: errors.New("db down")}, path)
		assert.Equal(t, http.StatusInternalServerError, rec.Code, path)
	}
	rec := serve(t, &fakeStatus{snap: snapshot()}, "/bko/cadastro/lookup?cnpj=boom")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	rec = serve(t, &fakeStatus{snap: snapshot()}, "/bko/cadastro?cnpj=boom")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}
