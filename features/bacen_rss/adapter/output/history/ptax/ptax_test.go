package ptax_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/adapter/output/atom"
	"bacen/features/bacen_rss/adapter/output/bcbhttp"
	"bacen/features/bacen_rss/adapter/output/history/ptax"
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

func TestFechamentoMatchesAtomPTAXEntries(t *testing.T) { // S16, S19
	b, err := os.ReadFile(td + "/atom/cambio.xml")
	require.NoError(t, err)
	es, err := atom.Parse(b)
	require.NoError(t, err)
	atomByKey := map[domain.ItemKey]domain.ContentHash{}
	for _, e := range es {
		k, err := domain.DeriveKey(domain.KeySeriesTimestamp, domain.AtomEntry{ID: e.ID, Published: e.Updated})
		require.NoError(t, err)
		atomByKey[k] = domain.Candidate{Title: e.Title, PublishedAt: e.Updated, Body: e.ContentHTML}.Hash(domain.KindSnapshot)
	}

	matched := 0
	for code, file := range map[string]string{"USD": "ptax_usd_2026-12-03.json", "EUR": "ptax_eur_2026-12-03.json"} {
		cands, err := ptax.Candidates(code, values(t, file))
		require.NoError(t, err)
		for _, c := range cands {
			if want, ok := atomByKey[c.Key]; ok {
				matched++
				assert.Equal(t, want, c.Hash(domain.KindSnapshot), "%s %q", c.Key, c.Body)
			}
		}
	}
	assert.Equal(t, 2, matched, "DOLAR_PTAX and EURO_PTAX for 03/12 must line up with the feed")
}

func TestKeysAreUniqueAndNamed(t *testing.T) { // S19
	cands, err := ptax.Candidates("USD", values(t, "ptax_usd_2026-12-03.json"))
	require.NoError(t, err)
	seen := map[domain.ItemKey]bool{}
	re := regexp.MustCompile(`^DOLAR_(PTAX|ABERTURA|INTERMEDIARIO)@\d{4}-\d{2}-\d{2}T`)
	for _, c := range cands {
		assert.Regexp(t, re, string(c.Key))
		assert.False(t, seen[c.Key], "duplicate %s", c.Key)
		seen[c.Key] = true
	}
	assert.True(t, seen["DOLAR_PTAX@2026-12-03T16:07:19Z"])
	assert.Equal(t, "2026-12-04", cands[0].PublishedAt.Format(time.DateOnly), "newest first")
}

func TestYearWalkStopsAfterTwoEmptyYearsThenSwitchesCurrency(t *testing.T) { // S09
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		asked = append(asked, q.Get("@moeda")+q.Get("@dataInicial"))
		year := q.Get("@dataInicial")[7:]
		has := map[string]bool{"'USD'": year >= "1984'", "'EUR'": year >= "1999'"}[q.Get("@moeda")]
		if !has {
			_, _ = fmt.Fprint(w, `{"value":[]}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"value":[{"cotacaoCompra":1.5,"cotacaoVenda":1.6,"dataHoraCotacao":"%s-06-01 13:00:00.0","tipoBoletim":"Fechamento"}]}`, year[:4])
	}))
	defer srv.Close()

	s := domain.DefaultSettings()
	s.RateLimitPerSec = 10000
	now := func() time.Time { return time.Date(2002, 3, 1, 0, 0, 0, 0, time.UTC) }
	src := ptax.NewWithBase(bcbhttp.New(s), srv.URL, now)

	cursor, pages, items := "", 0, 0
	for {
		p, err := src.Page(context.Background(), domain.Feed{Slug: "cambio"}, cursor)
		require.NoError(t, err)
		pages++
		items += len(p.Items)
		if p.Done {
			break
		}
		require.NotEqual(t, cursor, p.Next)
		cursor = p.Next
		require.Less(t, pages, 100)
	}
	// USD 2002..1984 (19 years) + 2 empty; EUR 2002..1999 (4) + 2 empty
	assert.Equal(t, 19+2+4+2, pages)
	assert.Equal(t, 19+4, items)
	assert.Equal(t, "'USD''01-01-2002'", asked[0])
	assert.Equal(t, "'EUR''01-01-2002'", asked[21])
}
