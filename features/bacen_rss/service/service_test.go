package service_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
	"bacen/features/bacen_rss/service"
)

type env struct {
	ctx     context.Context
	store   *memStore
	fetcher *fakeFetcher
	hist    map[domain.HistoryStrategy]*fakeHistory
	index   *fakeIndex
	svc     *service.Service
	feeds   map[string]domain.Feed
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		ctx:     context.Background(),
		store:   newMemStore(),
		fetcher: &fakeFetcher{entries: map[string][]output.AtomEntry{}, errs: map[string]error{}},
		hist:    map[domain.HistoryStrategy]*fakeHistory{},
		index:   &fakeIndex{},
		feeds:   map[string]domain.Feed{},
	}
	hs := map[domain.HistoryStrategy]output.HistorySource{}
	for _, s := range []domain.HistoryStrategy{domain.HistoryNormativosSearch, domain.HistoryServicoList, domain.HistoryPTAXOlinda, domain.HistorySMLOlinda, domain.HistoryServicoAno} {
		h := &fakeHistory{pages: map[string]output.HistoryPage{}, errAt: map[string]error{}}
		e.hist[s], hs[s] = h, h
	}
	e.svc = service.New(service.Deps{
		Registry: e.store, Settings: e.store, Tables: e.store, Items: e.store, State: e.store, Runs: e.store,
		Status: e.store, Fetcher: e.fetcher, Index: e.index, History: hs,
		Clock: &fakeClock{t: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}, Log: quietLog(),
	})
	require.NoError(t, e.svc.Bootstrap(e.ctx))
	snap, err := e.svc.SyncRegistry(e.ctx)
	require.NoError(t, err)
	for _, f := range snap.Feeds {
		e.feeds[f.Slug] = f
	}
	return e
}

func (e *env) setState(slug string, st domain.BackfillStatus, cursor string) {
	s := e.store.state[slug]
	s.Status, s.Cursor = st, cursor
	e.store.state[slug] = s
}

var base = time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)

func entry(prefix string, n int) output.AtomEntry {
	id := prefix + "_" + strconv.Itoa(n)
	return output.AtomEntry{ID: id, Title: "Item " + strconv.Itoa(n), Updated: base.Add(time.Duration(n) * time.Minute),
		UpdatedRaw: "raw", Link: "https://www.bcb.gov.br//x/" + strconv.Itoa(n), ContentHTML: "<p>body " + strconv.Itoa(n) + "</p>",
		RawXML: "<entry><id>" + id + "</id></entry>"}
}

func entries(prefix string, from, to int) []output.AtomEntry { // newest first
	var out []output.AtomEntry
	for n := to; n >= from; n-- {
		out = append(out, entry(prefix, n))
	}
	return out
}

func histCand(n int) domain.Candidate {
	e := entry("x", n)
	return domain.Candidate{Key: domain.ItemKey(strconv.Itoa(n)), Title: e.Title, PublishedAt: e.Updated, Body: e.ContentHTML,
		RawFormat: domain.RawJSON, Raw: fmt.Sprintf(`{"Id":%d}`, n)}
}

func histCands(from, to int) []domain.Candidate { // newest first
	var out []domain.Candidate
	for n := to; n >= from; n-- {
		out = append(out, histCand(n))
	}
	return out
}

func keysOf(rows []*row, src domain.Source) map[domain.ItemKey]bool {
	out := map[domain.ItemKey]bool{}
	for _, r := range rows {
		if src == "" || r.Source == src {
			out[r.Key] = true
		}
	}
	return out
}

// ---------- registry & settings ----------

func TestBootstrapSeedsAndPreparesEveryFeed(t *testing.T) { // S01
	e := newEnv(t)
	assert.Len(t, e.feeds, 29)
	assert.Len(t, e.store.tables, 29)
	for slug := range e.feeds {
		assert.Equal(t, domain.BackfillPending, e.store.state[slug].Status)
	}
	assert.Equal(t, domain.DefaultSettingsMap(), e.store.settings)
}

func TestRestartKeepsRegistryEdits(t *testing.T) { // S02
	e := newEnv(t)
	for i := range e.store.feeds {
		if e.store.feeds[i].Slug == "focus" {
			e.store.feeds[i].Active = false
		}
	}
	e.store.settings["poll_interval_sec"] = "60"
	require.NoError(t, e.svc.Bootstrap(e.ctx))
	snap, err := e.svc.SyncRegistry(e.ctx)
	require.NoError(t, err)
	assert.Len(t, snap.Feeds, 28)
	assert.Equal(t, 60*time.Second, snap.Settings.PollInterval)
}

func TestNewRegistryRowIsPickedUpOnNextTick(t *testing.T) { // S03
	e := newEnv(t)
	for slug := range e.feeds {
		e.setState(slug, domain.BackfillDone, "")
	}
	e.store.feeds = append(e.store.feeds, domain.Feed{Slug: "novofeed", Name: "Novo", Category: "Publicações",
		Kind: domain.KindPublication, KeyRule: domain.KeyNumericSuffix, URL: "https://www.bcb.gov.br/api/feed/sitebcb/sitefeeds/novofeed",
		TableName: "rss_novofeed", HistoryStrategy: domain.HistoryNone, Active: true})

	snap, err := e.svc.SyncRegistry(e.ctx)
	require.NoError(t, err)
	assert.True(t, e.store.tables["rss_novofeed"])
	assert.Positive(t, e.store.viewRebuilds, "rss_publicacoes is rebuilt after the tables are ensured (A24)")
	assert.Equal(t, domain.BackfillPending, snap.States["novofeed"].Status)
	var needs []string
	for _, f := range snap.Feeds {
		if snap.States[f.Slug].Status.NeedsBackfill() {
			needs = append(needs, f.Slug)
		}
	}
	assert.Equal(t, []string{"novofeed"}, needs)
}

func TestInactiveFeedIsLeftOut(t *testing.T) { // S04
	e := newEnv(t)
	for i := range e.store.feeds {
		if e.store.feeds[i].Slug == "relatoriopoupanca" {
			e.store.feeds[i].Active = false
		}
	}
	snap, err := e.svc.SyncRegistry(e.ctx)
	require.NoError(t, err)
	for _, f := range snap.Feeds {
		assert.NotEqual(t, "relatoriopoupanca", f.Slug)
	}
	_, ok := snap.States["relatoriopoupanca"]
	assert.False(t, ok)
}

func TestInvalidRegistryRowIsReportedOnce(t *testing.T) { // S05
	e := newEnv(t)
	e.store.invalid["evil"] = fmt.Errorf("%w: %q", domain.ErrInvalidTableName, "rss_x; DROP TABLE feeds")
	_, err := e.svc.SyncRegistry(e.ctx)
	require.NoError(t, err)
	_, err = e.svc.SyncRegistry(e.ctx)
	require.NoError(t, err)
	runs := e.store.runsOf("evil", domain.RunRegistry)
	require.Len(t, runs, 1)
	assert.Equal(t, domain.RunError, runs[0].Status)
	assert.Contains(t, runs[0].Error, "invalid_table_name")
}

// ---------- backfill ----------

func TestFreshBackfillWalksNewestToOldestAndFinishes(t *testing.T) { // S07
	e := newEnv(t)
	h := e.hist[domain.HistoryNormativosSearch]
	h.pages[""] = output.HistoryPage{Items: histCands(53052, 53066), Next: "15"}
	h.pages["15"] = output.HistoryPage{Items: histCands(53037, 53051), Next: "30"}
	h.pages["30"] = output.HistoryPage{Items: nil, Next: "30", Done: true}

	require.NoError(t, e.svc.BackfillFeed(e.ctx, e.feeds["normativos"]))
	assert.Equal(t, []string{"", "15", "30"}, h.calls)
	assert.Equal(t, domain.BackfillDone, e.store.state["normativos"].Status)
	assert.False(t, e.store.state["normativos"].FinishedAt.IsZero())
	assert.Len(t, keysOf(e.store.rowsOf("rss_normativos"), domain.SourceBackfill), 30)
	runs := e.store.runsOf("normativos", domain.RunBackfill)
	require.Len(t, runs, 3, "one run per committed page")
	assert.Equal(t, 15, runs[0].ItemsInserted)
	assert.Len(t, runs[0].Summary.New, 15)
}

func TestBackfillHasNoDateFloor(t *testing.T) { // S08
	e := newEnv(t)
	h := e.hist[domain.HistoryNormativosSearch]
	old := histCand(1)
	old.PublishedAt = time.Date(1965, 3, 1, 0, 0, 0, 0, time.UTC)
	h.pages[""] = output.HistoryPage{Items: histCands(2, 3), Next: "a"}
	h.pages["a"] = output.HistoryPage{Items: []domain.Candidate{old}, Next: "b"}
	require.NoError(t, e.svc.BackfillFeed(e.ctx, e.feeds["normativos"]))

	oldest := time.Now()
	for _, r := range e.store.rowsOf("rss_normativos") {
		if r.PublishedAt.Before(oldest) {
			oldest = r.PublishedAt
		}
	}
	assert.Equal(t, 1965, oldest.Year())
}

func TestBackfillResumesFromCursor(t *testing.T) { // S10
	e := newEnv(t)
	e.setState("normativos", domain.BackfillInProgress, "300")
	h := e.hist[domain.HistoryNormativosSearch]
	h.pages["300"] = output.HistoryPage{Items: histCands(1, 5), Next: "315", Done: true}
	require.NoError(t, e.svc.BackfillFeed(e.ctx, e.feeds["normativos"]))
	assert.Equal(t, []string{"300"}, h.calls)
}

func TestBackfillFailureKeepsCursorAndResumes(t *testing.T) { // S11
	e := newEnv(t)
	h := e.hist[domain.HistoryServicoList]
	h.pages[""] = output.HistoryPage{Items: histCands(10, 20), Next: `{"page":4}`}
	h.errAt[`{"page":4}`] = &output.FetchError{URL: "u", Status: 500, Body: []byte("erro"), Err: errors.New("HTTP 500")}

	err := e.svc.BackfillFeed(e.ctx, e.feeds["noticias"])
	require.Error(t, err)
	st := e.store.state["noticias"]
	assert.Equal(t, domain.BackfillFailed, st.Status)
	assert.Equal(t, `{"page":4}`, st.Cursor)
	assert.Contains(t, st.LastError, "HTTP 500")
	runs := e.store.runsOf("noticias", domain.RunBackfill)
	assert.Equal(t, "erro", string(runs[len(runs)-1].RawErrorBody))

	delete(h.errAt, `{"page":4}`)
	h.pages[`{"page":4}`] = output.HistoryPage{Items: histCands(1, 9), Done: true}
	require.NoError(t, e.svc.BackfillFeed(e.ctx, e.feeds["noticias"]))
	assert.Equal(t, []string{"", `{"page":4}`, `{"page":4}`}, h.calls)
	assert.Equal(t, domain.BackfillDone, e.store.state["noticias"].Status)
	assert.Empty(t, e.store.state["noticias"].LastError)
}

func TestFinishedBackfillDoesNothing(t *testing.T) { // S12
	e := newEnv(t)
	e.setState("normativos", domain.BackfillDone, "x")
	e.setState("blogdobc", domain.BackfillUnavailable, "")
	require.NoError(t, e.svc.BackfillFeed(e.ctx, e.feeds["normativos"]))
	require.NoError(t, e.svc.BackfillFeed(e.ctx, e.feeds["blogdobc"]))
	assert.Empty(t, e.hist[domain.HistoryNormativosSearch].calls)
}

func TestFeedWithoutHistoryIsUnavailable(t *testing.T) { // S14
	e := newEnv(t)
	require.NoError(t, e.svc.BackfillFeed(e.ctx, e.feeds["blogdobc"]))
	assert.Equal(t, domain.BackfillUnavailable, e.store.state["blogdobc"].Status)

	f := e.feeds["blogdobc"]
	e.fetcher.entries[f.URL] = entries("sitefeeds", 175, 184)
	require.NoError(t, e.svc.PollFeed(e.ctx, f))
	assert.Len(t, keysOf(e.store.rowsOf("rss_blogdobc"), domain.SourceRSS), 10)
}

func TestStuckCursorFailsInsteadOfLooping(t *testing.T) {
	e := newEnv(t)
	h := e.hist[domain.HistoryNormativosSearch]
	h.pages[""] = output.HistoryPage{Items: histCands(1, 2), Next: "a"}
	h.pages["a"] = output.HistoryPage{Items: histCands(1, 2), Next: "a"}
	err := e.svc.BackfillFeed(e.ctx, e.feeds["normativos"])
	assert.ErrorIs(t, err, service.ErrCursorStuck)
	assert.Equal(t, domain.BackfillFailed, e.store.state["normativos"].Status)
}

func TestMissingHistorySourceFailsClearly(t *testing.T) {
	e := newEnv(t)
	f := e.feeds["noticias"]
	f.HistoryStrategy = "unknown_strategy"
	require.Error(t, e.svc.BackfillFeed(e.ctx, f))
	assert.Contains(t, e.store.state["noticias"].LastError, "no history source")
}

// ---------- polling ----------

func TestPollStoresOnlyNewItemsWithSummary(t *testing.T) { // S15
	e := newEnv(t)
	f := e.feeds["noticias"]
	e.setState("noticias", domain.BackfillDone, "")
	e.fetcher.entries[f.URL] = entries("sitefeeds", 21330, 21336)
	require.NoError(t, e.svc.PollFeed(e.ctx, f))

	e.fetcher.entries[f.URL] = entries("sitefeeds", 21328, 21337)
	require.NoError(t, e.svc.PollFeed(e.ctx, f))

	runs := e.store.runsOf("noticias", domain.RunPoll)
	last := runs[len(runs)-1]
	assert.Equal(t, domain.RunOK, last.Status)
	assert.Equal(t, 10, last.ItemsSeen)
	assert.Equal(t, 3, last.ItemsInserted, "21337 plus 21328/21329 that were outside the first window")
	assert.Equal(t, domain.ItemKey("21337"), last.Summary.New[0].Key)
	assert.Equal(t, "Item 21337", last.Summary.New[0].Title)

	var r21337 *row
	for _, r := range e.store.rowsOf("rss_noticias") {
		if r.Key == "21337" {
			r21337 = r
		}
	}
	require.NotNil(t, r21337)
	assert.Equal(t, domain.SourceRSS, r21337.Source)
	assert.Equal(t, domain.RawAtomEntryXML, r21337.RawFormat)
	assert.Contains(t, r21337.Raw, "<entry>")
	assert.False(t, e.store.state["noticias"].LastSuccessAt.IsZero())
}

func TestPollAfterBackfillDoesNotDuplicate(t *testing.T) { // S16
	e := newEnv(t)
	f := e.feeds["noticias"]
	h := e.hist[domain.HistoryServicoList]
	h.pages[""] = output.HistoryPage{Items: histCands(21337, 21337), Done: true}
	require.NoError(t, e.svc.BackfillFeed(e.ctx, f))

	e.fetcher.entries[f.URL] = []output.AtomEntry{entry("sitefeeds", 21337)}
	require.NoError(t, e.svc.PollFeed(e.ctx, f))
	assert.Len(t, e.store.rowsOf("rss_noticias"), 1)
}

func TestPollChangedItemCreatesVersion(t *testing.T) { // S17
	e := newEnv(t)
	f := e.feeds["noticias"]
	e.fetcher.entries[f.URL] = []output.AtomEntry{entry("sitefeeds", 21337)}
	require.NoError(t, e.svc.PollFeed(e.ctx, f))

	changed := entry("sitefeeds", 21337)
	changed.ContentHTML = "<p>corrigido</p>"
	e.fetcher.entries[f.URL] = []output.AtomEntry{changed}
	require.NoError(t, e.svc.PollFeed(e.ctx, f))

	rows := e.store.rowsOf("rss_noticias")
	require.Len(t, rows, 2)
	assert.False(t, rows[0].Current)
	assert.Equal(t, rows[1].Hash, rows[0].Superseded)
	assert.True(t, rows[1].Current)
	runs := e.store.runsOf("noticias", domain.RunPoll)
	assert.Equal(t, domain.ItemKey("21337"), runs[1].Summary.NewVersions[0].Key)
}

func TestPollCrossSourceMismatchWarns(t *testing.T) { // S18
	e := newEnv(t)
	f := e.feeds["notasimprensa"]
	h := e.hist[domain.HistoryServicoList]
	c := histCand(21343)
	c.Body = "different json body"
	h.pages[""] = output.HistoryPage{Items: []domain.Candidate{c}, Done: true}
	require.NoError(t, e.svc.BackfillFeed(e.ctx, f))

	e.fetcher.entries[f.URL] = []output.AtomEntry{entry("sitefeeds", 21343)}
	require.NoError(t, e.svc.PollFeed(e.ctx, f))
	assert.Len(t, e.store.rowsOf("rss_notasimprensa"), 1)
	runs := e.store.runsOf("notasimprensa", domain.RunPoll)
	assert.Contains(t, runs[0].Warning, "cross_source_mismatch: 21343")
}

func TestSnapshotFeedsStoreEachObservation(t *testing.T) { // S19, S20
	e := newEnv(t)
	cambio := e.feeds["cambio"]
	day := func(d int) output.AtomEntry {
		return output.AtomEntry{ID: "sitefeeds_INDICADOR_CAMBIO_DOLAR_PTAX", Title: "BC - Taxas de Câmbio - Dólar (PTAX)",
			Updated: time.Date(2026, 12, d, 19, 7, 19, 0, time.UTC), ContentHTML: "Compra 5,60", RawXML: "<entry/>"}
	}
	e.fetcher.entries[cambio.URL] = []output.AtomEntry{day(2)}
	require.NoError(t, e.svc.PollFeed(e.ctx, cambio))
	e.fetcher.entries[cambio.URL] = []output.AtomEntry{day(3)}
	require.NoError(t, e.svc.PollFeed(e.ctx, cambio))
	keys := keysOf(e.store.rowsOf("rss_cambio"), "")
	assert.True(t, keys["DOLAR_PTAX@2026-12-02T19:07:19Z"])
	assert.True(t, keys["DOLAR_PTAX@2026-12-03T19:07:19Z"])
	for _, r := range e.store.rowsOf("rss_cambio") {
		assert.True(t, r.Current, "a new day is a new item, the previous one stays current")
	}

	sml := e.feeds["sml"]
	pub := time.Date(2026, 12, 3, 0, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	var es []output.AtomEntry
	for _, p := range []string{"ARS", "UYU", "PYG"} {
		es = append(es, output.AtomEntry{ID: "sitefeeds_SML", Title: "SML BRL/" + p, Updated: pub, ContentHTML: "0,1", RawXML: "<entry/>"})
	}
	e.fetcher.entries[sml.URL] = es
	require.NoError(t, e.svc.PollFeed(e.ctx, sml))
	assert.Equal(t, map[domain.ItemKey]bool{"BRL/ARS@2026-12-03": true, "BRL/UYU@2026-12-03": true, "BRL/PYG@2026-12-03": true},
		keysOf(e.store.rowsOf("rss_sml"), ""))
}

func TestGapIsReconciledFromHistory(t *testing.T) { // S22
	e := newEnv(t)
	f := e.feeds["normativos"]
	h := e.hist[domain.HistoryNormativosSearch]
	h.pages[""] = output.HistoryPage{Items: histCands(53040, 53050), Done: true}
	require.NoError(t, e.svc.BackfillFeed(e.ctx, f))
	h.calls = nil

	h.pages[""] = output.HistoryPage{Items: histCands(53052, 53066), Next: "15"}
	h.pages["15"] = output.HistoryPage{Items: histCands(53037, 53051), Next: "30"}
	e.fetcher.entries[f.URL] = entries("normativos", 53057, 53066)
	require.NoError(t, e.svc.PollFeed(e.ctx, f))

	assert.Equal(t, []string{"", "15"}, h.calls, "stops at the page containing a previously known item")
	rows := e.store.rowsOf("rss_normativos")
	rec := keysOf(rows, domain.SourceReconcile)
	for n := 53051; n <= 53056; n++ {
		assert.True(t, rec[domain.ItemKey(strconv.Itoa(n))], "missing reconcile %d", n)
	}
	assert.Len(t, rec, 6)
	assert.Len(t, keysOf(rows, domain.SourceRSS), 10)
	assert.Len(t, e.store.runsOf("normativos", domain.RunReconcile), 1)
}

func TestGapWithoutHistoryWarns(t *testing.T) { // S23
	e := newEnv(t)
	f := e.feeds["diarioeletronico"]
	require.NoError(t, e.svc.BackfillFeed(e.ctx, f)) // -> unavailable
	e.fetcher.entries[f.URL] = entries("sitefeeds", 240, 249)
	require.NoError(t, e.svc.PollFeed(e.ctx, f))
	e.fetcher.entries[f.URL] = entries("sitefeeds", 255, 264)
	require.NoError(t, e.svc.PollFeed(e.ctx, f))

	runs := e.store.runsOf("diarioeletronico", domain.RunPoll)
	assert.Empty(t, runs[0].Warning, "first poll of an empty table is not a gap")
	assert.Equal(t, "possible_gap", runs[1].Warning)
	assert.Equal(t, 10, runs[1].ItemsInserted)
}

func TestPollDuringBackfillDoesNotReconcile(t *testing.T) { // S13
	e := newEnv(t)
	f := e.feeds["normativos"]
	e.setState("normativos", domain.BackfillInProgress, "300")
	h := e.hist[domain.HistoryNormativosSearch]
	h.pages[""] = output.HistoryPage{Items: histCands(1, 2), Done: true}
	require.NoError(t, e.store.EnsureFeedTable(e.ctx, f))
	_, err := e.store.ApplyBatch(e.ctx, f, domain.SourceBackfill, "r", false, time.Now(), histCands(100, 110))
	require.NoError(t, err)

	e.fetcher.entries[f.URL] = entries("normativos", 53057, 53066)
	require.NoError(t, e.svc.PollFeed(e.ctx, f))
	assert.Empty(t, h.calls)
	assert.Len(t, keysOf(e.store.rowsOf("rss_normativos"), domain.SourceRSS), 10)
}

// ---------- failures ----------

func TestPollFailureIsRecordedAndIsolated(t *testing.T) { // S27, S28
	e := newEnv(t)
	focus, ref := e.feeds["focus"], e.feeds["ref"]
	e.fetcher.errs[focus.URL] = &output.FetchError{URL: focus.URL, Status: 500, Body: []byte("<html>erro</html>"), Err: errors.New("HTTP 500")}
	e.fetcher.entries[ref.URL] = entries("sitefeeds", 1, 3)

	require.Error(t, e.svc.PollFeed(e.ctx, focus))
	require.NoError(t, e.svc.PollFeed(e.ctx, ref))

	fr := e.store.runsOf("focus", domain.RunPoll)[0]
	assert.Equal(t, domain.RunError, fr.Status)
	assert.Equal(t, 500, fr.HTTPStatus)
	assert.Equal(t, "<html>erro</html>", string(fr.RawErrorBody))
	assert.Contains(t, e.store.state["focus"].LastError, "HTTP 500")
	assert.Equal(t, domain.RunOK, e.store.runsOf("ref", domain.RunPoll)[0].Status)
	assert.Len(t, e.store.rowsOf("rss_ref"), 3)
}

func TestEntryWithoutKeyMakesRunPartial(t *testing.T) {
	e := newEnv(t)
	f := e.feeds["noticias"]
	bad := entry("sitefeeds", 1)
	bad.ID = "sitefeeds_SEMNUMERO"
	e.fetcher.entries[f.URL] = []output.AtomEntry{entry("sitefeeds", 2), bad}
	require.NoError(t, e.svc.PollFeed(e.ctx, f))
	r := e.store.runsOf("noticias", domain.RunPoll)[0]
	assert.Equal(t, domain.RunPartial, r.Status)
	assert.Contains(t, r.Warning, "no_key: sitefeeds_SEMNUMERO")
	assert.Equal(t, 1, r.ItemsInserted)
}

// ---------- discovery ----------

func TestDiscoveryWarnsAboutNewAndMissingFeeds(t *testing.T) { // S30, S31
	e := newEnv(t)
	for _, f := range domain.SeedFeeds() {
		if f.Slug == "relatoriopoupanca" {
			continue
		}
		e.index.feeds = append(e.index.feeds, output.IndexFeed{URL: f.URL})
	}
	e.index.feeds = append(e.index.feeds, output.IndexFeed{URL: "https://www.bcb.gov.br/api/feed/sitebcb/sitefeeds/novorelatorio"})
	before := len(e.store.feeds)

	require.NoError(t, e.svc.DiscoverFeeds(e.ctx))
	runs := e.store.runsOf("", domain.RunDiscovery)
	require.Len(t, runs, 1)
	assert.Equal(t, []string{"unregistered_feed: novorelatorio", "feed_missing_from_index: relatoriopoupanca"}, runs[0].Summary.Warnings)
	assert.Len(t, e.store.feeds, before, "registry untouched")
	assert.False(t, e.store.tables["rss_novorelatorio"])
}

func TestDiscoveryIgnoresAnoAndCase(t *testing.T) {
	e := newEnv(t)
	for _, f := range domain.SeedFeeds() {
		e.index.feeds = append(e.index.feeds, output.IndexFeed{URL: f.URL})
	}
	e.index.feeds[6].URL = "https://www.bcb.gov.br/api/feed/sitebcb/sitefeeds/NOTASIMPRENSA?ano=2030"
	require.NoError(t, e.svc.DiscoverFeeds(e.ctx))
	assert.Empty(t, e.store.runsOf("", domain.RunDiscovery)[0].Summary.Warnings)
}
