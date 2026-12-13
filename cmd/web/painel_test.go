package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appinput "bacen/features/bacen_app/port/input"
	appoutput "bacen/features/bacen_app/port/output"
	appservice "bacen/features/bacen_app/service"
	cadomain "bacen/features/bacen_cadastro/domain"
	cadinput "bacen/features/bacen_cadastro/port/input"
	cadoutput "bacen/features/bacen_cadastro/port/output"
	doudomain "bacen/features/bacen_dou/domain"
	douinput "bacen/features/bacen_dou/port/input"
	dououtput "bacen/features/bacen_dou/port/output"
	ftinput "bacen/features/bacen_fulltext/port/input"
	ftoutput "bacen/features/bacen_fulltext/port/output"
	refinput "bacen/features/bacen_refined/port/input"
	refoutput "bacen/features/bacen_refined/port/output"
	rssdomain "bacen/features/bacen_rss/domain"
	rssinput "bacen/features/bacen_rss/port/input"
	pd "bacen/features/bko_painel/domain"
)

// TestEndToEndPainel: docs/specs/bko_painel.md P1, P2, P11–P13 through the
// guarded handler.
func TestEndToEndPainel(t *testing.T) {
	appservice.BcryptCost = 4
	a, _, ctx := setup(t)

	// P1: "/" goes to /app (P-D2).
	anon := guardedBrowser(t, a)
	code, _, hdr := anon.do("GET", "/", nil)
	assert.Equal(t, http.StatusFound, code)
	assert.Equal(t, "/app", hdr.Get("Location"))

	link, _, _, err := a.appSvc.EnsureOperator(ctx, "op@example.com", "Op")
	require.NoError(t, err)

	// P2: guarded like every /bko page.
	code, _, hdr = anon.do("GET", "/bko", nil)
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/entrar?next=%2Fbko", hdr.Get("Location"))
	code, _, hdr = anon.doHX("GET", "/bko/painel", nil, map[string]string{"HX-Request": "true"})
	assert.Equal(t, http.StatusUnauthorized, code, "P11: fragment without a session")
	assert.True(t, strings.HasPrefix(hdr.Get("HX-Redirect"), "/app/entrar?next="))

	op := guardedBrowser(t, a)
	op.setPassword(link[strings.Index(link, "/app/"):])

	// P1: /bko and /bko/ show the dashboard, "Painel" first and active.
	for _, path := range []string{"/bko", "/bko/"} {
		code, body, _ := op.do("GET", path, nil)
		require.Equal(t, http.StatusOK, code, path)
		assert.Contains(t, body, "<title>Painel")
		first := strings.Index(body, `<li class="w-full h-full py-3 px-2 border-b border-light-border bg-white"`)
		require.Greater(t, first, 0, "an active sidebar item")
		assert.True(t, strings.HasPrefix(body[first:][strings.Index(body[first:], "href="):], `href="/bko"`), "Painel is the active item")
		assert.Less(t, strings.Index(body, `href="/bko"`), strings.Index(body, `href="/bko/feeds"`), "Painel is first")
		// P12: every card links to its page.
		for _, want := range []string{`id="card-feeds" href="/bko/feeds"`, `id="card-fulltext" href="/bko/fulltext"`,
			`id="card-cadastro" href="/bko/cadastro"`, `id="card-dou" href="/bko/dou"`, `id="card-refined" href="/bko/refined"`,
			`id="card-index" href="/app/busca"`} {
			assert.Contains(t, body, want, path)
		}
		// P13: "Atualizar" re-reads the fragment and locks for 2 minutes.
		assert.Contains(t, body, `id="painel-atualizar"`)
		assert.Contains(t, body, `hx-get="/bko/painel" hx-target="#painel-cards"`)
		assert.Contains(t, body, "var LOCK = 120;")
	}

	// P11: the fragment refreshes itself every 30 s and has no layout.
	code, body, _ := op.doHX("GET", "/bko/painel", nil, map[string]string{"HX-Request": "true"})
	require.Equal(t, http.StatusOK, code)
	assert.True(t, strings.HasPrefix(strings.TrimSpace(body), `<div id="painel-cards" hx-get="/bko/painel" hx-trigger="every 30s"`))
	assert.NotContains(t, body, "<html")
	// A fresh database: feeds wait for their backfill and nothing else has run.
	assert.Contains(t, body, `id="card-feeds" href="/bko/feeds" data-state="em_carga"`)
	assert.Contains(t, body, `id="card-refined" href="/bko/refined" data-state="atrasado"`)
	assert.Contains(t, body, "precisam de atenção")
}

// ---- adapter rules (§3.2) with fake status ports ----

var pnow = time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)

type fakeRSS struct {
	rssinput.Status
	list []rssdomain.FeedStatus
}

func (f fakeRSS) ListStatus(context.Context) ([]rssdomain.FeedStatus, error) { return f.list, nil }

func feed(slug string, every time.Duration, polled time.Time, st rssdomain.BackfillStatus, run rssdomain.RunStatus) rssdomain.FeedStatus {
	return rssdomain.FeedStatus{Feed: rssdomain.Feed{Slug: slug, Active: true}, PollEvery: every, CurrentRows: 10,
		State: rssdomain.FeedState{Status: st, LastPolledAt: polled, LastSuccessAt: polled}, LatestStatus: run,
		LastNewAt: polled.Add(-time.Hour)}
}

func TestPainelRSS(t *testing.T) {
	ok := feed("noticias", 10*time.Minute, pnow.Add(-5*time.Minute), rssdomain.BackfillDone, rssdomain.RunOK)
	r, err := rssReport(context.Background(), fakeRSS{list: []rssdomain.FeedStatus{ok}}, pnow)
	require.NoError(t, err)
	assert.Equal(t, pd.EmDia, pd.Evaluate(&r, pnow), "P3")
	assert.Equal(t, pnow.Add(-5*time.Minute), r.LastCheck)
	assert.Equal(t, pnow.Add(-65*time.Minute), r.LastNew)

	// P4: polls every 10 min, last polled 45 min ago.
	late := feed("normativos", 10*time.Minute, pnow.Add(-45*time.Minute), rssdomain.BackfillDone, rssdomain.RunOK)
	inactive := feed("velho", time.Minute, time.Time{}, rssdomain.BackfillDone, rssdomain.RunError)
	inactive.Feed.Active = false
	r, _ = rssReport(context.Background(), fakeRSS{list: []rssdomain.FeedStatus{ok, late, inactive}}, pnow)
	assert.Equal(t, pd.Atrasado, pd.Evaluate(&r, pnow))
	assert.Contains(t, r.Late, "normativos")

	failing := feed("ptax", 10*time.Minute, pnow, rssdomain.BackfillDone, rssdomain.RunError)
	r, _ = rssReport(context.Background(), fakeRSS{list: []rssdomain.FeedStatus{ok, failing}}, pnow)
	assert.Equal(t, pd.Erro, pd.Evaluate(&r, pnow))
	assert.Contains(t, r.Error, "ptax")

	// A feed in backfill is loading, not late.
	bf := feed("sml", 10*time.Minute, time.Time{}, rssdomain.BackfillInProgress, "")
	r, _ = rssReport(context.Background(), fakeRSS{list: []rssdomain.FeedStatus{ok, bf}}, pnow)
	assert.Equal(t, pd.EmCarga, pd.Evaluate(&r, pnow))
}

type fakeFT struct{ snap ftinput.Snapshot }

func (f fakeFT) Snapshot(context.Context, int) (ftinput.Snapshot, error) { return f.snap, nil }

func TestPainelFullText(t *testing.T) {
	// P6: 1200 pending of 60000.
	snap := ftinput.Snapshot{Enabled: true, TotalPending: 1200, ETA: 2 * time.Hour,
		Sources: []ftinput.SourceStatus{{Total: 60000, Done: 58800, Pending: 1200}},
		Runs: []ftoutput.RunView{
			{Kind: "batch", Status: "ok", Finished: pnow.Add(-time.Minute), DocsInserted: 3},
			{Kind: "change_check", Status: "ok", Finished: pnow.Add(-30 * time.Minute)},
		}}
	r, _ := ftReport(context.Background(), fakeFT{snap})
	assert.Equal(t, pd.EmCarga, pd.Evaluate(&r, pnow))
	assert.Contains(t, r.Progress, "98%")
	assert.Contains(t, r.Progress, "ETA 2 h")
	assert.Equal(t, pnow.Add(-time.Minute), r.LastNew)

	// The latest change check failed: erro even though a later batch ran.
	snap.Runs = []ftoutput.RunView{
		{Kind: "batch", Status: "ok", Finished: pnow.Add(-time.Minute)},
		{Kind: "change_check", Status: "error", Finished: pnow.Add(-10 * time.Minute), Summary: `{"error":"timeout"}`},
		{Kind: "change_check", Status: "ok", Finished: pnow.Add(-70 * time.Minute)},
	}
	r, _ = ftReport(context.Background(), fakeFT{snap})
	assert.Equal(t, pd.Erro, pd.Evaluate(&r, pnow))
	assert.Equal(t, "Última execução change_check falhou: timeout", r.Error)

	snap.Enabled = false
	r, _ = ftReport(context.Background(), fakeFT{snap})
	assert.Equal(t, pd.Pausado, pd.Evaluate(&r, pnow))
}

type fakeCad struct {
	cadinput.Status
	snap cadinput.Snapshot
}

func (f fakeCad) Snapshot(context.Context, int) (cadinput.Snapshot, error) { return f.snap, nil }
func (f fakeCad) Settings(context.Context) (cadomain.Settings, error) {
	return cadomain.Settings{CheckInterval: 24 * time.Hour}, nil
}

func cadSrc(name string, errs int, fetched time.Time) cadoutput.SourceStatus {
	return cadoutput.SourceStatus{Source: cadomain.Source{Name: name, Active: true}, ByStatus: map[string]int{"done": 3, "error": errs},
		LatestDone: "2026-11", LastFetched: fetched, Rows: 100}
}

func TestPainelCadastro(t *testing.T) {
	snap := cadinput.Snapshot{Enabled: true, LastCheck: pnow.Add(-time.Hour), Sources: []cadoutput.SourceStatus{
		cadSrc(cadomain.SourceUnicadBancos, 0, pnow.Add(-2*time.Hour)),
		cadSrc(cadomain.SourceUnicadSociedades, 0, pnow.Add(-3*time.Hour)),
		cadSrc(cadomain.SourceIFData, 0, pnow.Add(-time.Hour)),
		cadSrc(cadomain.SourceCTrab, 1, pnow.Add(-time.Hour)),
	}}
	r, _ := cadReport(context.Background(), fakeCad{snap: snap})
	// P9: worst line wins; each line has its own state.
	assert.Equal(t, pd.Erro, pd.Evaluate(&r, pnow))
	require.Len(t, r.Lines, 3, "Unicad folders become one line; missing sources are skipped")
	assert.Equal(t, "Unicad", r.Lines[0].Name)
	assert.Equal(t, pnow.Add(-2*time.Hour), r.Lines[0].Report.LastNew)
	assert.Equal(t, []pd.State{pd.EmDia, pd.EmDia, pd.Erro}, []pd.State{r.Lines[0].State, r.Lines[1].State, r.Lines[2].State})

	// P7: paused.
	snap.Enabled = false
	r, _ = cadReport(context.Background(), fakeCad{snap: snap})
	assert.Equal(t, pd.Pausado, pd.Evaluate(&r, pnow))

	// Late after 2× the check interval.
	snap.Enabled, snap.LastCheck = true, pnow.Add(-49*time.Hour)
	snap.Sources = snap.Sources[:3]
	r, _ = cadReport(context.Background(), fakeCad{snap: snap})
	assert.Equal(t, pd.Atrasado, pd.Evaluate(&r, pnow))
}

type fakeDOU struct {
	douinput.Status
	snap douinput.Snapshot
}

func (f fakeDOU) Snapshot(context.Context, int) (douinput.Snapshot, error) { return f.snap, nil }
func (f fakeDOU) Settings(context.Context) (doudomain.Settings, error) {
	return doudomain.Settings{CheckEvery: 12 * time.Hour}, nil
}

func TestPainelDOU(t *testing.T) {
	// P5: the latest run failed with "firewall".
	snap := douinput.Snapshot{Enabled: true, LatestPublication: pnow.Add(-48 * time.Hour),
		Years: []dououtput.YearStatus{{Year: 2026, Done: 12, Decisions: 40}},
		Runs: []dououtput.RunView{
			{Kind: "daily", Status: "error", Finished: pnow.Add(-time.Hour), Summary: `{"errors":[{"item":"x","error":"firewall"}]}`},
			{Kind: "daily", Status: "ok", Finished: pnow.Add(-13 * time.Hour)},
		}}
	r, _ := douReport(context.Background(), fakeDOU{snap: snap})
	assert.Equal(t, pd.Erro, pd.Evaluate(&r, pnow))
	assert.Contains(t, r.Error, "firewall")
	assert.Equal(t, pnow.Add(-13*time.Hour), r.LastCheck)

	// Backfill: loading, never late.
	snap.Runs = snap.Runs[1:]
	snap.Runs[0].Finished = pnow.Add(-100 * time.Hour)
	snap.Years = append(snap.Years, dououtput.YearStatus{Year: 2025, Done: 6, Pending: 6})
	r, _ = douReport(context.Background(), fakeDOU{snap: snap})
	assert.Equal(t, pd.EmCarga, pd.Evaluate(&r, pnow))
	assert.Contains(t, r.Progress, "75% dos meses")

	// All months done: late after 2× check_hours.
	snap.Years = snap.Years[:1]
	r, _ = douReport(context.Background(), fakeDOU{snap: snap})
	assert.Equal(t, pd.Atrasado, pd.Evaluate(&r, pnow))
}

type fakeRef struct {
	refinput.Status
	h refinput.Health
}

func (f fakeRef) Health(context.Context) (refinput.Health, error) { return f.h, nil }

type fakeIdx struct {
	h   appinput.IndexHealth
	err error
}

func (f fakeIdx) IndexHealth(context.Context) (appinput.IndexHealth, error) { return f.h, f.err }

func TestPainelDerived(t *testing.T) {
	// P8: rules version 3 stored, code at 4.
	h := refinput.Health{Found: true, CodeVersion: 4, LastClassifiedAt: pnow.Add(-time.Hour),
		State: refoutput.State{RulesVersion: 3, LastRunAt: pnow.Add(-2 * time.Minute), Docs: 10}}
	r, _ := refReport(context.Background(), fakeRef{h: h})
	assert.Equal(t, pd.EmCarga, pd.Evaluate(&r, pnow))
	assert.Contains(t, r.Progress, "v3 → v4")

	h.State.RulesVersion = 4
	h.State.LastRunAt = pnow.Add(-31 * time.Minute)
	r, _ = refReport(context.Background(), fakeRef{h: h})
	assert.Equal(t, pd.Atrasado, pd.Evaluate(&r, pnow))

	ih := appinput.IndexHealth{Found: true, CodeVersion: 1, LastIndexedAt: pnow.Add(-time.Hour),
		State: appoutput.IndexState{Version: 1, LastRunAt: pnow.Add(-4 * time.Minute), LastError: "disk full"}}
	r, _ = indexReport(context.Background(), fakeIdx{h: ih})
	assert.Equal(t, pd.Erro, pd.Evaluate(&r, pnow))
	ih.State.LastError = ""
	r, _ = indexReport(context.Background(), fakeIdx{h: ih})
	assert.Equal(t, pd.EmDia, pd.Evaluate(&r, pnow))

	_, err := indexReport(context.Background(), fakeIdx{err: errors.New("db")})
	assert.Error(t, err)
}
