package normativos_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/adapter/output/atom"
	"bacen/features/bacen_rss/adapter/output/bcbhttp"
	"bacen/features/bacen_rss/adapter/output/history/normativos"
	"bacen/features/bacen_rss/domain"
)

const td = "../../testdata"

func rows(t *testing.T, file string) []json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(td + "/history/" + file)
	require.NoError(t, err)
	var r struct{ Rows []json.RawMessage }
	require.NoError(t, json.Unmarshal(b, &r))
	return r.Rows
}

func TestCandidatesHashLikeAtomEntries(t *testing.T) { // S16
	cands, err := normativos.Candidates(rows(t, "normativos_by_id.json"))
	require.NoError(t, err)
	require.Len(t, cands, 4)

	atomHash := map[domain.ItemKey]domain.ContentHash{}
	for _, slug := range []string{"normativos", "atosecomunicados"} {
		b, err := os.ReadFile(td + "/atom/" + slug + ".xml")
		require.NoError(t, err)
		es, err := atom.Parse(b)
		require.NoError(t, err)
		for _, e := range es {
			k, err := domain.NumericKey(e.ID)
			require.NoError(t, err)
			atomHash[k] = domain.Candidate{Title: e.Title, PublishedAt: e.Updated, Body: e.ContentHTML}.Hash(domain.KindPublication)
		}
	}
	for _, c := range cands {
		want, ok := atomHash[c.Key]
		require.True(t, ok, "fixture Atom has %s", c.Key)
		assert.Equal(t, want, c.Hash(domain.KindPublication), "item %s title %q", c.Key, c.Title)
		assert.Equal(t, domain.RawJSON, c.RawFormat)
		assert.Contains(t, c.Raw, `"listItemId":"`+string(c.Key)+`"`)
	}
}

func TestCandidateFieldsFor1990Row(t *testing.T) { // S08
	cands, err := normativos.Candidates(rows(t, "normativos_search_1990.json"))
	require.NoError(t, err)
	c := cands[0]
	assert.Equal(t, domain.ItemKey("92831"), c.Key)
	assert.Equal(t, "BC - COMUNICADO N. 002271 de 28/12/1990", c.Title)
	assert.Equal(t, 1990, c.PublishedAt.Year())
	assert.Equal(t, "https://www.bcb.gov.br/estabilidadefinanceira/exibenormativo?tipo=Comunicado&numero=2271", c.Link)
}

func TestPagingWalksNewestToOldest(t *testing.T) { // S07, S10
	page0 := rows(t, "normativos_search_page0.json") // 15 rows
	var queries []map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		queries = append(queries, map[string]string{"startrow": q.Get("startrow"), "rowlimit": q.Get("rowlimit"),
			"sortlist": q.Get("sortlist"), "refinementfilters": q.Get("refinementfilters"), "querytext": q.Get("querytext")})
		start := q.Get("startrow")
		n := map[string]int{"0": 10, "10": 5}[start]
		out, _ := json.Marshal(map[string]any{"TotalRows": 15, "Rows": page0[:n]})
		_, _ = w.Write(out)
	}))
	defer srv.Close()

	s := domain.DefaultSettings()
	s.RateLimitPerSec = 1000
	src := normativos.NewWithBase(bcbhttp.New(s), srv.URL, 10)
	f := domain.Feed{Slug: "atosecomunicados"}

	p, err := src.Page(context.Background(), f, "")
	require.NoError(t, err)
	assert.Len(t, p.Items, 10)
	assert.False(t, p.Done)
	assert.JSONEq(t, `{"startrow":10}`, p.Next)

	p, err = src.Page(context.Background(), f, p.Next)
	require.NoError(t, err)
	assert.Len(t, p.Items, 5)
	assert.True(t, p.Done)

	assert.Equal(t, "0", queries[0]["startrow"])
	assert.Equal(t, "10", queries[1]["startrow"])
	assert.Equal(t, "Data1OWSDATE:descending", queries[0]["sortlist"])
	assert.Equal(t, "ContentType:normativo", queries[0]["querytext"])
	assert.Contains(t, queries[0]["refinementfilters"], `or("Comunicado"`)
	assert.NotContains(t, queries[0]["refinementfilters"], "not(")
}

func TestNormativosFeedUsesExclusionFilter(t *testing.T) {
	var filter string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		filter = r.URL.Query().Get("refinementfilters")
		_, _ = fmt.Fprint(w, `{"TotalRows":0,"Rows":[]}`)
	}))
	defer srv.Close()
	s := domain.DefaultSettings()
	s.RateLimitPerSec = 1000
	p, err := normativos.NewWithBase(bcbhttp.New(s), srv.URL, 10).Page(context.Background(), domain.Feed{Slug: "normativos"}, "")
	require.NoError(t, err)
	assert.True(t, p.Done)
	assert.Contains(t, filter, `not(or("Comunicado"`)
}

func TestUnknownFeedAndBadCursor(t *testing.T) {
	src := normativos.New(nil)
	_, err := src.Page(context.Background(), domain.Feed{Slug: "noticias"}, "")
	assert.Error(t, err)
	_, err = src.Page(context.Background(), domain.Feed{Slug: "normativos"}, "not json")
	assert.Error(t, err)
}

