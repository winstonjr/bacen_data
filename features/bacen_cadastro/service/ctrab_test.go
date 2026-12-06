package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

// fakeCT implements CTrabRepo, PageFetcher, WaybackClient and CTrabParser.
// Pages are keyed by their body; the parser returns what was registered.
type fakeCT struct {
	mu        sync.Mutex
	live      string
	liveErr   error
	caps      []string
	capsErr   error
	captures  map[string]string // timestamp → body
	pages     map[string]domain.CTrabPage
	parseErrs map[string]error
	names     [][2]string
	saveErr   error
	saves     []output.CTrabSave
	capCalls  int
}

func newCT() *fakeCT {
	return &fakeCT{captures: map[string]string{}, pages: map[string]domain.CTrabPage{}, parseErrs: map[string]error{}}
}

func (f *fakeCT) CTrabPage(context.Context) ([]byte, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return []byte(f.live), domain.CTrabURL, f.liveErr
}

func (f *fakeCT) Captures(context.Context, string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.capCalls++
	return f.caps, f.capsErr
}

func (f *fakeCT) Capture(_ context.Context, ts, _ string) ([]byte, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.captures[ts]
	if !ok {
		return nil, "", &output.FetchError{URL: ts, Status: 503, Err: errors.New("unavailable")}
	}
	return []byte(b), "https://web.archive.org/web/" + ts + "id_/x", nil
}

func (f *fakeCT) CTrab(page []byte, origin string) (domain.CTrabPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.parseErrs[string(page)]; err != nil {
		return domain.CTrabPage{}, err
	}
	p := f.pages[string(page)]
	if p.Layout == domain.CTrabLayoutV1 && origin == domain.OriginLive {
		return domain.CTrabPage{}, errors.New("unexpected header: no table")
	}
	// Return a copy: the service resolves names in place.
	p.Rows = append([]domain.CTrabRow(nil), p.Rows...)
	return p, nil
}

func (f *fakeCT) SaveCTrab(_ context.Context, s output.CTrabSave) (output.CTrabResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return output.CTrabResult{}, f.saveErr
	}
	f.saves = append(f.saves, s)
	return output.CTrabResult{Snapshot: output.SnapshotResult{Inserted: len(s.Rows)}}, nil
}

func (f *fakeCT) CTrabNames(context.Context) ([][2]string, error) { return f.names, nil }

func (f *fakeCT) CTrabLiveExists(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.saves {
		if s.Origin == domain.OriginLive && s.ParseError == "" {
			return true, nil
		}
	}
	return false, nil
}

func ctPage(layout, updated string, rows ...domain.CTrabRow) domain.CTrabPage {
	return domain.CTrabPage{Layout: layout, PageUpdated: updated, Rows: rows}
}

func TestCTrab_BackfillThenLive_T11_T12(t *testing.T) {
	e := newEnv(t, domain.SourceCTrab)
	e.ct.caps = []string{"20261125041728", "20250425201308"}
	e.ct.captures["20250425201308"] = "v1"
	e.ct.captures["20261125041728"] = "v2"
	e.ct.live = "live"
	e.ct.pages["v1"] = ctPage(domain.CTrabLayoutV1, "", domain.CTrabRow{Nome: "BANCO MASTER S.A"},
		domain.CTrabRow{Nome: "COOP X"}, domain.CTrabRow{Nome: "COOPERTIVA Y"})
	e.ct.pages["v2"] = ctPage(domain.CTrabLayoutV2, "2026-11-12",
		domain.CTrabRow{CNPJ: "54647259000158", CNPJRaiz: "54647259", Nome: "321"})
	e.ct.pages["live"] = ctPage(domain.CTrabLayoutV2, "2026-12-01",
		domain.CTrabRow{CNPJ: "54647259000158", CNPJRaiz: "54647259", Nome: "321"})
	e.ct.names = [][2]string{{"33923798", "BANCO MASTER S.A."}, {"11111111", "COOP X"}, {"22222222", "COOP X LTDA"}}

	// T11: the check queues both captures and no live item.
	assert.Equal(t, 2, e.check())
	processed, remaining := e.batch()
	assert.Equal(t, 2, processed)
	assert.Zero(t, remaining)
	require.Len(t, e.ct.saves, 2)
	v1, v2 := e.ct.saves[0], e.ct.saves[1]
	assert.Equal(t, "wb:20250425201308", v1.Period, "oldest first")
	assert.Equal(t, domain.OriginWayback, v1.Origin)
	assert.Equal(t, time.Date(2025, 4, 25, 20, 13, 8, 0, time.UTC), v1.Now, "snapshot time is the capture time")
	assert.Equal(t, domain.BytesHash([]byte("v1")), v1.SHA256)
	assert.Equal(t, "wb:20261125041728", v2.Period)

	// T12: names resolved before saving; unresolved ones flagged and counted.
	require.Len(t, v1.Page.Rows, 3)
	assert.Equal(t, "33923798", v1.Page.Rows[0].CNPJRaiz)
	assert.True(t, v1.Page.Rows[1].HasFlag(domain.FlagNameAmbiguous))
	assert.True(t, v1.Page.Rows[2].HasFlag(domain.FlagNameUnresolved))
	assert.Len(t, v1.Rows, 3)
	assert.Equal(t, "33923798", v1.Rows[0].CNPJRaiz)
	batch := e.st.lastRun(domain.RunKindBatch)
	assert.Contains(t, batch.Summary.Warnings, domain.WarnUnresolvedNames+"2")
	assert.Contains(t, batch.Summary.Warnings, domain.WarnPageUpdated+"2026-11-12")

	// The captures are in cad_state now (the fake store keeps states from
	// MarkFailed only, so record them as done like the real store would).
	e.st.putState(domain.State{Source: domain.SourceCTrab, Period: "wb:20250425201308", Status: domain.StatusDone})
	e.st.putState(domain.State{Source: domain.SourceCTrab, Period: "wb:20261125041728", Status: domain.StatusDone})

	// Next check: live only.
	assert.Equal(t, 1, e.check())
	e.batch()
	require.Len(t, e.ct.saves, 3)
	assert.Equal(t, domain.PeriodCurrent, e.ct.saves[2].Period)
	assert.Equal(t, domain.OriginLive, e.ct.saves[2].Origin)
	assert.Equal(t, now, e.ct.saves[2].Now)

	// T15: a live snapshot exists → no CDX call, warning.
	calls := e.ct.capCalls
	assert.Equal(t, 1, e.check())
	assert.Equal(t, calls, e.ct.capCalls)
	assert.Contains(t, e.st.lastRun(domain.RunKindCheck).Summary.Warnings, domain.WarnWaybackSkipped)
}

func TestCTrab_CDXFailureHoldsLive(t *testing.T) {
	e := newEnv(t, domain.SourceCTrab)
	e.ct.capsErr = errors.New("archive down")
	assert.Equal(t, 0, e.check())
	run := e.st.lastRun(domain.RunKindCheck)
	assert.Equal(t, domain.RunPartial, run.Status)
	require.NotEmpty(t, run.Summary.Errors)
	assert.Contains(t, run.Summary.Errors[0].Error, "wayback captures")

	e.st.set(domain.SettingCTWayback, "0")
	assert.Equal(t, 1, e.check(), "backfill off: live only")
}

func TestCTrab_ParseError_T2_T14(t *testing.T) {
	e := newEnv(t, domain.SourceCTrab)
	e.st.set(domain.SettingCTWayback, "0")
	e.ct.live = "redesigned"
	e.ct.parseErrs["redesigned"] = errors.New(`unexpected header: ["x"]`)
	e.check()
	e.batch()
	require.Len(t, e.ct.saves, 1)
	assert.Equal(t, `unexpected header: ["x"]`, e.ct.saves[0].ParseError)
	assert.Empty(t, e.ct.saves[0].Rows)
	assert.Equal(t, domain.RunPartial, e.st.lastRun(domain.RunKindBatch).Status)

	// T14: the old layout from the live page is a parse error too.
	e.ct.live = "old"
	e.ct.pages["old"] = ctPage(domain.CTrabLayoutV1, "", domain.CTrabRow{Nome: "X"})
	e.check()
	e.batch()
	require.Len(t, e.ct.saves, 2)
	assert.Contains(t, e.ct.saves[1].ParseError, "unexpected header")

	// Duplicate keys reject the page as a parse error.
	e.ct.live = "dup"
	r := domain.CTrabRow{CNPJ: "54647259000158", CNPJRaiz: "54647259", Nome: "321"}
	e.ct.pages["dup"] = ctPage(domain.CTrabLayoutV2, "", r, r)
	e.check()
	e.batch()
	assert.Contains(t, e.ct.saves[2].ParseError, "duplicate")
}

func TestCTrab_TruncatedAndFetchErrorBackoff_T10(t *testing.T) {
	e := newEnv(t, domain.SourceCTrab)
	e.st.set(domain.SettingCTWayback, "0")
	e.ct.live = "short"
	e.ct.pages["short"] = ctPage(domain.CTrabLayoutV2, "", domain.CTrabRow{CNPJ: "54647259000158", CNPJRaiz: "54647259"})
	e.ct.saveErr = domain.ErrTruncatedPage
	e.check()
	e.batch()
	st, ok := e.st.state(domain.SourceCTrab, domain.PeriodCurrent)
	require.True(t, ok)
	assert.Equal(t, domain.StatusError, st.Status)
	assert.Equal(t, 1, st.Attempts)
	assert.Equal(t, 0, e.check(), "waits for backoff")

	e.clock.Add(2 * time.Hour)
	e.ct.saveErr = nil
	e.ct.liveErr = &output.FetchError{URL: domain.CTrabURL, Status: 502, Err: errors.New("bad gateway")}
	assert.Equal(t, 1, e.check())
	e.batch()
	st, _ = e.st.state(domain.SourceCTrab, domain.PeriodCurrent)
	assert.Equal(t, 2, st.Attempts)
	assert.Equal(t, 502, e.st.failures[len(e.st.failures)-1].HTTPStatus)
}

func TestCTrab_WaybackCaptureFailureRetries(t *testing.T) {
	e := newEnv(t, domain.SourceCTrab)
	e.ct.caps = []string{"20250425201308"} // capture not served → 503
	assert.Equal(t, 1, e.check())
	e.batch()
	st, ok := e.st.state(domain.SourceCTrab, "wb:20250425201308")
	require.True(t, ok)
	assert.Equal(t, domain.StatusError, st.Status)
	assert.Equal(t, 0, e.check(), "capture in backoff holds the live item back")
}

func TestLookup_IncludesCTrab_T16(t *testing.T) {
	e := newEnv(t)
	res, err := e.svc.Lookup(e.ctx, "65.815.966/0001-56")
	require.NoError(t, err)
	require.Len(t, res.CTrab, 1)
	require.Len(t, res.Events, 1)
	res, err = e.svc.Lookup(e.ctx, "99999999")
	require.NoError(t, err)
	assert.Nil(t, res.CTrab)
}
