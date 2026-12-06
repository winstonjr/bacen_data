package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/adapter/output/changefeed"
	ftdomain "bacen/features/bacen_fulltext/domain"
	rssdomain "bacen/features/bacen_rss/domain"
)

const ftFixtures = "../../features/bacen_fulltext/adapter/output/testdata"

// ---------- fake BCB: full-text side ----------

// ftIndex maps endpoint|tipo|numero to a captured full-text fixture.
var ftIndex = func() map[string]string {
	idx := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(ftFixtures, "content", "*.json"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		var env struct {
			Conteudo []struct {
				Tipo   string
				Numero float64
			}
		}
		if json.Unmarshal(b, &env) != nil || len(env.Conteudo) == 0 {
			continue
		}
		c := env.Conteudo[0]
		ep, _ := ftdomain.EndpointFor(c.Tipo)
		idx[string(ep)+"|"+c.Tipo+"|"+strconv.Itoa(int(c.Numero))] = f
	}
	return idx
}()

func (f *bcbFake) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits = append(f.hits, hit{host: r.Host, path: r.URL.Path, at: time.Now()})
	if r.URL.Path == "/api/search/app/normativos/buscanormativos" {
		q := r.URL.Query()
		if f.filters[q.Get("sortlist")] == nil {
			f.filters[q.Get("sortlist")] = map[string]bool{}
		}
		f.filters[q.Get("sortlist")][q.Get("refinementfilters")] = true
	}
}

func (f *bcbFake) fullText(w http.ResponseWriter, r *http.Request) {
	ep := strings.TrimPrefix(r.URL.Path, "/api/conteudo/app/normativos/")
	tipo, numero := r.URL.Query().Get("p1"), r.URL.Query().Get("p2")
	if want, _ := ftdomain.EndpointFor(tipo); string(want) == ep {
		if b, ok := (*f.ftDocs.Load())[tipo+"|"+numero]; ok {
			_, _ = w.Write(b)
			return
		}
	}
	if file, ok := ftIndex[ep+"|"+tipo+"|"+numero]; ok {
		b, err := os.ReadFile(file)
		require.NoError(f.t, err)
		_, _ = w.Write(b)
		return
	}
	_, _ = fmt.Fprintf(w, `{"navegacao":null,"view":"views/%s.aspx","conteudo":[]}`, ep)
}

func (f *bcbFake) attachment(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/Lists/Normativos/Attachments/39798/C_Circ_2038_v2_L.pdf" {
		http.NotFound(w, r)
		return
	}
	b, err := os.ReadFile(filepath.Join(ftFixtures, "pdf", "C_Circ_2038_v2_L.pdf"))
	require.NoError(f.t, err)
	_, _ = w.Write(b)
}

func (f *bcbFake) changeFeed(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var src string
	for _, s := range []string{"atosecomunicados", "normativos"} {
		if flt, _ := changefeed.Filter(s); flt == q.Get("refinementfilters") {
			src = s
		}
	}
	list := (*f.changeList.Load())[src]
	start, _ := strconv.Atoi(q.Get("startrow"))
	size, _ := strconv.Atoi(q.Get("rowlimit"))
	rows := []map[string]string{}
	for i := start; i < len(list) && i < start+size; i++ {
		rows = append(rows, map[string]string{"listItemId": list[i]})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"TotalRows": len(list), "Rows": rows})
}

// ---------- helpers ----------

// settleRSS ticks bacen_rss until every backfill is finished.
func settleRSS(t *testing.T, a *app, ctx context.Context) {
	t.Helper()
	for i := 0; i < 20; i++ {
		a.sched.Tick(ctx)
		a.sched.Wait()
		if count(t, a.db.Read, `SELECT COUNT(*) FROM feed_state WHERE backfill_status NOT IN ('done','unavailable')`) == 0 {
			return
		}
	}
	t.Fatal("bacen_rss backfill did not settle")
}

// addFeedRow inserts a search-API row the way bacen_rss stores it.
func addFeedRow(t *testing.T, a *app, table, key, tipo, numero, dept string, published time.Time) {
	t.Helper()
	var run string
	require.NoError(t, a.db.Read.QueryRow(`SELECT id FROM sync_runs LIMIT 1`).Scan(&run))
	raw := fmt.Sprintf(`{"TipodoNormativoOWSCHCS":%q,"NumeroOWSNMBR":"%s.0000000000","ResponsavelOWSText":%q,"listItemId":%q}`, tipo, numero, dept, key)
	_, err := a.db.Write.Exec(`INSERT INTO "`+table+`"(item_key, content_hash, source, sync_run_id, title, published_at,
		raw_format, raw, fetched_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		key, "h-"+key, "backfill", run, tipo+" "+numero, published.UTC().Format(time.RFC3339Nano), "json", raw,
		time.Now().UTC().Format(time.RFC3339Nano))
	require.NoError(t, err)
}

func keysOf(t *testing.T, a *app, table string) []string {
	t.Helper()
	rows, err := a.db.Read.Query(`SELECT item_key FROM "` + table + `" WHERE version_status='current' ORDER BY published_at DESC, item_key`)
	require.NoError(t, err)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		require.NoError(t, rows.Scan(&k))
		out = append(out, k)
	}
	return out
}

func rssChecksum(t *testing.T, a *app) string {
	t.Helper()
	h := sha256.New()
	for _, f := range rssdomain.SeedFeeds() {
		rows, err := a.db.Read.Query(`SELECT item_key, content_hash, version_status, COALESCE(deprecated_at,'') FROM "` +
			f.TableName + `" ORDER BY item_key, content_hash`)
		require.NoError(t, err)
		for rows.Next() {
			var k, c, v, d string
			require.NoError(t, rows.Scan(&k, &c, &v, &d))
			fmt.Fprintf(h, "%s|%s|%s|%s|%s\n", f.TableName, k, c, v, d)
		}
		require.NoError(t, rows.Err())
		rows.Close()
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ---------- tests ----------

// TestEndToEndFullText runs bacen_fulltext through the real wiring (shared
// client, real store, real adapters) against the fake BCB:
// S01, S03, S07, S09, S12, S13, S15, S17, S21, S22, S22b, S26, S28.
func TestEndToEndFullText(t *testing.T) {
	a, fake, ctx := setup(t)
	settleRSS(t, a, ctx)

	// Two documents with captured full text that the RSS fixtures lack.
	addFeedRow(t, a, "rss_normativos", "39798", "Carta Circular", "2038", "DEPEC", time.Date(1989, 12, 7, 12, 0, 0, 0, time.UTC))
	addFeedRow(t, a, "rss_atosecomunicados", "136856", "Comunicado", "46447", "DEPIN", time.Date(2026, 12, 4, 21, 30, 0, 0, time.UTC))
	normKeys, atosKeys := keysOf(t, a, "rss_normativos"), keysOf(t, a, "rss_atosecomunicados")
	require.Contains(t, normKeys, "53066", "Atom-only row for Resolução BCB 613 (S09)")

	// Change feed: 39798 first, 53066 somewhere below.
	order := append([]string{"39798"}, without(normKeys, "39798")...)
	lists := map[string][]string{"normativos": order, "atosecomunicados": atosKeys}
	fake.changeList.Store(&lists)

	before := rssChecksum(t, a)
	for i := 0; i < 5; i++ {
		a.ftSched.Tick(ctx)
	}
	r := a.db.Read

	// S01
	for _, tbl := range []string{"ft_sources", "ft_settings", "ft_state", "ft_runs", "ft_change_state",
		"ft_atosecomunicados", "ft_atosecomunicados_files", "ft_normativos", "ft_normativos_files"} {
		assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl), tbl)
	}
	// S07, S09, S13: both endpoints, Atom row resolved from its link.
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM ft_normativos WHERE item_key='53066' AND version_status='current'
		AND endpoint='exibenormativo' AND has_text=1 AND versao_normativo=0`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM ft_atosecomunicados WHERE item_key='136856' AND endpoint='exibeoutrasnormas'`))
	// S17: no text → latest consolidated PDF.
	assert.Equal(t, "pdf_only", status(t, a, "normativos", "39798"))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM ft_normativos_files WHERE item_key='39798' AND doc_version=2 AND variant='L'
		AND url LIKE 'https://normativos.bcb.gov.br/Lists/Normativos/Attachments/39798/%' AND hex(substr(bytes,1,5))='255044462D'`)) // "%PDF-"
	// S12: everything else is not_found, scheduled for a retry.
	total := len(normKeys) + len(atosKeys)
	assert.Equal(t, total, count(t, r, `SELECT COUNT(*) FROM ft_state`))
	assert.Equal(t, total-3, count(t, r, `SELECT COUNT(*) FROM ft_state WHERE status='not_found' AND next_attempt_at IS NOT NULL`))
	// S22b: the first change check recorded both heads and changed nothing.
	assert.Equal(t, 2, count(t, r, `SELECT COUNT(*) FROM ft_change_state WHERE last_changed_count = 0`))
	// S26: bacen_rss tables untouched.
	assert.Equal(t, before, rssChecksum(t, a))

	// S22: a further tick fetches nothing (all done or backing off; check not due).
	n := fake.requests.Load()
	a.ftSched.Tick(ctx)
	assert.Equal(t, n, fake.requests.Load(), "no request when nothing changed")

	// S21, S15: BCB amends Resolução BCB 613; the change feed lists it on top.
	amended := `{"conteudo":[{"Titulo":"Resolução BCB N° 613","Tipo":"Resolução BCB","Id":53066,"Numero":613.0,
		"VersaoNormativo":2.0,"Revogado":false,"Cancelado":false,"Documentos":null,
		"Texto":"<p>Texto consolidado após alteração pela Resolução BCB nº 999, com o regulamento revisto.</p>"}]}`
	docs := map[string][]byte{"Resolução BCB|613": []byte(amended)}
	fake.ftDocs.Store(&docs)
	lists = map[string][]string{"normativos": append([]string{"53066"}, without(order, "53066")...), "atosecomunicados": atosKeys}
	fake.changeList.Store(&lists)
	_, err := a.db.Write.Exec(`UPDATE ft_change_state SET last_checked_at = '2000-01-01T00:00:00.000000000Z'`)
	require.NoError(t, err)
	a.ftSched.Tick(ctx)

	assert.Equal(t, 2, count(t, r, `SELECT COUNT(*) FROM ft_normativos WHERE item_key='53066'`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM ft_normativos WHERE item_key='53066' AND version_status='current' AND versao_normativo=2`))
	assert.Equal(t, "done", status(t, a, "normativos", "53066"))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM ft_runs WHERE kind='change_check' AND status='ok' AND summary LIKE '%"changed":1%'`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM ft_runs WHERE kind='batch' AND versions_inserted=1`))
	assert.Equal(t, before, rssChecksum(t, a))

	// The search filters of both features are identical (plan §1).
	fake.mu.Lock()
	rssFilters, ftFilters := fake.filters["Data1OWSDATE:descending"], fake.filters["LastModifiedTime:descending"]
	fake.mu.Unlock()
	assert.Len(t, ftFilters, 2)
	assert.Equal(t, rssFilters, ftFilters, "changefeed filters must match bacen_rss's normativos_search filters")

	// S28: status page wired, with the shared nav.
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/bko/fulltext", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	for _, want := range []string{"Atos e comunicados", "Normativos", `href="/bko/feeds"`, "change_check"} {
		assert.Contains(t, rec.Body.String(), want)
	}
}

// TestSharedRateLimit: bacen_rss, bacen_fulltext and bacen_cadastro use one
// client, so together they never exceed rate_limit_per_sec on www.bcb.gov.br
// (bacen_fulltext S24, bacen_cadastro K28). Burst is 1, so any one-second
// window holds at most rate+1 requests.
func TestSharedRateLimit(t *testing.T) {
	a, fake, ctx := setup(t)
	settleRSS(t, a, ctx)
	addFeedRow(t, a, "rss_atosecomunicados", "136856", "Comunicado", "46447", "DEPIN", time.Now())

	const rps = 5
	st := rssdomain.DefaultSettings()
	st.RateLimitPerSec = rps
	a.client.Configure(st)
	_, err := a.db.Write.Exec(`UPDATE settings SET value = ? WHERE key = 'rate_limit_per_sec'`, strconv.Itoa(rps))
	require.NoError(t, err)
	_, err = a.db.Write.Exec(`UPDATE feed_state SET last_polled_at = NULL`)
	require.NoError(t, err)
	fake.mu.Lock()
	fake.hits = nil
	fake.mu.Unlock()

	runCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	done := make(chan struct{}, 3)
	go func() { a.sched.Tick(runCtx); a.sched.Wait(); done <- struct{}{} }()
	go func() { a.ftSched.Tick(runCtx); done <- struct{}{} }()
	go func() { a.cadSched.Tick(runCtx); done <- struct{}{} }()
	<-done
	<-done
	<-done

	fake.mu.Lock()
	var times []time.Time
	cadastro := 0
	for _, h := range fake.hits {
		if h.host == "www.bcb.gov.br" {
			times = append(times, h.at)
			switch {
			case h.path == "/api/servico/sitebcb/conteudosite", h.path == "/api/servico/sitebcb/Documentos/byListGuid",
				strings.HasPrefix(h.path, "/content/estabilidadefinanceira/"):
				cadastro++
			}
		}
	}
	fake.mu.Unlock()
	require.GreaterOrEqual(t, len(times), 8, "the features made requests")
	assert.Positive(t, cadastro, "bacen_cadastro made requests to www.bcb.gov.br during the window")
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	for i := range times {
		inWindow := 0
		for j := i; j < len(times) && times[j].Sub(times[i]) < time.Second; j++ {
			inWindow++
		}
		assert.LessOrEqual(t, inWindow, rps+1, "window starting at request %d", i)
	}
	assert.Greater(t, count(t, a.db.Read, `SELECT COUNT(*) FROM ft_runs`), 0, "bacen_fulltext ran during the window")
	assert.Greater(t, count(t, a.db.Read, `SELECT COUNT(*) FROM cad_runs`), 0, "bacen_cadastro ran during the window")
}

func status(t *testing.T, a *app, slug, key string) string {
	t.Helper()
	var s string
	require.NoError(t, a.db.Read.QueryRow(`SELECT status FROM ft_state WHERE feed_slug=? AND item_key=?`, slug, key).Scan(&s))
	return s
}

func without(keys []string, k string) []string {
	var out []string
	for _, x := range keys {
		if x != k {
			out = append(out, x)
		}
	}
	return out
}
