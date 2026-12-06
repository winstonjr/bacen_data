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

	"bacen/features/bacen_rss/adapter/input/controller"
	"bacen/features/bacen_rss/domain"
)

type fakeStatus struct {
	rows []domain.FeedStatus
	err  error
}

func (f fakeStatus) ListStatus(context.Context) ([]domain.FeedStatus, error) { return f.rows, f.err }
func (f fakeStatus) LatestSummary(_ context.Context, slug string) (domain.FeedStatus, error) {
	for _, r := range f.rows {
		if r.Feed.Slug == slug {
			return r, nil
		}
	}
	return domain.FeedStatus{}, errors.New("not found")
}

func fixture() fakeStatus {
	at := time.Date(2026, 12, 4, 14, 2, 0, 0, time.UTC)
	var sum domain.RunSummary
	sum.AddNew("21337", "Fórum Pix projeta avanços para 2027")
	sum.Warn("possible_gap")
	return fakeStatus{rows: []domain.FeedStatus{
		{Feed: domain.Feed{Slug: "noticias", Name: "Notícias", Category: "Notícias e notas", Active: true, HistoryStrategy: domain.HistoryServicoList},
			State: domain.FeedState{Status: domain.BackfillDone, LastSuccessAt: at}, CurrentRows: 120,
			LatestRunAt: at, LatestRunKind: domain.RunPoll, LatestStatus: domain.RunOK, LatestSummary: sum.JSON()},
		{Feed: domain.Feed{Slug: "focus", Name: "Relatório Focus", Category: "Publicações", Active: false},
			State: domain.FeedState{Status: domain.BackfillFailed, LastError: "HTTP 500"}},
	}}
}

func serve(t *testing.T, st fakeStatus, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	controller.RegisterRoutes(mux, st)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestFeedsPageShowsEveryFeed(t *testing.T) { // S32
	rec := serve(t, fixture(), "/bko/feeds")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "<!doctype html>")
	assert.Contains(t, body, "/static/js/htmx.min.js")
	for _, want := range []string{"Notícias", "Notícias e notas", "120", "done", "04/12/2026 11:02", "Relatório Focus", "failed", "HTTP 500", "poll ok"} {
		assert.Contains(t, body, want)
	}
	assert.Contains(t, body, `hx-trigger="every 10s"`)
	assert.Contains(t, body, `id="run-summary"`)
	// Shared nav (bacen_fulltext plan A2): both sections are linked.
	assert.Contains(t, body, `href="/bko/feeds"`)
	assert.Contains(t, body, `href="/bko/fulltext"`)
}

func TestTableFragmentHasNoLayout(t *testing.T) { // S32
	rec := serve(t, fixture(), "/bko/feeds/table")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.True(t, strings.HasPrefix(strings.TrimSpace(body), `<div id="feeds-table"`))
	assert.NotContains(t, body, "<html")
	assert.Contains(t, body, "2 feeds (1 ativos)")
}

func TestLatestRunSummary(t *testing.T) { // S15, S32
	rec := serve(t, fixture(), "/bko/feeds/noticias/runs/latest")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "21337")
	assert.Contains(t, body, "Fórum Pix projeta avanços para 2027")
	assert.Contains(t, body, "possible_gap")
	assert.NotContains(t, body, "<html")

	rec = serve(t, fixture(), "/bko/feeds/focus/runs/latest")
	assert.Contains(t, rec.Body.String(), "Nenhuma execução concluída ainda.")

	assert.Equal(t, http.StatusNotFound, serve(t, fixture(), "/bko/feeds/nope/runs/latest").Code)
}

func TestRootRedirectsAndErrors(t *testing.T) {
	rec := serve(t, fixture(), "/")
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/bko/feeds", rec.Header().Get("Location"))
	assert.Equal(t, http.StatusInternalServerError, serve(t, fakeStatus{err: errors.New("db")}, "/bko/feeds").Code)
}
