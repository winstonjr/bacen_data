package sml_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/adapter/output/atom"
	"bacen/features/bacen_rss/adapter/output/bcbhttp"
	"bacen/features/bacen_rss/adapter/output/history/sml"
	"bacen/features/bacen_rss/domain"
)

const td = "../../testdata"

func values(t *testing.T, file string) []json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(td + "/history/" + file)
	require.NoError(t, err)
	var r struct{ Value []json.RawMessage }
	require.NoError(t, json.Unmarshal(b, &r))
	return r.Value
}

func TestCandidatesMatchAtomEntries(t *testing.T) { // S16, S20
	b, err := os.ReadFile(td + "/atom/sml.xml")
	require.NoError(t, err)
	es, err := atom.Parse(b)
	require.NoError(t, err)
	want := map[domain.ItemKey]domain.ContentHash{}
	for _, e := range es {
		k, err := domain.DeriveKey(domain.KeyTitlePairDate, domain.AtomEntry{ID: e.ID, Title: e.Title, Published: e.Updated})
		require.NoError(t, err)
		want[k] = domain.Candidate{Title: e.Title, PublishedAt: e.Updated, Body: e.ContentHTML}.Hash(domain.KindSnapshot)
	}
	require.Len(t, want, 3)

	for p, file := range map[string]string{"BRL/ARS": "sml_argentina_top5.json", "BRL/UYU": "sml_uruguai_top5.json", "BRL/PYG": "sml_paraguai_top5.json"} {
		cands, err := sml.Candidates(p, values(t, file))
		require.NoError(t, err)
		require.NotEmpty(t, cands)
		c := cands[0]
		h, ok := want[c.Key]
		require.True(t, ok, "atom has %s", c.Key)
		assert.Equal(t, h, c.Hash(domain.KindSnapshot), "%s body %q", c.Key, c.Body)
	}
}

func TestPagingAcrossPairs(t *testing.T) { // S09
	sizes := map[string]int{"CotacaoTaxaSMLBrasilArgentina": 5, "CotacaoTaxaSMLBrasilUruguai": 2, "CotacaoTaxaSMLBrasilParaguai": 0}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entity := r.URL.Path[1:]
		top, _ := strconv.Atoi(r.URL.Query().Get("$top"))
		skip, _ := strconv.Atoi(r.URL.Query().Get("$skip"))
		assert.Equal(t, "Data desc", r.URL.Query().Get("$orderby"))
		var rows []string
		for i := skip; i < min(skip+top, sizes[entity]); i++ {
			rows = append(rows, fmt.Sprintf(`{"Data":"2026-11-%02d","TaxaSmlRealPeso":0.1,"TaxaSmlRealGuarani":0.001}`, 28-i))
		}
		_, _ = fmt.Fprintf(w, `{"value":[%s]}`, joinRows(rows))
	}))
	defer srv.Close()

	s := domain.DefaultSettings()
	s.RateLimitPerSec = 10000
	src := sml.NewWithBase(bcbhttp.New(s), srv.URL, 2)
	cursor, pages, keys := "", 0, map[domain.ItemKey]bool{}
	for {
		p, err := src.Page(context.Background(), domain.Feed{Slug: "sml"}, cursor)
		require.NoError(t, err)
		pages++
		for _, c := range p.Items {
			keys[c.Key] = true
		}
		if p.Done {
			break
		}
		cursor = p.Next
		require.Less(t, pages, 20)
	}
	assert.Len(t, keys, 7)
	assert.True(t, keys["BRL/ARS@2026-11-28"])
	assert.True(t, keys["BRL/UYU@2026-11-27"])
	// ARS: 2+2+1(short) ; UYU: 2+0(short) ; PYG: 0(short)
	assert.Equal(t, 6, pages)
}

func joinRows(rows []string) string {
	out := ""
	for i, r := range rows {
		if i > 0 {
			out += ","
		}
		out += r
	}
	return out
}

func TestNullRateIsStoredWithEmptyBody(t *testing.T) {
	row := json.RawMessage(`{"Data":"2019-04-18","TaxaReferenciaPesoDolar":null,"TaxaSmlPesoReal":null,"TaxaPTAXRealDolar":3.93670000,"TaxaSmlRealPeso":null}`)
	cands, err := sml.Candidates("BRL/ARS", []json.RawMessage{row})
	require.NoError(t, err)
	require.Len(t, cands, 1)
	assert.Equal(t, domain.ItemKey("BRL/ARS@2019-04-18"), cands[0].Key)
	assert.Empty(t, cands[0].Body)
	assert.Equal(t, string(row), cands[0].Raw)
}
