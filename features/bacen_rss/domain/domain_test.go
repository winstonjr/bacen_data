package domain_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	d "bacen/features/bacen_rss/domain"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	require.NoError(t, err)
	return v
}

// ---------- Registry (B1) ----------

func TestSeedFeedsAreValidAndUnique(t *testing.T) {
	feeds := d.SeedFeeds()
	require.Len(t, feeds, 29)
	slugs, tables := map[string]bool{}, map[string]bool{}
	for _, f := range feeds {
		assert.NoError(t, f.Validate(), f.Slug)
		assert.False(t, slugs[f.Slug], "duplicate slug %s", f.Slug)
		assert.False(t, tables[f.TableName], "duplicate table %s", f.TableName)
		slugs[f.Slug], tables[f.TableName] = true, true
		assert.True(t, f.Active)
		assert.Contains(t, f.URL, "https://www.bcb.gov.br/api/feed/")
	}
}

func TestSeedKeepsRequiredAnoParameter(t *testing.T) { // S25
	byslug := map[string]d.Feed{}
	for _, f := range d.SeedFeeds() {
		byslug[f.Slug] = f
	}
	assert.Equal(t, "https://www.bcb.gov.br/api/feed/app/normativos/normativos?ano=2021", byslug["normativos"].URL)
	assert.Contains(t, byslug["atosecomunicados"].URL, "?ano=2021")
}

func TestValidateTableNameRejectsUnsafeNames(t *testing.T) { // S05
	assert.NoError(t, d.ValidateTableName("rss_novofeed"))
	for _, bad := range []string{"rss_x; DROP TABLE feeds", "feeds", "rss_", "RSS_X", "rss_a-b", `rss_a"`, ""} {
		err := d.ValidateTableName(bad)
		assert.ErrorIs(t, err, d.ErrInvalidTableName, bad)
	}
}

func TestFeedValidateReportsAllProblems(t *testing.T) {
	err := d.Feed{Slug: "Bad Slug", TableName: "x", Kind: "weird", KeyRule: "?", PollInterval: -1}.Validate()
	require.Error(t, err)
	for _, s := range []string{"invalid slug", "invalid_table_name", "unknown kind", "unknown key_rule", "empty feed_url", "empty history_strategy", "negative poll"} {
		assert.Contains(t, err.Error(), s)
	}
}

// ---------- Item keys (B2) ----------

func TestNumericKey(t *testing.T) {
	for in, want := range map[string]d.ItemKey{
		"sitefeeds_21337":         "21337",
		"normativos_53066":        "53066",
		"demaisnormativos_136851": "136851",
		"21337":                   "21337", // JSON Id
		" 92831 ":                 "92831",
	} {
		got, err := d.NumericKey(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	_, err := d.NumericKey("sitefeeds_SML")
	assert.ErrorIs(t, err, d.ErrNoKey)
}

func TestSnapshotCambioKeyIsSeriesAtUTC(t *testing.T) { // S19
	e := d.AtomEntry{ID: "sitefeeds_INDICADOR_CAMBIO_DOLAR_PTAX", Published: mustTime(t, "2026-12-03T16:07:19-03:00")}
	k, err := d.DeriveKey(d.KeySeriesTimestamp, e)
	require.NoError(t, err)
	assert.Equal(t, d.ItemKey("DOLAR_PTAX@2026-12-03T19:07:19Z"), k)

	prev := d.AtomEntry{ID: e.ID, Published: mustTime(t, "2026-12-02T16:07:00-03:00")}
	kp, err := d.DeriveKey(d.KeySeriesTimestamp, prev)
	require.NoError(t, err)
	assert.NotEqual(t, k, kp, "a new day is a new item, not a new version")
}

func TestSnapshotSMLKeepsSeriesApart(t *testing.T) { // S20
	pub := mustTime(t, "2026-12-03T00:00:00-03:00")
	var keys []d.ItemKey
	for _, title := range []string{"SML BRL/ARS", "SML BRL/UYU", "SML BRL/PYG"} {
		k, err := d.DeriveKey(d.KeyTitlePairDate, d.AtomEntry{ID: "sitefeeds_SML", Title: title, Published: pub})
		require.NoError(t, err)
		keys = append(keys, k)
	}
	assert.Equal(t, []d.ItemKey{"BRL/ARS@2026-12-03", "BRL/UYU@2026-12-03", "BRL/PYG@2026-12-03"}, keys)
}

func TestSpreadsheetKeyIsStableSlot(t *testing.T) { // S21
	k, err := d.DeriveKey(d.KeyNumericSuffix, d.AtomEntry{ID: "sitefeeds_1568", Title: "IES-16.xlsx"})
	require.NoError(t, err)
	assert.Equal(t, d.ItemKey("1568"), k)
}

func TestDeriveKeyErrors(t *testing.T) {
	_, err := d.DeriveKey(d.KeySeriesTimestamp, d.AtomEntry{ID: "sitefeeds_X", Published: time.Now()})
	assert.ErrorIs(t, err, d.ErrNoKey)
	_, err = d.DeriveKey(d.KeyTitlePairDate, d.AtomEntry{Title: "no pair", Published: time.Now()})
	assert.ErrorIs(t, err, d.ErrNoKey)
	_, err = d.DeriveKey("bogus", d.AtomEntry{})
	assert.ErrorIs(t, err, d.ErrNoKey)
}

// ---------- Hash (B3) ----------

func TestHashIgnoresMarkupEntitiesAndOffsets(t *testing.T) { // S16
	atomBody := `&lt;div class="ExternalClass808A"&gt;&lt;p&gt;O Banco Central   do&nbsp;Brasil&lt;/p&gt;&lt;/div&gt;`
	jsonBody := `<div class="ExternalClass808A"><p>O Banco Central do Brasil</p></div>`
	a := d.HashOf("Fórum Pix", mustTime(t, "2026-11-26T17:45:55-03:00"), atomBody)
	j := d.HashOf("Fórum Pix", mustTime(t, "2026-11-26T20:45:55Z"), jsonBody)
	assert.Equal(t, a, j)
	assert.Len(t, string(a), 64)
}

func TestHashUsesNFC(t *testing.T) {
	composed := "Notícias"    // í as one rune
	decomposed := "Notícias" // i + combining acute
	assert.Equal(t, d.HashOf(composed, time.Time{}, ""), d.HashOf(decomposed, time.Time{}, ""))
}

func TestHashChangesWithContentOrDate(t *testing.T) { // S17, S21
	ts := mustTime(t, "2026-11-25T14:30:00-03:00")
	base := d.HashOf("IES-16.xlsx", ts, "")
	assert.NotEqual(t, base, d.HashOf("IES-16.xlsx", ts.Add(7*24*time.Hour), ""), "overwritten file = new hash")
	assert.NotEqual(t, base, d.HashOf("IES-16.xlsx", ts, "changed"))
	assert.NotEqual(t, base, d.HashOf("IES-17.xlsx", ts, ""))
}

// ---------- Versioning (B4) ----------

func TestDecide(t *testing.T) {
	cur := func(h string, s d.Source) *d.StoredVersion {
		return &d.StoredVersion{Hash: d.ContentHash(h), Source: s}
	}
	cases := []struct {
		name       string
		src        d.Source
		hash       string
		current    *d.StoredVersion
		sameStored bool
		compatible bool
		want       d.Decision
	}{
		{"unknown key -> insert (S15)", d.SourceRSS, "A", nil, false, false, d.DecisionInsert},
		{"same as current -> skip", d.SourceRSS, "A", cur("A", d.SourceRSS), true, false, d.DecisionSkip},
		{"rss same hash as backfill -> skip (S16)", d.SourceRSS, "A", cur("A", d.SourceBackfill), true, false, d.DecisionSkip},
		{"rss changed -> new version (S17)", d.SourceRSS, "B", cur("A", d.SourceRSS), false, false, d.DecisionNewVersion},
		{"rss vs backfill, unconfirmed -> mismatch (S18)", d.SourceRSS, "B", cur("A", d.SourceBackfill), false, false, d.DecisionCrossSourceMismatch},
		{"rss vs backfill, confirmed -> new version", d.SourceRSS, "B", cur("A", d.SourceBackfill), false, true, d.DecisionNewVersion},
		{"reconcile vs backfill is same family", d.SourceReconcile, "B", cur("A", d.SourceBackfill), false, false, d.DecisionNewVersion},
		{"flip back to deprecated hash -> restore", d.SourceRSS, "A", cur("B", d.SourceRSS), true, false, d.DecisionRestore},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, d.Decide(c.src, d.ContentHash(c.hash), c.current, c.sameStored, c.compatible))
		})
	}
}

// ---------- Backfill & gap (B5) ----------

func TestBackfillStatusHelpers(t *testing.T) { // S11, S12
	for _, s := range []d.BackfillStatus{d.BackfillPending, d.BackfillInProgress, d.BackfillFailed} {
		assert.True(t, s.NeedsBackfill(), s)
		assert.False(t, s.Finished(), s)
	}
	for _, s := range []d.BackfillStatus{d.BackfillDone, d.BackfillUnavailable} {
		assert.False(t, s.NeedsBackfill(), s)
		assert.True(t, s.Finished(), s)
	}
}

func TestWindowWalkStopsAfterTwoEmptyWindowsFollowingData(t *testing.T) { // S09
	var w d.WindowWalk
	for _, rows := range []int{250, 248, 0, 251} { // a lone empty window does not stop
		assert.False(t, w.Observe(rows))
	}
	assert.False(t, w.Observe(0))
	assert.True(t, w.Observe(0))

	b, err := json.Marshal(w)
	require.NoError(t, err)
	assert.JSONEq(t, `{"seen_data":true,"empty_streak":2}`, string(b), "walk state is persisted in the cursor")
}

func TestWindowWalkTerminatesDeadSeries(t *testing.T) {
	var w d.WindowWalk
	for i := 1; i < d.MaxEmptyBeforeData; i++ {
		assert.False(t, w.Observe(0))
	}
	assert.True(t, w.Observe(0))
}

func TestIsGap(t *testing.T) { // S22, S23
	gap := d.GapInput{Kind: d.KindPublication, Backfill: d.BackfillDone, StoredItems: 500, WindowSize: 10, WindowKnown: 0}
	assert.True(t, d.IsGap(gap))

	overlap := gap
	overlap.WindowKnown = 1
	assert.False(t, d.IsGap(overlap), "any overlap means no gap")

	snapshot := gap
	snapshot.Kind = d.KindSnapshot
	assert.False(t, d.IsGap(snapshot), "snapshot feeds skip gap detection")

	firstPoll := gap
	firstPoll.StoredItems = 0
	assert.False(t, d.IsGap(firstPoll), "empty table is not a gap")

	backfilling := gap
	backfilling.Backfill = d.BackfillInProgress
	assert.False(t, d.IsGap(backfilling), "running backfill covers the newest pages")

	unavailable := gap
	unavailable.Backfill = d.BackfillUnavailable
	assert.True(t, d.IsGap(unavailable))
}

// ---------- Settings & summary (B6) ----------

func TestEffectivePollInterval(t *testing.T) { // S06
	s := d.DefaultSettings()
	noticias := d.Feed{PollInterval: 300 * time.Second}
	focus := d.Feed{}
	assert.Equal(t, 300*time.Second, s.EffectivePollInterval(noticias))
	assert.Equal(t, 900*time.Second, s.EffectivePollInterval(focus))

	last := mustTime(t, "2026-12-04T10:00:00Z")
	now := last.Add(600 * time.Second)
	assert.True(t, s.PollDue(noticias, last, now))
	assert.False(t, s.PollDue(focus, last, now))
	assert.True(t, s.PollDue(focus, time.Time{}, now), "never polled -> due")
}

func TestParseSettings(t *testing.T) {
	s, err := d.ParseSettings(d.DefaultSettingsMap())
	require.NoError(t, err)
	assert.Equal(t, d.DefaultSettings(), s)

	s, err = d.ParseSettings(map[string]string{"poll_interval_sec": "60", "rate_limit_per_sec": "0.5", "max_retries": "0", "unknown": "x"})
	require.NoError(t, err)
	assert.Equal(t, 60*time.Second, s.PollInterval)
	assert.Equal(t, 0.5, s.RateLimitPerSec)
	assert.Equal(t, 0, s.MaxRetries)

	s, err = d.ParseSettings(map[string]string{"poll_interval_sec": "-5"})
	assert.Error(t, err)
	assert.Equal(t, 900*time.Second, s.PollInterval, "bad value keeps the default")
}

func TestRunSummaryJSON(t *testing.T) { // S15
	var s d.RunSummary
	assert.JSONEq(t, `{"new":[],"new_versions":[],"warnings":[]}`, s.JSON())

	s.AddNew("21337", "Fórum Pix projeta avanços para 2027")
	s.AddVersion("1568", "IES-16.xlsx")
	s.Warn("possible_gap")
	assert.JSONEq(t, `{"new":[{"item_key":"21337","title":"Fórum Pix projeta avanços para 2027"}],
		"new_versions":[{"item_key":"1568","title":"IES-16.xlsx"}],"warnings":["possible_gap"]}`, s.JSON())
}

func TestCandidateHashDependsOnKind(t *testing.T) { // S16, S21
	a := d.Candidate{Title: "BC - Resolução BCB N° 613 de 03/12/2026", Body: "Altera", PublishedAt: mustTime(t, "2026-12-03T18:00:10-03:00")}
	b := a
	b.PublishedAt = mustTime(t, "2026-12-03T21:00:08Z") // history API document date
	assert.Equal(t, a.Hash(d.KindPublication), b.Hash(d.KindPublication), "publication: modified time is not content")
	assert.NotEqual(t, a.Hash(d.KindSnapshot), b.Hash(d.KindSnapshot), "snapshot: date change is a new observation/version")
}
