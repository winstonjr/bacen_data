package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/domain"
)

const fixtures = "../../features/bacen_rss/adapter/output/testdata"

// bcbFake serves captured fixtures for every BCB host the app talks to.
type bcbFake struct {
	t        *testing.T
	atom     map[string]string // feed URL (path?query) -> fixture file
	override atomic.Pointer[map[string][]byte]
	requests atomic.Int64

	// bacen_fulltext (see fulltext_test.go)
	// bacen_cadastro (see cadastro_test.go)
	cadFiles atomic.Pointer[map[string][]byte] // Unicad file name -> body override
	cadLists atomic.Pointer[map[string][]byte] // pasta -> listing override

	ftDocs     atomic.Pointer[map[string][]byte]   // tipo|numero -> response override
	changeList atomic.Pointer[map[string][]string] // source -> modification-ordered ids
	mu         sync.Mutex
	hits       []hit                      // every request: host and time
	filters    map[string]map[string]bool // sortlist -> refinement filters seen
}

type hit struct {
	host string
	path string
	at   time.Time
}

func newBCBFake(t *testing.T) *bcbFake {
	f := &bcbFake{t: t, atom: map[string]string{}}
	for _, feed := range domain.SeedFeeds() {
		u, err := url.Parse(feed.URL)
		require.NoError(t, err)
		f.atom[u.RequestURI()] = filepath.Join(fixtures, "atom", feed.Slug+".xml")
	}
	empty := map[string][]byte{}
	f.override.Store(&empty)
	noDocs := map[string][]byte{}
	f.ftDocs.Store(&noDocs)
	noList := map[string][]string{}
	f.changeList.Store(&noList)
	noCad, noCadLists := map[string][]byte{}, map[string][]byte{}
	f.cadFiles.Store(&noCad)
	f.cadLists.Store(&noCadLists)
	f.filters = map[string]map[string]bool{}
	return f
}

func (f *bcbFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)
	f.record(r)
	uri := r.URL.RequestURI()
	if b, ok := (*f.override.Load())[uri]; ok {
		_, _ = w.Write(b)
		return
	}
	serve := func(file string) {
		b, err := os.ReadFile(file)
		require.NoError(f.t, err)
		_, _ = w.Write(b)
	}
	if f.cadastro(w, r) {
		return
	}
	if f.dou(w, r) {
		return
	}
	switch p := r.URL.Path; {
	case strings.HasPrefix(p, "/api/feed/"):
		file, ok := f.atom[uri]
		if !ok {
			http.Error(w, "unknown feed "+uri, http.StatusNotFound)
			return
		}
		serve(file)
	case p == "/api/paginasite/sitebcb/acessoinformacao/rss":
		serve(filepath.Join(fixtures, "discovery", "rss_index.json"))
	case strings.HasPrefix(p, "/api/conteudo/app/normativos/"):
		f.fullText(w, r)
	case strings.HasPrefix(p, "/Lists/Normativos/Attachments/"):
		f.attachment(w, r)
	case p == "/api/search/app/normativos/buscanormativos" && r.URL.Query().Get("sortlist") == "LastModifiedTime:descending":
		f.changeFeed(w, r)
	case p == "/api/search/app/normativos/buscanormativos":
		if r.URL.Query().Get("startrow") == "0" && strings.Contains(r.URL.Query().Get("refinementfilters"), "not(") {
			serve(filepath.Join(fixtures, "history", "normativos_by_id.json"))
			return
		}
		_, _ = fmt.Fprint(w, `{"TotalRows":0,"Rows":[]}`)
	case p == "/api/servico/sitebcb/noticias":
		serve(filepath.Join(fixtures, "history", "servico_noticias.json"))
	case strings.HasPrefix(p, "/olinda/"):
		_, _ = fmt.Fprint(w, `{"value":[]}`)
	case strings.HasPrefix(p, "/api/servico/"):
		_, _ = fmt.Fprint(w, `{"conteudo":[]}`)
	default:
		http.Error(w, "unexpected "+uri, http.StatusNotFound)
	}
}

// redirect sends every request, whatever its host, to the fake server.
type redirect struct{ target *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.URL.Scheme, out.URL.Host = r.target.Scheme, r.target.Host
	return http.DefaultTransport.RoundTrip(out)
}

func setup(t *testing.T) (*app, *bcbFake, context.Context) {
	t.Helper()
	ctx := context.Background()
	fake := newBCBFake(t)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)

	a, err := build(ctx, config{
		DBPath:     filepath.Join(t.TempDir(), "raw_bc_rss.db"),
		HTTPClient: &http.Client{Transport: redirect{target}},
		DouNoWait:  true,
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })

	require.NoError(t, a.svc.Bootstrap(ctx))
	_, err = a.db.Write.Exec(`UPDATE settings SET value = '1000' WHERE key = 'rate_limit_per_sec'`)
	require.NoError(t, err)
	return a, fake, ctx
}

func count(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(q, args...).Scan(&n))
	return n
}

func TestEndToEndFreshDatabase(t *testing.T) { // S01, S07, S12, S14, S15, S16, S17, S30
	a, fake, ctx := setup(t)

	// Tick until every backfill settles (at most 4 run concurrently).
	r := a.db.Read
	for i := 0; i < 20; i++ {
		a.sched.Tick(ctx)
		a.sched.Wait()
		if count(t, r, `SELECT COUNT(*) FROM feed_state WHERE backfill_status NOT IN ('done','unavailable')`) == 0 {
			break
		}
	}
	assert.Equal(t, 29, count(t, r, `SELECT COUNT(*) FROM feeds`))
	assert.Equal(t, 29, count(t, r, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name LIKE 'rss_%'`))
	assert.Equal(t, 0, count(t, r, `SELECT COUNT(*) FROM feed_state WHERE backfill_status NOT IN ('done','unavailable')`),
		"every backfill finished against the fake")
	assert.Equal(t, 9, count(t, r, `SELECT COUNT(*) FROM feed_state WHERE backfill_status = 'unavailable'`), "the 9 feeds without a history source")

	for _, f := range domain.SeedFeeds() {
		n := count(t, r, `SELECT COUNT(*) FROM "`+f.TableName+`" WHERE version_status = 'current'`)
		assert.Greater(t, n, 0, "%s has rows", f.Slug)
	}
	assert.Equal(t, 0, count(t, r, `SELECT COUNT(*) FROM sync_runs WHERE status IN ('error','running')`))

	// Normativos: backfill and RSS agree on the shared items (hash compatible).
	assert.Equal(t, 0, count(t, r, `SELECT COUNT(*) FROM sync_runs WHERE warning LIKE '%cross_source_mismatch%' AND slug IN ('normativos','noticias','cambio','sml')`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM rss_normativos WHERE item_key = '53066'`), "no duplicate across sources")

	// Discovery: live index matches the seed registry.
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM sync_runs WHERE kind = 'discovery' AND status = 'ok' AND warning IS NULL`))

	// Rows trace back to runs.
	assert.Equal(t, 0, count(t, r, `SELECT COUNT(*) FROM rss_noticias n LEFT JOIN sync_runs s ON s.id = n.sync_run_id WHERE s.id IS NULL`))

	// Second pass: nothing new, no more backfill requests.
	rowsBefore := count(t, r, `SELECT COUNT(*) FROM rss_noticias`)
	_, err := a.db.Write.Exec(`UPDATE feed_state SET last_polled_at = NULL`)
	require.NoError(t, err)
	before := fake.requests.Load()
	a.sched.Tick(ctx)
	a.sched.Wait()
	assert.Equal(t, int64(29), fake.requests.Load()-before, "only the 29 Atom polls")
	assert.Equal(t, rowsBefore, count(t, r, `SELECT COUNT(*) FROM rss_noticias`))

	// A changed entry becomes a new version; the old one is deprecated.
	b, err := os.ReadFile(filepath.Join(fixtures, "atom", "ref.xml"))
	require.NoError(t, err)
	changed := strings.Replace(string(b), "</content>", " (corrigido)</content>", 1)
	ov := map[string][]byte{"/api/feed/sitebcb/sitefeeds/ref": []byte(changed)}
	fake.override.Store(&ov)
	_, err = a.db.Write.Exec(`UPDATE feed_state SET last_polled_at = NULL WHERE slug = 'ref'`)
	require.NoError(t, err)
	a.sched.Tick(ctx)
	a.sched.Wait()
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM rss_ref WHERE version_status = 'deprecated'`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM sync_runs WHERE slug = 'ref' AND versions_inserted = 1`))
}

func TestHealthz(t *testing.T) {
	a, _, _ := setup(t)
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestStaticAndStatusPageWired(t *testing.T) {
	a, _, ctx := setup(t)
	a.sched.Tick(ctx)
	a.sched.Wait()
	for path, want := range map[string]string{
		"/static/js/htmx.min.js":            "htmx",
		"/static/css/styles.css":            "bg-nav",
		"/bko/feeds":                        "Resoluções e Instruções Normativas",
		"/bko/feeds/normativos/runs/latest": "normativos",
	} {
		rec := httptest.NewRecorder()
		a.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusOK, rec.Code, path)
		assert.Contains(t, rec.Body.String(), want, path)
	}
}
