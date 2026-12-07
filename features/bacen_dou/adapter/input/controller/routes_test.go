package controller_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_dou/adapter/input/controller"
	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/input"
	"bacen/features/bacen_dou/port/output"
)

type fakeStatus struct{ err error }

func (f fakeStatus) Snapshot(context.Context, int) (input.Snapshot, error) {
	start := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	return input.Snapshot{Enabled: true, LatestPublication: time.Date(2026, 12, 4, 0, 0, 0, 0, domain.BRT),
		Years: []output.YearStatus{{Year: 2026, Done: 11, Partial: 1, PagesRelevant: 230, PagesOther: 40, Decisions: 560, ParseErrors: 2,
			ByTipo: map[string]int{"capital": 300, "cancelamento": 90}}},
		Runs: []output.RunView{{Kind: "backfill", Status: "partial", Started: start, Finished: start.Add(5 * time.Minute),
			Summary: `{"searches":4,"pages_fetched":12,"pages_relevant":10,"decisions":33,"parse_errors":0,"errors":[],"warnings":["blocked"]}`}},
	}, f.err
}

func (f fakeStatus) Lookup(_ context.Context, q string) (input.LookupResult, error) {
	res := input.LookupResult{Query: q}
	switch q {
	case "92874270":
		res.CNPJRaiz = q
		res.Decisions = []output.DecisionView{{Processo: "317296", Instituicao: "Banco Digimais S.A.", Orgao: domain.OrgaoDeorf,
			Decisao: "Gerente-Técnico da GTSP3", DataDecisao: "2026-12-02", DataPublicacao: "2026-12-04", Tipos: []string{"capital"},
			CapitalDe: 104000000000, CapitalPara: 225426604800, Link: "https://pesquisa.in.gov.br/x"}}
	case "11111111":
		res.CNPJRaiz = q
	case "boom":
		return res, errors.New("db")
	}
	return res, nil
}

func serve(st input.Status, path string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	controller.RegisterRoutes(mux, st)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestPage_D16(t *testing.T) {
	rec := serve(fakeStatus{}, "/bko/dou")
	require.Equal(t, http.StatusOK, rec.Code)
	b := rec.Body.String()
	for _, want := range []string{`href="/bko/dou"`, "Última publicação lida: 04/12/2026", "560", "capital 300 · cancelamento 90",
		"buscas 4 · páginas 12 (10 com decisões) · decisões 33", "blocked", "5m0s", `hx-get="/bko/dou/table"`, `hx-get="/bko/dou/lookup"`} {
		assert.Contains(t, b, want)
	}
}

func TestLookup(t *testing.T) {
	b := serve(fakeStatus{}, "/bko/dou/lookup?cnpj=92874270").Body.String()
	for _, want := range []string{"317296", "Banco Digimais S.A.", "R$ 1.040.000.000,00 → R$ 2.254.266.048,00", "Deorf", "02/12/2026", "04/12/2026"} {
		assert.Contains(t, b, want)
	}
	assert.Contains(t, serve(fakeStatus{}, "/bko/dou/lookup?cnpj=11111111").Body.String(), "Nenhuma decisão")
	assert.Contains(t, serve(fakeStatus{}, "/bko/dou/lookup?cnpj=banco").Body.String(), "não é um CNPJ")
	assert.Equal(t, `<div id="dou-lookup"></div>`, strings.TrimSpace(serve(fakeStatus{}, "/bko/dou/lookup").Body.String()))
}

func TestErrors(t *testing.T) {
	assert.Equal(t, 500, serve(fakeStatus{err: errors.New("x")}, "/bko/dou").Code)
	assert.Equal(t, 500, serve(fakeStatus{}, "/bko/dou/lookup?cnpj=boom").Code)
}
