package store_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/store"
	"bacen/features/shared/sqlite"
)

var now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

type env struct {
	st  *store.Store
	db  *sqlite.DB
	ctx context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "raw_bc_rss.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	st := store.New(db)
	require.NoError(t, st.Migrate(ctx))
	return &env{st: st, db: db, ctx: ctx}
}

func (e *env) feed(t *testing.T, slug string) domain.Feed {
	t.Helper()
	for _, f := range domain.SeedFeeds() {
		if f.Slug == slug {
			require.NoError(t, e.st.EnsureFeedTable(e.ctx, f))
			return f
		}
	}
	t.Fatalf("no seed feed %s", slug)
	return domain.Feed{}
}

func (e *env) run(t *testing.T, slug string) string {
	t.Helper()
	id, err := e.st.Start(e.ctx, slug, domain.RunPoll, now)
	require.NoError(t, err)
	return id
}

func cand(key, title, body string) domain.Candidate {
	return domain.Candidate{
		Key: domain.ItemKey(key), EntryID: "sitefeeds_" + key, Title: title, Body: body,
		PublishedAt: time.Date(2026, 11, 26, 20, 45, 55, 0, time.UTC), PublishedRaw: "2026-11-26T17:45:55-03:00",
		Link: "https://www.bcb.gov.br//detalhenoticia/" + key + "/noticia", RawFormat: domain.RawAtomEntryXML,
		Raw: "<entry><id>sitefeeds_" + key + "</id><content>" + body + "</content></entry>",
	}
}

type row struct {
	Hash, Source, Status, Raw, SupersededBy string
	DeprecatedAt                            *string
}

func (e *env) rows(t *testing.T, table, key string) []row {
	t.Helper()
	rs, err := e.db.Read.Query(`SELECT content_hash, source, version_status, raw, COALESCE(superseded_by,''), deprecated_at
		FROM "`+table+`" WHERE item_key = ? ORDER BY fetched_at, rowid`, key)
	require.NoError(t, err)
	defer rs.Close()
	var out []row
	for rs.Next() {
		var r row
		require.NoError(t, rs.Scan(&r.Hash, &r.Source, &r.Status, &r.Raw, &r.SupersededBy, &r.DeprecatedAt))
		out = append(out, r)
	}
	return out
}

// ---------- registry & settings ----------

func TestSeedRegistryAndSettingsOnFirstRun(t *testing.T) { // S01
	e := newEnv(t)
	seeded, err := e.st.SeedIfEmpty(e.ctx, domain.SeedFeeds(), now)
	require.NoError(t, err)
	assert.True(t, seeded)
	require.NoError(t, e.st.SeedDefaults(e.ctx, domain.DefaultSettingsMap(), now))

	feeds, invalid, err := e.st.List(e.ctx)
	require.NoError(t, err)
	assert.Empty(t, invalid)
	assert.Len(t, feeds, 29)
	for _, f := range feeds {
		assert.True(t, f.Active)
	}
	kv, err := e.st.All(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, domain.DefaultSettingsMap(), kv)
}

func TestRestartDoesNotOverwriteRegistryEdits(t *testing.T) { // S02
	e := newEnv(t)
	_, err := e.st.SeedIfEmpty(e.ctx, domain.SeedFeeds(), now)
	require.NoError(t, err)
	require.NoError(t, e.st.SeedDefaults(e.ctx, domain.DefaultSettingsMap(), now))

	_, err = e.db.Write.Exec(`UPDATE feeds SET active = 0 WHERE slug = 'focus'`)
	require.NoError(t, err)
	_, err = e.db.Write.Exec(`UPDATE feeds SET poll_interval_sec = 300 WHERE slug = 'noticias'`)
	require.NoError(t, err)
	_, err = e.db.Write.Exec(`DELETE FROM feeds WHERE slug = 'relatoriopoupanca'`)
	require.NoError(t, err)
	_, err = e.db.Write.Exec(`UPDATE settings SET value = '60' WHERE key = 'poll_interval_sec'`)
	require.NoError(t, err)

	seeded, err := e.st.SeedIfEmpty(e.ctx, domain.SeedFeeds(), now)
	require.NoError(t, err)
	assert.False(t, seeded)
	require.NoError(t, e.st.SeedDefaults(e.ctx, domain.DefaultSettingsMap(), now))

	feeds, _, err := e.st.List(e.ctx)
	require.NoError(t, err)
	by := map[string]domain.Feed{}
	for _, f := range feeds {
		by[f.Slug] = f
	}
	assert.Len(t, feeds, 28, "removed seed feed is not re-inserted")
	assert.False(t, by["focus"].Active)
	assert.Equal(t, 300*time.Second, by["noticias"].PollInterval)
	kv, _ := e.st.All(e.ctx)
	assert.Equal(t, "60", kv["poll_interval_sec"])
}

func TestListReportsInvalidRowsWithoutFailing(t *testing.T) { // S05
	e := newEnv(t)
	_, err := e.db.Write.Exec(`INSERT INTO feeds(slug,name,category,kind,key_rule,feed_url,table_name,history_strategy,active,created_at,updated_at)
		VALUES ('evil','Evil','X','publication','numeric_suffix','https://x','rss_x; DROP TABLE feeds','none',1,'t','t')`)
	require.NoError(t, err)
	feeds, invalid, err := e.st.List(e.ctx)
	require.NoError(t, err)
	assert.Empty(t, feeds)
	require.Contains(t, invalid, "evil")
	assert.ErrorIs(t, invalid["evil"], domain.ErrInvalidTableName)
}

func TestEnsureFeedTableRejectsUnsafeName(t *testing.T) { // S05
	e := newEnv(t)
	err := e.st.EnsureFeedTable(e.ctx, domain.Feed{TableName: "rss_x; DROP TABLE feeds"})
	assert.ErrorIs(t, err, domain.ErrInvalidTableName)
	var n int
	require.NoError(t, e.db.Read.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'feeds'`).Scan(&n))
	assert.Equal(t, 1, n)
}

func TestEnsureFeedTableIsIdempotent(t *testing.T) { // S03
	e := newEnv(t)
	f := domain.Feed{Slug: "novofeed", TableName: "rss_novofeed"}
	require.NoError(t, e.st.EnsureFeedTable(e.ctx, f))
	require.NoError(t, e.st.EnsureFeedTable(e.ctx, f))
	var n int
	require.NoError(t, e.db.Read.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE tbl_name = 'rss_novofeed'`).Scan(&n))
	assert.Equal(t, 4, n, "table + published index + current unique index + pk autoindex")
}

// ---------- items & versioning ----------

func TestInsertThenSkip(t *testing.T) { // S15, S16
	e := newEnv(t)
	f := e.feed(t, "noticias")
	run := e.run(t, "noticias")

	got, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{cand("21337", "Fórum Pix", "<p>a</p>")})
	require.NoError(t, err)
	assert.Equal(t, domain.DecisionInsert, got[0].Decision)

	got, err = e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{cand("21337", "Fórum Pix", "<p>a</p>")})
	require.NoError(t, err)
	assert.Equal(t, domain.DecisionSkip, got[0].Decision)

	rs := e.rows(t, "rss_noticias", "21337")
	require.Len(t, rs, 1)
	assert.Equal(t, "current", rs[0].Status)
	assert.Equal(t, "rss", rs[0].Source)
	assert.Contains(t, rs[0].Raw, "<entry>")
}

func TestBackfillJSONThenSameAtomIsNotDuplicated(t *testing.T) { // S16
	e := newEnv(t)
	f := e.feed(t, "noticias")
	run := e.run(t, "noticias")

	j := cand("21337", "Fórum Pix", "<div><p>O BC</p></div>")
	j.EntryID, j.RawFormat, j.Raw = "", domain.RawJSON, `{"Id":21337}`
	_, err := e.st.ApplyBatch(e.ctx, f, domain.SourceBackfill, run, false, now, []domain.Candidate{j})
	require.NoError(t, err)

	a := cand("21337", "Fórum Pix", "&lt;div&gt;&lt;p&gt;O BC&lt;/p&gt;&lt;/div&gt;")
	got, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{a})
	require.NoError(t, err)
	assert.Equal(t, domain.DecisionSkip, got[0].Decision)
	assert.Len(t, e.rows(t, "rss_noticias", "21337"), 1)
}

func TestChangedItemCreatesVersionAndDeprecatesOld(t *testing.T) { // S17
	e := newEnv(t)
	f := e.feed(t, "noticias")
	run := e.run(t, "noticias")

	_, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{cand("21337", "Fórum Pix", "A")})
	require.NoError(t, err)
	before := e.rows(t, "rss_noticias", "21337")[0]

	later := now.Add(time.Hour)
	got, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, later, []domain.Candidate{cand("21337", "Fórum Pix", "B")})
	require.NoError(t, err)
	assert.Equal(t, domain.DecisionNewVersion, got[0].Decision)

	rs := e.rows(t, "rss_noticias", "21337")
	require.Len(t, rs, 2)
	old, cur := rs[0], rs[1]
	assert.Equal(t, "deprecated", old.Status)
	require.NotNil(t, old.DeprecatedAt)
	assert.Equal(t, cur.Hash, old.SupersededBy)
	assert.Equal(t, before.Raw, old.Raw, "raw is never modified")
	assert.Equal(t, before.Hash, old.Hash)
	assert.Equal(t, "current", cur.Status)
}

func TestCrossSourceMismatchChangesNothing(t *testing.T) { // S18
	e := newEnv(t)
	f := e.feed(t, "notasimprensa")
	run := e.run(t, "notasimprensa")

	_, err := e.st.ApplyBatch(e.ctx, f, domain.SourceBackfill, run, false, now, []domain.Candidate{cand("21343", "Liquidação", "json body")})
	require.NoError(t, err)
	got, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{cand("21343", "Liquidação", "atom body")})
	require.NoError(t, err)
	assert.Equal(t, domain.DecisionCrossSourceMismatch, got[0].Decision)
	assert.Len(t, e.rows(t, "rss_notasimprensa", "21343"), 1)

	got, err = e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, true, now, []domain.Candidate{cand("21343", "Liquidação", "atom body")})
	require.NoError(t, err)
	assert.Equal(t, domain.DecisionNewVersion, got[0].Decision, "once confirmed compatible, a difference is a real version")
}

func TestContentFlipBackRestoresOldVersion(t *testing.T) {
	e := newEnv(t)
	f := e.feed(t, "noticias")
	run := e.run(t, "noticias")
	for i, body := range []string{"A", "B", "A"} {
		_, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now.Add(time.Duration(i)*time.Minute),
			[]domain.Candidate{cand("1", "t", body)})
		require.NoError(t, err)
	}
	rs := e.rows(t, "rss_noticias", "1")
	require.Len(t, rs, 2, "flip-back reuses the old row instead of duplicating it")
	assert.Equal(t, "current", rs[0].Status)
	assert.Nil(t, rs[0].DeprecatedAt)
	assert.Equal(t, "deprecated", rs[1].Status)
	assert.Equal(t, rs[0].Hash, rs[1].SupersededBy)
}

func TestExactlyOneCurrentEnforcedByIndex(t *testing.T) {
	e := newEnv(t)
	e.feed(t, "noticias")
	run := e.run(t, "noticias")
	ins := `INSERT INTO rss_noticias(item_key,content_hash,source,sync_run_id,raw_format,raw,fetched_at) VALUES ('k',?, 'rss', ?, 'json','{}','t')`
	_, err := e.db.Write.Exec(ins, "h1", run)
	require.NoError(t, err)
	_, err = e.db.Write.Exec(ins, "h2", run)
	assert.Error(t, err, "second current row for the same key must be rejected")
}

func TestSnapshotDaysAreSeparateItems(t *testing.T) { // S19, S21
	e := newEnv(t)
	f := e.feed(t, "indicadoresselecionados")
	run := e.run(t, "indicadoresselecionados")
	v1 := cand("1568", "IES-16.xlsx", "")
	v1.PublishedAt = time.Date(2026, 11, 25, 17, 30, 0, 0, time.UTC)
	v2 := v1
	v2.PublishedAt = time.Date(2026, 12, 2, 17, 30, 45, 0, time.UTC)

	_, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{v1})
	require.NoError(t, err)
	got, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{v2})
	require.NoError(t, err)
	assert.Equal(t, domain.DecisionNewVersion, got[0].Decision)
}

func TestKnownKeysAndCount(t *testing.T) {
	e := newEnv(t)
	f := e.feed(t, "noticias")
	run := e.run(t, "noticias")
	var cs []domain.Candidate
	for _, k := range []string{"21330", "21331", "21332"} {
		cs = append(cs, cand(k, "t"+k, "b"))
	}
	_, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, cs)
	require.NoError(t, err)

	known, err := e.st.KnownKeys(e.ctx, f, []domain.ItemKey{"21330", "21332", "99999"})
	require.NoError(t, err)
	assert.Equal(t, map[domain.ItemKey]bool{"21330": true, "21332": true}, known)

	n, err := e.st.CountCurrent(e.ctx, f)
	require.NoError(t, err)
	assert.Equal(t, 3, n)
}

func TestBatchIsAtomic(t *testing.T) {
	e := newEnv(t)
	f := e.feed(t, "noticias")
	run := e.run(t, "noticias")
	bad := cand("", "no key", "x")
	_, err := e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{cand("1", "t", "b"), bad})
	require.Error(t, err)
	n, _ := e.st.CountCurrent(e.ctx, f)
	assert.Equal(t, 0, n, "a failing page commits nothing")
}

// ---------- state & runs ----------

func TestStateCursorRoundTrip(t *testing.T) { // S10, S11
	e := newEnv(t)
	_, err := e.st.SeedIfEmpty(e.ctx, domain.SeedFeeds(), now)
	require.NoError(t, err)
	require.NoError(t, e.st.EnsureState(e.ctx, "normativos"))
	require.NoError(t, e.st.EnsureState(e.ctx, "normativos"))

	st, err := e.st.Get(e.ctx, "normativos")
	require.NoError(t, err)
	assert.Equal(t, domain.BackfillPending, st.Status)
	assert.Empty(t, st.Cursor)

	st.Status, st.Cursor, st.StartedAt, st.LastError = domain.BackfillFailed, `{"startrow":300}`, now, "boom"
	require.NoError(t, e.st.SaveBackfill(e.ctx, st))
	got, err := e.st.Get(e.ctx, "normativos")
	require.NoError(t, err)
	assert.Equal(t, domain.BackfillFailed, got.Status)
	assert.Equal(t, `{"startrow":300}`, got.Cursor)
	assert.Equal(t, "boom", got.LastError)
	assert.True(t, got.StartedAt.Equal(now))

	require.NoError(t, e.st.MarkPolled(e.ctx, "normativos", now, "HTTP 500"))
	got, _ = e.st.Get(e.ctx, "normativos")
	assert.Equal(t, "HTTP 500", got.LastError)
	assert.True(t, got.LastSuccessAt.IsZero())
	require.NoError(t, e.st.MarkPolled(e.ctx, "normativos", now.Add(time.Minute), ""))
	got, _ = e.st.Get(e.ctx, "normativos")
	assert.Empty(t, got.LastError)
	assert.True(t, got.LastSuccessAt.Equal(now.Add(time.Minute)))
}

func TestRunLogKeepsRawErrorBodyAndSummary(t *testing.T) { // S28, S15
	e := newEnv(t)
	id, err := e.st.Start(e.ctx, "ref", domain.RunPoll, now)
	require.NoError(t, err)
	var sum domain.RunSummary
	sum.Warn("parse_error")
	require.NoError(t, e.st.Finish(e.ctx, domain.RunResult{ID: id, Status: domain.RunError, HTTPStatus: 200,
		Error: "xml syntax error", RawErrorBody: []byte("<html>not xml"), Summary: sum, FinishedAt: now}))

	var (
		status, summary string
		body            []byte
	)
	require.NoError(t, e.db.Read.QueryRow(`SELECT status, summary, raw_error_body FROM sync_runs WHERE id = ?`, id).
		Scan(&status, &summary, &body))
	assert.Equal(t, "error", status)
	assert.Equal(t, "<html>not xml", string(body))
	var s domain.RunSummary
	require.NoError(t, json.Unmarshal([]byte(summary), &s))
	assert.Equal(t, []string{"parse_error"}, s.Warnings)
}

func TestListStatus(t *testing.T) { // S32
	e := newEnv(t)
	_, err := e.st.SeedIfEmpty(e.ctx, domain.SeedFeeds(), now)
	require.NoError(t, err)
	f := e.feed(t, "noticias")
	require.NoError(t, e.st.EnsureState(e.ctx, "noticias"))
	run := e.run(t, "noticias")
	_, err = e.st.ApplyBatch(e.ctx, f, domain.SourceRSS, run, false, now, []domain.Candidate{cand("1", "t", "b")})
	require.NoError(t, err)
	var sum domain.RunSummary
	sum.AddNew("1", "t")
	require.NoError(t, e.st.Finish(e.ctx, domain.RunResult{ID: run, Status: domain.RunOK, ItemsInserted: 1, Summary: sum, FinishedAt: now}))

	all, err := e.st.ListStatus(e.ctx)
	require.NoError(t, err)
	assert.Len(t, all, 29, "feeds without tables or state still listed")

	one, err := e.st.LatestSummary(e.ctx, "noticias")
	require.NoError(t, err)
	assert.Equal(t, 1, one.CurrentRows)
	assert.Equal(t, domain.RunOK, one.LatestStatus)
	assert.Contains(t, one.LatestSummary, `"item_key":"1"`)
	assert.True(t, one.LastNewAt.Equal(now), "run that inserted items is the last new data (bko_painel)")

	// A later run without inserts doesn't move LastNewAt.
	empty := e.run(t, "noticias")
	require.NoError(t, e.st.Finish(e.ctx, domain.RunResult{ID: empty, Status: domain.RunOK, FinishedAt: now.Add(time.Hour)}))
	one, err = e.st.LatestSummary(e.ctx, "noticias")
	require.NoError(t, err)
	assert.True(t, one.LastNewAt.Equal(now))
}
