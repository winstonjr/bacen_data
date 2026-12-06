package service_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/input"
	"bacen/features/bacen_dou/port/output"
	"bacen/features/bacen_dou/service"
)

func text(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../testdata/text/" + name)
	require.NoError(t, err)
	return string(b)
}

func day(s string) time.Time { d, _ := time.ParseInLocation("2006-01-02", s, domain.BRT); return d }

func key(d string, p int) domain.PageKey { return domain.PageKey{Data: d, Jornal: "530", Pagina: p} }

type env struct {
	t     *testing.T
	ctx   context.Context
	clock *clock
	st    *fakeStore
	pt    *fakePortal
	svc   *service.Service
}

const contText = "Documento assinado digitalmente conforme MP nº 2.200-2 de 24/08/2001\n181\nSeção 3 ISSN 1677-7069 Nº 207, quinta-feira\n" +
	"Poupança e Investimento Grandes Rios (AGE de 1.10.2026). Decisão: Gerente-Técnico da GTPAR. Data: 3.11.2026.\nFULANO DE TAL\nChefe\nÁREA DE POLÍTICA MONETÁRIA"

// newEnv: from_month 2026-11, today Monday 07/12/2026. November has the cut
// page 180 (continued on 181) and page 98; December has page 150.
func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, ctx: context.Background(), clock: &clock{t: time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)}, st: newStore()}
	e.pt = &fakePortal{
		hits: map[string][]output.SearchHit{
			domain.TermStrict: {{Data: day("2026-11-05"), Jornal: "530", Pagina: 180}, {Data: day("2026-12-04"), Jornal: "530", Pagina: 150}},
			domain.TermLoose: {{Data: day("2026-11-05"), Jornal: "530", Pagina: 180}, {Data: day("2026-11-25"), Jornal: "530", Pagina: 98},
				{Data: day("2026-12-04"), Jornal: "530", Pagina: 150}},
		},
		pages: map[domain.PageKey]string{
			key("2026-11-05", 180): text(t, "dou3_20261105_p180_cut.txt"),
			key("2026-11-05", 181): contText,
			key("2026-11-25", 98):  text(t, "dou3_20261125_p98.txt"),
			key("2026-12-04", 150): text(t, "dou3_20261204_p150.txt"),
		},
		fail: map[domain.PageKey]bool{},
	}
	svc, err := service.New(service.Deps{Clock: e.clock, Settings: e.st, Months: e.st, Pages: e.st, Runs: e.st, Status: e.st,
		Portal: e.pt, Extractor: textExtractor{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	require.NoError(t, err)
	e.svc = svc
	require.NoError(t, svc.Bootstrap(e.ctx))
	e.st.set(domain.SettingFromMonth, "2026-11")
	return e
}

func (e *env) tick() input.TickResult {
	e.t.Helper()
	r, err := e.svc.Tick(e.ctx)
	require.NoError(e.t, err)
	return r
}

func TestNew_MissingDependency(t *testing.T) {
	_, err := service.New(service.Deps{})
	assert.Error(t, err)
}

func TestBackfill_D2_D7_D10(t *testing.T) {
	e := newEnv(t)
	r := e.tick()
	assert.Equal(t, domain.RunKindBackfill, r.Kind)
	assert.Equal(t, domain.RunOK, r.Status)
	assert.Equal(t, 4, r.Summary.Searches, "2 terms × (November, December)")
	assert.Equal(t, 4, r.Summary.PagesFetched, "180, its continuation 181, 98, 150")
	assert.Equal(t, 5*time.Second, e.pt.gap, "gap_seconds applied")

	st, _ := e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthDone, st["2026-11"].Status)
	assert.Equal(t, domain.MonthDone, st["2026-12"].Status)
	assert.Equal(t, 3, st["2026-11"].Fetched, "the continuation page counts in its month")

	// D7: the cut decision was completed with page 181.
	p := e.st.pages[key("2026-11-05", 180)]
	require.NotNil(t, p)
	assert.False(t, p.block.Cut)
	for _, d := range p.block.Decisions {
		assert.Empty(t, d.Flags, d.Processo)
	}
	// 181 was fetched once.
	n := 0
	for _, k := range e.pt.fetched {
		if k == key("2026-11-05", 181) {
			n++
		}
	}
	assert.Equal(t, 1, n)
	// Searches went month by month, oldest first.
	assert.Contains(t, e.pt.searches[0], "2026-11-01..2026-11-30")
	assert.Contains(t, e.pt.searches[2], "2026-12-01..2026-12-07", "the current month up to today")
}

func TestBatchLimitAndResume_D10(t *testing.T) {
	e := newEnv(t)
	e.st.set(domain.SettingBatchPages, "1")
	r := e.tick()
	assert.Equal(t, 2, r.Summary.PagesFetched, "page 180 and its continuation in one step")
	st, _ := e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthPartial, st["2026-11"].Status)
	_, ok := st["2026-12"]
	assert.False(t, ok, "December not searched yet")
	r = e.tick()
	assert.Equal(t, 1, r.Summary.PagesFetched)
	st, _ = e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthDone, st["2026-11"].Status)
	e.tick()
	st, _ = e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthDone, st["2026-12"].Status)
}

func TestDailyCheck_D11(t *testing.T) {
	e := newEnv(t)
	e.tick() // backfill
	// A new page appears on Monday 07/12.
	e.pt.hits[domain.TermLoose] = append(e.pt.hits[domain.TermLoose], output.SearchHit{Data: day("2026-12-07"), Jornal: "530", Pagina: 120})
	e.pt.pages[key("2026-12-07", 120)] = "EXTRATO DE CONTRATO nada"
	before := len(e.pt.fetched)
	r := e.tick()
	assert.Equal(t, domain.RunKindDaily, r.Kind)
	assert.Equal(t, 1, r.Summary.PagesFetched, "only the new page")
	assert.Equal(t, before+1, len(e.pt.fetched))
	assert.Contains(t, e.pt.searches[len(e.pt.searches)-1], "2026-12-01..2026-12-07", "last 5 business days")

	// The next tick within check_hours does nothing.
	e.clock.t = e.clock.t.Add(time.Hour)
	r = e.tick()
	assert.True(t, r.Idle)
	e.clock.t = e.clock.t.Add(12 * time.Hour)
	r = e.tick()
	assert.Equal(t, domain.RunKindDaily, r.Kind)
}

func TestFirewallStopsTheTick_D12(t *testing.T) {
	e := newEnv(t)
	e.pt.blockAll = true
	r := e.tick()
	assert.Equal(t, domain.RunPartial, r.Status)
	assert.Contains(t, r.Summary.Warnings, domain.WarnBlocked)
	assert.Equal(t, 1, len(e.pt.searches), "stopped at the first blocked request")
	assert.Equal(t, []string{"2026-11"}, e.st.failedSearch)
	st, _ := e.st.MonthStates(e.ctx)
	assert.False(t, st["2026-11"].NextAttemptAt.IsZero(), "backoff")
	e.pt.blockAll = false
	r = e.tick()
	assert.True(t, r.Idle, "the whole job pauses for block_cooldown_minutes")
	e.clock.t = e.clock.t.Add(16 * time.Minute)
	r = e.tick()
	assert.Equal(t, domain.RunKindBackfill, r.Kind, "after the cooldown, December can be searched")

	e2 := newEnv(t)
	e2.pt.blockPage = true
	r = e2.tick()
	assert.Contains(t, r.Summary.Warnings, domain.WarnBlocked)
	assert.Len(t, e2.pt.fetched, 1, "no page after the blocked one")
	assert.Len(t, e2.st.failedPages, 1)
}

func TestPageFailureBacksOff(t *testing.T) {
	e := newEnv(t)
	e.pt.fail[key("2026-11-25", 98)] = true
	r := e.tick()
	assert.Equal(t, domain.RunPartial, r.Status)
	require.Len(t, r.Summary.Errors, 1)
	st, _ := e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthPartial, st["2026-11"].Status)
	assert.Equal(t, domain.MonthDone, st["2026-12"].Status, "the other pages went on")
	delete(e.pt.fail, key("2026-11-25", 98))
	e.clock.t = e.clock.t.Add(2 * time.Hour)
	e.tick()
	st, _ = e.st.MonthStates(e.ctx)
	assert.Equal(t, domain.MonthDone, st["2026-11"].Status)
}

func TestReparse_D8(t *testing.T) {
	e := newEnv(t)
	e.tick()
	fetched := len(e.pt.fetched)
	next := domain.ParserVersion + 1
	e.st.set(domain.SettingParserVersion, strconv.Itoa(next))
	r := e.tick()
	assert.Equal(t, domain.RunKindReparse, r.Kind)
	assert.Equal(t, fetched, len(e.pt.fetched), "no download")
	assert.Equal(t, next, e.st.pages[key("2026-12-04", 150)].version)
	assert.Equal(t, 9, r.Summary.Decisions, "3 on each relevant page (180 completed by 181, 98, 150)")
}

func TestDisabled(t *testing.T) {
	e := newEnv(t)
	e.st.set(domain.SettingEnabled, "0")
	r := e.tick()
	assert.True(t, r.Disabled)
	assert.Empty(t, e.pt.searches)
}

func TestStatusAndLookup_D16(t *testing.T) {
	e := newEnv(t)
	snap, err := e.svc.Snapshot(e.ctx, 5)
	require.NoError(t, err)
	assert.True(t, snap.Enabled)
	assert.Len(t, snap.Years, 1)
	res, err := e.svc.Lookup(e.ctx, "92.874.270/0001-40")
	require.NoError(t, err)
	assert.Equal(t, "92874270", res.CNPJRaiz)
	assert.Len(t, res.Decisions, 1)
	res, err = e.svc.Lookup(e.ctx, "banco")
	require.NoError(t, err)
	assert.Empty(t, res.CNPJRaiz)
}
