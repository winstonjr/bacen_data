package service_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
	"bacen/features/bacen_cadastro/service"
)

var now = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

const (
	pastaSoc   = "Bancos-investimentos-desenvolvimento-sociedade-corretoras"
	pastaCongl = "Conglomerados"
)

type env struct {
	t     *testing.T
	ctx   context.Context
	clock *clock
	st    *fakeStore
	bcb   *fakeBCB
	p     *fakeParser
	ct    *fakeCT
	svc   *service.Service
}

// newEnv bootstraps the service with only the named sources active.
func newEnv(t *testing.T, active ...string) *env {
	t.Helper()
	e := &env{t: t, ctx: context.Background(), clock: &clock{t: now}, st: newStore(), bcb: newBCB(), p: &fakeParser{version: 1}, ct: newCT()}
	svc, err := service.New(service.Deps{Clock: e.clock, Sources: e.st, Settings: e.st, State: e.st, Files: e.st,
		IFData: e.st, Snapshots: e.st, Runs: e.st, Status: e.st, Lister: e.bcb, Downloader: e.bcb, Quarters: e.bcb,
		Fetcher: e.bcb, Parser: e.p, CTrab: e.ct, CTrabPage: e.ct, Wayback: e.ct, CTrabParser: e.ct, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	require.NoError(t, err)
	e.svc = svc
	require.NoError(t, svc.Bootstrap(e.ctx))
	keep := map[string]bool{}
	for _, a := range active {
		keep[a] = true
	}
	for i := range e.st.sources {
		e.st.sources[i].Active = keep[e.st.sources[i].Name]
	}
	return e
}

func fileURL(pasta, period string) string { return "https://bcb/" + pasta + "/" + period + ".zip" }

// listFile lists a file for a pasta and serves its bytes.
func (e *env) listFile(pasta, period, content string, pub time.Time) domain.ListItem {
	it := domain.ListItem{URL: fileURL(pasta, period), Name: period + ".zip", Size: int64(len(content)), PublishedAt: pub, Period: period}
	e.bcb.lists[pasta] = append(e.bcb.lists[pasta], it)
	e.bcb.files[it.URL] = []byte(content)
	return it
}

func (e *env) check() int {
	e.t.Helper()
	res, err := e.svc.Check(e.ctx)
	require.NoError(e.t, err)
	return res.Due
}

func (e *env) batch() (int, int) {
	e.t.Helper()
	res, err := e.svc.RunBatch(e.ctx)
	require.NoError(e.t, err)
	return res.Processed, res.Remaining
}

func TestNew_MissingDependency(t *testing.T) {
	_, err := service.New(service.Deps{})
	assert.Error(t, err)
}

func TestBootstrap_SeedsAndClosesStaleRuns_K01_K25(t *testing.T) {
	e := newEnv(t)
	assert.Len(t, e.st.sources, 9)
	assert.Equal(t, "1", e.st.settings[domain.SettingEnabled])
	e.st.set(domain.SettingBatchSize, "5")
	e.st.stale = 2
	require.NoError(t, e.svc.Bootstrap(e.ctx))
	assert.Equal(t, "5", e.st.settings[domain.SettingBatchSize], "operator values survive a restart")
}

func TestTick_Disabled_K02(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadConglomerado, domain.SourceIFData, domain.SourceBaaS)
	e.listFile(pastaCongl, "202610", "rows:1", now)
	e.st.set(domain.SettingEnabled, "0")
	res, err := e.svc.Tick(e.ctx)
	require.NoError(t, err)
	assert.True(t, res.Disabled)
	assert.Zero(t, e.bcb.calls(), "no cadastro request")
	assert.Zero(t, e.st.countRuns(domain.RunKindCheck))
	b, err := e.svc.RunBatch(e.ctx)
	require.NoError(t, err)
	assert.Empty(t, b.RunID)
}

func TestCheck_UnknownFilesDueNewestFirst_K03(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadConglomerado)
	e.listFile(pastaCongl, "202608", "rows:1", now)
	e.listFile(pastaCongl, "202610", "rows:3", now)
	e.listFile(pastaCongl, "202609", "rows:2", now)
	assert.Equal(t, 3, e.check())
	processed, remaining := e.batch()
	assert.Equal(t, 3, processed)
	assert.Zero(t, remaining)
	assert.Equal(t, []string{fileURL(pastaCongl, "202610"), fileURL(pastaCongl, "202609"), fileURL(pastaCongl, "202608")}, e.bcb.downloaded)
	require.Len(t, e.st.saves, 3)
	assert.Equal(t, 3, len(e.st.saves[0].Conglomerados))
	assert.Equal(t, domain.ConglomeradoPrudencial, e.st.saves[0].Conglomerados[0].TipoConglomerado)
	assert.Equal(t, domain.BytesHash([]byte("rows:3")), e.st.saves[0].SHA256)
	assert.Equal(t, 1, e.st.saves[0].ParserVersion)
	run := e.st.lastRun(domain.RunKindBatch)
	assert.Equal(t, domain.RunOK, run.Status)
	assert.Equal(t, 6, run.RowsInserted)
	assert.Equal(t, 3, run.ItemsChanged)
	assert.Equal(t, 3, run.Summary.Counts[domain.StatusDone])
}

func TestCheck_UnchangedFileNotDownloaded_K04(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	e.listFile(pastaSoc, "202610", "rows:2", now)
	e.check()
	e.batch()
	e.bcb.downloaded = nil
	assert.Zero(t, e.check())
	p, _ := e.batch()
	assert.Zero(t, p)
	assert.Empty(t, e.bcb.downloaded)
}

func TestCheck_RepublishedFileDownloadedAgain_K05_K06(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	e.listFile(pastaSoc, "202610", "rows:2", now)
	e.check()
	e.batch()

	// K05: new date and new bytes.
	later := now.Add(48 * time.Hour)
	e.bcb.lists[pastaSoc] = nil
	e.listFile(pastaSoc, "202610", "rows:5", later)
	assert.Equal(t, 1, e.check())
	e.batch()
	require.Len(t, e.st.saves, 2)
	assert.True(t, e.st.saves[1].Item.PublishedAt.Equal(later))
	assert.Len(t, e.st.saves[1].Sedes, 5)
	assert.Equal(t, 1, e.st.lastRun(domain.RunKindBatch).ItemsChanged)

	// K06: a later date with the same bytes is downloaded and handed to the
	// store, which only refreshes the listing metadata (store test).
	evenLater := later.Add(24 * time.Hour)
	e.bcb.lists[pastaSoc][0].PublishedAt = evenLater
	assert.Equal(t, 1, e.check())
	e.batch()
	require.Len(t, e.st.saves, 3)
	assert.Equal(t, e.st.saves[1].SHA256, e.st.saves[2].SHA256)
	st, _ := e.st.state(domain.SourceUnicadSociedades, "202610")
	assert.True(t, st.PublishedAt.Equal(evenLater))
}

func TestBatch_Limit_K07(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	for i := range 500 {
		y, m := 1900+i/12, i%12+1
		e.listFile(pastaSoc, fmt.Sprintf("%04d%02d", y, m), "rows:1", now)
	}
	e.st.set(domain.SettingBatchSize, "200")
	res, err := e.svc.Tick(e.ctx)
	require.NoError(t, err)
	require.NotNil(t, res.Check)
	assert.Equal(t, 500, res.Check.Due)
	require.NotNil(t, res.Batch)
	assert.Equal(t, 200, res.Batch.Processed)
	assert.Equal(t, 300, res.Batch.Remaining)
	assert.Equal(t, fileURL(pastaSoc, "194108"), e.bcb.downloaded[0], "newest first")

	res, err = e.svc.Tick(e.ctx)
	require.NoError(t, err)
	assert.Nil(t, res.Check, "no new check before check_minutes")
	assert.Equal(t, 200, res.Batch.Processed)
	res, err = e.svc.Tick(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, 100, res.Batch.Processed)
	res, err = e.svc.Tick(e.ctx)
	require.NoError(t, err)
	assert.Nil(t, res.Batch, "nothing left: no empty run")
	assert.Len(t, e.bcb.downloaded, 500)
	assert.Equal(t, 1, e.st.countRuns(domain.RunKindCheck))

	// After check_minutes a new check runs.
	e.clock.Add(24 * time.Hour)
	res, err = e.svc.Tick(e.ctx)
	require.NoError(t, err)
	require.NotNil(t, res.Check)
	assert.Zero(t, res.Check.Due)
}

func TestProcess_ParseErrorStoresFile_K15(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadBancos)
	e.listFile("Bancos_comerciais-multiplos-caixa", "200803", "garbage", now)
	e.check()
	e.batch()
	require.Len(t, e.st.saves, 1)
	assert.Contains(t, e.st.saves[0].ParseError, "exactly one")
	assert.Equal(t, []byte("garbage"), e.st.saves[0].Zip, "the ZIP is stored")
	assert.Empty(t, e.st.saves[0].Sedes)
	run := e.st.lastRun(domain.RunKindBatch)
	assert.Equal(t, domain.RunPartial, run.Status)
	require.Len(t, run.Summary.Errors, 1)
	assert.Equal(t, domain.StatusParseError, run.Summary.Errors[0].Status)
	assert.Empty(t, e.st.failures, "a parse error is not a fetch failure: no backoff")
}

func TestCheck_ParserUpgradeReparsesWithoutDownload_K16(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadBancos)
	pasta := "Bancos_comerciais-multiplos-caixa"
	e.listFile(pasta, "200803", "garbage", now)
	e.check()
	e.batch()
	e.bcb.downloaded = nil

	// Same parser version: nothing to do.
	assert.Zero(t, e.check())

	// The new parser reads the stored file.
	e.p.version = 2
	e.st.mu.Lock()
	e.st.files[[2]string{domain.SourceUnicadBancos, "200803"}] = storedFile{sha: "x", zip: []byte("rows:4"), item: e.bcb.lists[pasta][0]}
	e.st.mu.Unlock()
	assert.Equal(t, 1, e.check())
	e.batch()
	assert.Empty(t, e.bcb.downloaded, "re-parsed from the kept ZIP")
	last := e.st.saves[len(e.st.saves)-1]
	assert.Len(t, last.Sedes, 4)
	assert.Equal(t, 2, last.ParserVersion)
	st, _ := e.st.state(domain.SourceUnicadBancos, "200803")
	assert.Equal(t, domain.StatusDone, st.Status)

	// A stored parse_error file no longer listed is re-parsed too, and an
	// operator can force it with a higher parser_version setting.
	e.bcb.lists[pasta] = nil
	e.st.mu.Lock()
	e.st.putState(domain.State{Source: domain.SourceUnicadBancos, Period: "200805", Status: domain.StatusParseError, ParserVersion: 2})
	e.st.files[[2]string{domain.SourceUnicadBancos, "200805"}] = storedFile{sha: "y", zip: []byte("rows:1"), item: domain.ListItem{URL: fileURL(pasta, "200805"), Period: "200805"}}
	e.st.mu.Unlock()
	assert.Zero(t, e.check())
	e.st.set(domain.SettingParserVersion, "3")
	assert.Equal(t, 1, e.check())
	e.batch()
	assert.Empty(t, e.bcb.downloaded)
	assert.Equal(t, 3, e.st.saves[len(e.st.saves)-1].ParserVersion)
}

func TestCheck_IFDataBackfill_K17(t *testing.T) {
	e := newEnv(t, domain.SourceIFData)
	e.st.set(domain.SettingIFDataFrom, "202503")
	assert.Equal(t, 8, e.check())
	e.batch()
	assert.Equal(t, []string{"202612", "202609", "202606", "202603", "202512", "202509", "202506", "202503"}, e.bcb.asked)
}

func TestProcess_EmptyQuarter_K18(t *testing.T) {
	e := newEnv(t, domain.SourceIFData)
	e.st.set(domain.SettingIFDataFrom, "202606")
	e.bcb.quarters["202606"] = []domain.IFDataRow{{CodInst: "65815966"}}
	e.check()
	e.batch()
	st, _ := e.st.state(domain.SourceIFData, "202609")
	assert.Equal(t, domain.StatusEmpty, st.Status)
	run := e.st.lastRun(domain.RunKindBatch)
	assert.Equal(t, domain.RunOK, run.Status, "an unpublished quarter is not an error")
	assert.Empty(t, e.st.failures)

	e.bcb.asked = nil
	e.check()
	e.batch()
	assert.Contains(t, e.bcb.asked, "202609", "requested again on the next check")
	assert.Contains(t, e.bcb.asked, "202612")
}

func TestCheck_RecheckLastQuarters_K19(t *testing.T) {
	e := newEnv(t, domain.SourceIFData)
	e.st.set(domain.SettingIFDataFrom, "202503")
	for _, q := range []string{"202503", "202506", "202509", "202512", "202603", "202606"} {
		e.st.putState(domain.State{Source: domain.SourceIFData, Period: q, Status: domain.StatusDone})
	}
	e.st.putState(domain.State{Source: domain.SourceIFData, Period: "202609", Status: domain.StatusEmpty})
	e.st.putState(domain.State{Source: domain.SourceIFData, Period: "202612", Status: domain.StatusEmpty})
	e.check()
	e.batch()
	assert.ElementsMatch(t, []string{"202612", "202609", "202606", "202603"}, e.bcb.asked)
}

func TestProcess_Snapshots_K22_K23(t *testing.T) {
	e := newEnv(t, domain.SourceBaaS, domain.SourceDominios, domain.SourceUnicadSociedades)
	e.listFile(pastaSoc, "202610", "rows:1", now)
	e.bcb.snaps[domain.SourceBaaS] = []domain.SnapshotRow{{Key: "A|B|2024-01-01"}}
	e.bcb.snapErr[domain.SourceDominios] = &output.FetchError{URL: "x", Status: 500, Err: errors.New("boom")}
	assert.Equal(t, 3, e.check())
	e.batch()
	assert.Equal(t, []string{domain.SourceBaaS, domain.SourceDominios}, e.bcb.snapped, "snapshots first")
	assert.Len(t, e.st.snapshots[domain.SourceBaaS], 1)
	_, saved := e.st.snapshots[domain.SourceDominios]
	assert.False(t, saved, "a failed snapshot never reaches the store, so nothing is removed")
	require.Len(t, e.st.failures, 1)
	assert.Equal(t, 500, e.st.failures[0].HTTPStatus)
	assert.Equal(t, domain.RunPartial, e.st.lastRun(domain.RunKindBatch).Status)

	// Snapshots are fetched once per check.
	e.bcb.snapped = nil
	e.check()
	e.batch()
	assert.Len(t, e.bcb.snapped, 2)
}

func TestProcess_DownloadFailureBackoff_K24(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	it := e.listFile(pastaSoc, "202610", "rows:1", now)
	e.bcb.fileErr[it.URL] = &output.FetchError{URL: it.URL, Status: 503, Err: errors.New("unavailable")}
	for range 3 {
		e.check()
		e.batch()
		e.clock.Add(time.Duration(1<<len(e.st.failures)) * time.Hour)
	}
	require.Len(t, e.st.failures, 3)
	st, _ := e.st.state(domain.SourceUnicadSociedades, "202610")
	assert.Equal(t, 3, st.Attempts)
	assert.Equal(t, 503, e.st.failures[2].HTTPStatus)
	assert.Equal(t, 168, e.st.failures[2].RetryMaxHours)
	run := e.st.lastRun(domain.RunKindBatch)
	assert.Equal(t, domain.RunPartial, run.Status, "item failures make a run partial, never error")
	assert.Equal(t, domain.StatusError, run.Summary.Errors[0].Status)

	// Not retried before the backoff elapses.
	e.st.mu.Lock()
	st = e.st.states[domain.SourceUnicadSociedades]["202610"]
	st.NextAttemptAt = e.clock.Now().Add(time.Hour)
	e.st.putState(st)
	e.st.mu.Unlock()
	assert.Zero(t, e.check())
}

func TestBatch_ShutdownMidItem_K25(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	e.listFile(pastaSoc, "202610", "rows:1", now)
	e.listFile(pastaSoc, "202609", "rows:1", now)
	e.check()
	ctx, cancel := context.WithCancel(e.ctx)
	e.bcb.onDownload = func(string) { cancel() }
	res, err := e.svc.RunBatch(ctx)
	require.NoError(t, err)
	assert.Zero(t, res.Processed)
	assert.Equal(t, 2, res.Remaining, "the interrupted item goes back to the queue")
	run := e.st.lastRun(domain.RunKindBatch)
	assert.Equal(t, domain.RunPartial, run.Status, "not error")
	assert.Contains(t, run.Summary.Warnings, domain.WarnInterrupted)
	assert.Empty(t, e.st.failures, "a shutdown is not a failure")
	assert.Empty(t, e.st.saves, "nothing half-written")

	e.bcb.onDownload = nil
	p, _ := e.batch()
	assert.Equal(t, 2, p)
}

func TestBatch_ShutdownDuringSave_K25(t *testing.T) {
	// Found by the live smoke test: the shutdown landed inside SaveQuarter.
	e := newEnv(t, domain.SourceIFData, domain.SourceUnicadSociedades)
	e.st.set(domain.SettingIFDataFrom, "202609")
	e.listFile(pastaSoc, "202610", "rows:1", now)
	e.check()
	ctx, cancel := context.WithCancel(e.ctx)
	e.st.beforeSave = cancel
	res, err := e.svc.RunBatch(ctx)
	require.NoError(t, err, "a shutdown is not a persistence failure")
	assert.Equal(t, domain.RunPartial, res.Status)
	assert.Zero(t, res.Processed)
	assert.Equal(t, 3, res.Remaining)
	run := e.st.lastRun(domain.RunKindBatch)
	assert.Equal(t, domain.RunPartial, run.Status)
	assert.Equal(t, []string{domain.WarnInterrupted}, run.Summary.Warnings)
	assert.Empty(t, e.st.failures)

	e.st.beforeSave = nil
	p, _ := e.batch()
	assert.Equal(t, 3, p)
}

func TestCheck_ListFailureOtherSourcesGoOn(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades, domain.SourceUnicadConglomerado)
	e.bcb.listErr[pastaSoc] = &output.FetchError{URL: "x", Status: 502, Err: errors.New("bad gateway")}
	e.listFile(pastaCongl, "202610", "rows:1", now)
	assert.Equal(t, 1, e.check())
	run := e.st.lastRun(domain.RunKindCheck)
	assert.Equal(t, domain.RunPartial, run.Status)
	require.Len(t, run.Summary.Errors, 1)
	assert.Contains(t, run.Summary.Errors[0].Error, pastaSoc)
	assert.Equal(t, 1, run.ItemsChanged)
}

func TestCheck_InterruptedKeepsPreviousQueue(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	e.listFile(pastaSoc, "202610", "rows:1", now)
	e.check()
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	res, err := e.svc.Check(ctx)
	require.NoError(t, err)
	assert.Zero(t, res.Due)
	assert.Contains(t, res.Summary.Warnings, domain.WarnInterrupted)
	assert.Equal(t, domain.RunPartial, e.st.lastRun(domain.RunKindCheck).Status)
	p, _ := e.batch()
	assert.Equal(t, 1, p, "the queue of the previous check is kept")
}

func TestBatch_PersistenceErrorAborts(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	e.listFile(pastaSoc, "202610", "rows:1", now)
	e.listFile(pastaSoc, "202609", "rows:1", now)
	e.check()
	e.st.saveErr = errors.New("disk full")
	res, err := e.svc.RunBatch(e.ctx)
	require.Error(t, err)
	assert.Equal(t, 2, res.Remaining)
	run := e.st.lastRun(domain.RunKindBatch)
	assert.Equal(t, domain.RunError, run.Status)
	assert.Equal(t, domain.RunError, res.Status)
	assert.True(t, strings.HasPrefix(run.Summary.Warnings[0], "aborted: "))
	assert.Empty(t, e.st.failures, "a store failure does not put the item into backoff")

	e.st.saveErr = nil
	p, _ := e.batch()
	assert.Equal(t, 2, p)
}

func TestProcess_Warnings(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	e.listFile(pastaSoc, "202610", "invalid:3", now)
	e.listFile(pastaSoc, "200803", "extra", now)
	e.check()
	e.batch()
	w := e.st.lastRun(domain.RunKindBatch).Summary.Warnings
	assert.Contains(t, w, domain.WarnCNPJInvalidPrefix+domain.SourceUnicadSociedades+"/202610:3")
	assert.Contains(t, w, domain.WarnZipExtraEntriesPrefix+domain.SourceUnicadSociedades+"/200803:2")
	assert.Equal(t, domain.RunOK, e.st.lastRun(domain.RunKindBatch).Status, "warnings do not make a run partial")
}

func TestCheck_InactiveSourcesSkipped(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	e.listFile(pastaCongl, "202610", "rows:1", now)
	e.listFile(pastaSoc, "202610", "rows:1", now)
	assert.Equal(t, 1, e.check())
	assert.Equal(t, []string{pastaSoc}, e.bcb.listed)
	assert.Empty(t, e.bcb.asked)
	assert.Empty(t, e.bcb.snapped)
}

func TestStatus_SnapshotAndLookup_K29(t *testing.T) {
	e := newEnv(t, domain.SourceUnicadSociedades)
	e.listFile(pastaSoc, "202610", "rows:1", now)
	e.check()
	snap, err := e.svc.Snapshot(e.ctx, 10)
	require.NoError(t, err)
	assert.True(t, snap.Enabled)
	assert.Equal(t, 1, snap.Queued)
	assert.Len(t, snap.Sources, 1)
	assert.Len(t, snap.Runs, 1)

	for _, q := range []string{"65815966", " 65.815.966 ", "65.815.966/0001-56", "65815966000156"} {
		res, err := e.svc.Lookup(e.ctx, q)
		require.NoError(t, err)
		assert.Equal(t, "65815966", res.CNPJRaiz, q)
		require.NotNil(t, res.Institution, q)
		assert.Equal(t, "TMB", res.Institution.Nome)
		assert.Len(t, res.Names, 1)
	}
	res, err := e.svc.Lookup(e.ctx, "12345")
	require.NoError(t, err)
	assert.Equal(t, "00012345", res.CNPJRaiz)
	assert.Nil(t, res.Institution)

	n := len(e.st.lookups)
	for _, q := range []string{"", "TMB", "6581596612345678"} {
		res, err := e.svc.Lookup(e.ctx, q)
		require.NoError(t, err)
		assert.Empty(t, res.CNPJRaiz, q)
		assert.Nil(t, res.Institution)
	}
	assert.Len(t, e.st.lookups, n, "a query that is not a CNPJ never reaches the store")
}
