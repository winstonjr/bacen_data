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

	"bacen/features/bacen_fulltext/adapter/input/controller"
	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/input"
	"bacen/features/bacen_fulltext/port/output"
)

type fakeStatus struct {
	snap input.Snapshot
	err  error
}

func (f fakeStatus) Snapshot(context.Context, int) (input.Snapshot, error) { return f.snap, f.err }

func snapshot() input.Snapshot {
	started := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	return input.Snapshot{
		Enabled: true, TotalPending: 51176, ETA: 51176 * time.Second,
		Sources: []input.SourceStatus{
			{FeedSlug: "atosecomunicados", Total: 46249, Pending: 38246, Done: 8000, Percent: 17.3,
				ByStatus: map[domain.Status]int{domain.StatusDone: 8000, domain.StatusNotFound: 3, domain.StatusIDMismatch: 1, domain.StatusError: 2}},
			{FeedSlug: "normativos", Total: 14930, Pending: 12930, Done: 2000, Percent: 13.4,
				ByStatus: map[domain.Status]int{domain.StatusDone: 1500, domain.StatusPDFOnly: 500, domain.StatusChanged: 4}},
		},
		Runs: []output.RunView{{ID: "r1", Kind: "batch", Status: "partial", Started: started, Finished: started.Add(52 * time.Second),
			DocsSeen: 50, DocsInserted: 48, FilesInserted: 1,
			Summary: `{"counts":{"done":48,"pdf_only":1,"not_found":1},"errors":[{"feed":"normativos","item_key":"40000","status":"not_found","error":"both endpoints returned an empty conteudo"}],"warnings":["unknown_type:Resolução Nova"]}`}},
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

func TestPage_S28(t *testing.T) {
	rec := serve(t, fakeStatus{snap: snapshot()}, "/bko/fulltext")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "<!doctype html>")
	assert.Contains(t, body, `href="/bko/feeds"`, "shared nav")
	assert.Contains(t, body, `href="/bko/fulltext"`)
	for _, want := range []string{
		"Atos e comunicados", "46249", "38246", "17.3%", "Normativos", "500", // pdf_only
		"10000 de 61179 documentos", "51176 pendentes", "≈ 14 h 13 min",
		"04/12/2026 12:00:00", // started 15:00 UTC, shown in BRT
		"52s", "partial", "not_found: 1", "unknown_type:Resolução Nova", "normativos 40000",
	} {
		assert.Contains(t, body, want)
	}
	assert.Contains(t, body, `hx-trigger="every 10s"`)
	assert.Contains(t, body, `width: 17%`)
}

func TestTable_FragmentOnly(t *testing.T) {
	rec := serve(t, fakeStatus{snap: snapshot()}, "/bko/fulltext/table")
	require.Equal(t, http.StatusOK, rec.Code)
	body := strings.TrimSpace(rec.Body.String())
	assert.True(t, strings.HasPrefix(body, `<div id="fulltext-table"`))
	assert.NotContains(t, body, "<html")
}

func TestPage_DisabledAndEmpty(t *testing.T) {
	rec := serve(t, fakeStatus{snap: input.Snapshot{}}, "/bko/fulltext/table")
	body := rec.Body.String()
	assert.Contains(t, body, "desativado")
	assert.Contains(t, body, "Nenhuma execução ainda.")
	assert.NotContains(t, body, "tempo restante")
}

func TestPage_Error(t *testing.T) {
	rec := serve(t, fakeStatus{err: errors.New("db locked")}, "/bko/fulltext")
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "db locked")
}

func TestFormatETA(t *testing.T) {
	assert.Equal(t, "", controller.FormatETA(0))
	assert.Equal(t, "< 1 min", controller.FormatETA(20*time.Second))
	assert.Equal(t, "≈ 3 min", controller.FormatETA(3*time.Minute))
	assert.Equal(t, "≈ 17 h 05 min", controller.FormatETA(17*time.Hour+5*time.Minute))
}
