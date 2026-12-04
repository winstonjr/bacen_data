package servico_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/adapter/output/atom"
	"bacen/features/bacen_rss/adapter/output/bcbhttp"
	"bacen/features/bacen_rss/adapter/output/history/servico"
	"bacen/features/bacen_rss/domain"
)

const td = "../../testdata"

func client() *bcbhttp.Client {
	s := domain.DefaultSettings()
	s.RateLimitPerSec = 10000
	return bcbhttp.New(s)
}

// fixtureServer serves files from testdata/history by request path+query.
func fixtureServer(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")
		if r.URL.RawQuery != "" {
			key += "?" + r.URL.RawQuery
		}
		file, ok := routes[key]
		if !ok {
			_, _ = fmt.Fprint(w, `{"conteudo":[]}`)
			return
		}
		if strings.HasPrefix(file, "{") {
			_, _ = fmt.Fprint(w, file)
			return
		}
		b, err := os.ReadFile(td + "/history/" + file)
		require.NoError(t, err)
		_, _ = w.Write(b)
	}))
}

func atomHashes(t *testing.T, slug string, kind domain.FeedKind) map[domain.ItemKey]domain.ContentHash {
	t.Helper()
	b, err := os.ReadFile(td + "/atom/" + slug + ".xml")
	require.NoError(t, err)
	es, err := atom.Parse(b)
	require.NoError(t, err)
	out := map[domain.ItemKey]domain.ContentHash{}
	for _, e := range es {
		k, err := domain.NumericKey(e.ID)
		require.NoError(t, err)
		out[k] = domain.Candidate{Title: e.Title, Body: e.ContentHTML, PublishedAt: e.Updated}.Hash(kind)
	}
	return out
}

func TestNoticiasListIsHashCompatibleWithAtom(t *testing.T) { // S16
	srv := fixtureServer(t, map[string]string{"noticias?quantidade=100": "servico_noticias.json"})
	defer srv.Close()
	src := servico.NewListWithBase(client(), srv.URL)
	f := domain.Feed{Slug: "noticias", Kind: domain.KindPublication}
	require.True(t, src.HashCompatible(f))

	p, err := src.Page(context.Background(), f, "")
	require.NoError(t, err)
	assert.True(t, p.Done)
	require.NotEmpty(t, p.Items)

	want := atomHashes(t, "noticias", domain.KindPublication)
	matched := 0
	for _, c := range p.Items {
		if h, ok := want[c.Key]; ok {
			matched++
			assert.Equal(t, h, c.Hash(domain.KindPublication), "noticia %s", c.Key)
		}
	}
	assert.GreaterOrEqual(t, matched, 5, "most of the Atom window is in the latest 100")
	assert.Contains(t, p.Items[0].Link, "/detalhenoticia/")
}

func TestNotasListIsNotHashCompatible(t *testing.T) { // S18
	srv := fixtureServer(t, map[string]string{"notasImprensa?quantidade=100": "servico_notasimprensa.json"})
	defer srv.Close()
	src := servico.NewListWithBase(client(), srv.URL)
	f := domain.Feed{Slug: "notasimprensa"}
	assert.False(t, src.HashCompatible(f))
	p, err := src.Page(context.Background(), f, "")
	require.NoError(t, err)
	assert.NotEmpty(t, p.Items)
	assert.Contains(t, p.Items[0].Link, "/nota")
}

func TestResenhaKeysComeFromPDFNames(t *testing.T) {
	srv := fixtureServer(t, map[string]string{"resenhamercadoaberto?quantidade=100000": "servico_resenhamercadoaberto.json"})
	defer srv.Close()
	p, err := servico.NewListWithBase(client(), srv.URL).Page(context.Background(), domain.Feed{Slug: "resenhamercadoaberto"}, "")
	require.NoError(t, err)
	require.NotEmpty(t, p.Items)
	c := p.Items[0]
	assert.Equal(t, domain.ItemKey("W20261123-20261127"), c.Key)
	assert.Equal(t, "Resenha do Mercado Aberto - 23/11/2026 a 27/11/2026", c.Title)
	assert.True(t, strings.HasSuffix(c.Link, ".pdf"))
}

func TestYearSourceWalksYearsNewestFirst(t *testing.T) { // S07, S08
	srv := fixtureServer(t, map[string]string{
		"atascopom/Anos":     `{"conteudo":[{"dataReferencia":"2026-11-04T03:00:00Z"},{"dataReferencia":"2026-01-28T03:00:00Z"},{"dataReferencia":"1998-01-28T02:00:00Z"}]}`,
		"atascopom?ano=2026": "servico_ano_atascopom_2026.json",
		"atascopom?ano=1998": `{"conteudo":[{"titulo":"31ª Reunião","Id":89,"dataReferencia":"1998-12-16T02:00:00Z","descricao":null,"Url":"/publicacoes/atascopom/","DataPublicacao":"1999-04-16T03:00:00Z"}]}`,
	})
	defer srv.Close()
	src := servico.NewYearWithBase(client(), srv.URL)
	f := domain.Feed{Slug: "atascopom"}
	assert.False(t, src.HashCompatible(f))

	var all []domain.Candidate
	cursor, pages := "", 0
	for {
		p, err := src.Page(context.Background(), f, cursor)
		require.NoError(t, err)
		all = append(all, p.Items...)
		pages++
		if p.Done {
			break
		}
		cursor = p.Next
		require.Less(t, pages, 10)
	}
	var c struct{ Years []int }
	require.NoError(t, json.Unmarshal([]byte(cursor), &c))
	assert.Equal(t, []int{2026, 1998}, c.Years)
	assert.Equal(t, 2, pages)
	require.GreaterOrEqual(t, len(all), 2)
	last := all[len(all)-1]
	assert.Equal(t, domain.ItemKey("89"), last.Key)
	assert.Equal(t, 1999, last.PublishedAt.Year())

	atomKeys := atomHashes(t, "atascopom", domain.KindPublication)
	assert.Contains(t, atomKeys, all[0].Key, "year-list ids are the feed's ids")
	for i := 1; i < len(all)-1; i++ {
		assert.False(t, all[i].PublishedAt.After(all[i-1].PublishedAt), "newest first within a year")
	}
}

func TestYearSourceEmptyYearsIsDone(t *testing.T) {
	srv := fixtureServer(t, map[string]string{"x/Anos": `{"conteudo":[]}`})
	defer srv.Close()
	p, err := servico.NewYearWithBase(client(), srv.URL).Page(context.Background(), domain.Feed{Slug: "x"}, "")
	require.NoError(t, err)
	assert.True(t, p.Done)
	assert.Empty(t, p.Items)
}
