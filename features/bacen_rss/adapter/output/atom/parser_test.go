package atom_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/adapter/output/atom"
	"bacen/features/bacen_rss/adapter/output/bcbhttp"
	"bacen/features/bacen_rss/domain"
	"bacen/features/bacen_rss/port/output"
)

const fixtures = "../testdata/atom"

func TestParsesEveryCapturedFeed(t *testing.T) { // S24
	files, err := filepath.Glob(filepath.Join(fixtures, "*.xml"))
	require.NoError(t, err)
	require.Len(t, files, 29)

	entryRe := regexp.MustCompile(`<entry>`)
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			body, err := os.ReadFile(f)
			require.NoError(t, err)
			entries, err := atom.Parse(body)
			require.NoError(t, err)
			require.Len(t, entries, len(entryRe.FindAll(body, -1)))
			for _, e := range entries {
				assert.NotEmpty(t, e.ID)
				assert.NotEmpty(t, e.Title)
				assert.False(t, e.Updated.IsZero(), "updated %q", e.UpdatedRaw)
				assert.True(t, strings.HasPrefix(e.RawXML, "<entry>"), e.RawXML[:min(40, len(e.RawXML))])
				assert.True(t, strings.HasSuffix(e.RawXML, "</entry>"))
				assert.Contains(t, e.RawXML, e.ID)
			}
		})
	}
}

func TestEveryFixtureEntryYieldsAKey(t *testing.T) { // S19, S20, S21
	for _, f := range domain.SeedFeeds() {
		body, err := os.ReadFile(filepath.Join(fixtures, f.Slug+".xml"))
		require.NoError(t, err, f.Slug)
		entries, err := atom.Parse(body)
		require.NoError(t, err, f.Slug)
		keys := map[domain.ItemKey]bool{}
		for _, e := range entries {
			k, err := domain.DeriveKey(f.KeyRule, domain.AtomEntry{ID: e.ID, Title: e.Title, Published: e.Updated})
			require.NoError(t, err, "%s %s", f.Slug, e.ID)
			assert.False(t, keys[k], "%s: duplicate key %s", f.Slug, k)
			keys[k] = true
		}
	}
}

func TestDecodesContentAndLinks(t *testing.T) {
	body, err := os.ReadFile(filepath.Join(fixtures, "noticias.xml"))
	require.NoError(t, err)
	entries, err := atom.Parse(body)
	require.NoError(t, err)
	e := entries[0]
	assert.True(t, strings.HasPrefix(e.ContentHTML, "<div"), "escaped HTML content is decoded")
	assert.Contains(t, e.Link, "https://www.bcb.gov.br//detalhenoticia/", "link kept verbatim")
	assert.Contains(t, e.RawXML, "&lt;div", "raw XML keeps the original escaping")
}

func TestToleratesBOMAndUnknownEncodingLabel(t *testing.T) { // S24
	doc := "\xEF\xBB\xBF" + `<?xml version="1.0" encoding="pt-br"?>
<feed xmlns="http://www.w3.org/2005/Atom"><entry><id>normativos_1</id><title>Resolução</title>
<updated>2026-12-03T18:00:10-03:00</updated><content type="html">Ação</content></entry></feed>`
	entries, err := atom.Parse([]byte(doc))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "Resolução", entries[0].Title)
	assert.Equal(t, "Ação", entries[0].ContentHTML)
}

func TestTranscodesLatin1(t *testing.T) {
	doc := []byte("<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><feed xmlns=\"http://www.w3.org/2005/Atom\"><entry><id>x_1</id><title>Not\xedcia</title><updated>2026-01-01T00:00:00Z</updated></entry></feed>")
	entries, err := atom.Parse(doc)
	require.NoError(t, err)
	assert.Equal(t, "Notícia", entries[0].Title)
	assert.Contains(t, entries[0].RawXML, "Notícia")
}

func TestRejectsNonAtomBodies(t *testing.T) { // S28
	_, err := atom.Parse([]byte(`<?xml version="1.0" encoding="pt-br"?><!DOCTYPE html><html><body>erro</body></html>`))
	assert.ErrorIs(t, err, atom.ErrNotAtom)
	_, err = atom.Parse([]byte(`<feed xmlns="http://www.w3.org/2005/Atom"><entry><id>1</id>`))
	assert.Error(t, err)
	_, err = atom.Parse([]byte(``))
	assert.Error(t, err)
}

func TestFetcherPassesURLAndWrapsParseErrors(t *testing.T) { // S25, S28
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = w.Write([]byte("<html>not a feed</html>"))
	}))
	defer srv.Close()

	s := domain.DefaultSettings()
	s.RateLimitPerSec = 1000
	f := atom.NewFetcher(bcbhttp.New(s))
	_, status, err := f.FetchAtom(context.Background(), srv.URL+"/api/feed/app/normativos/normativos?ano=2021")
	assert.Equal(t, "ano=2021", gotQuery)
	assert.Equal(t, 200, status)
	var fe *output.FetchError
	require.True(t, errors.As(err, &fe))
	assert.Equal(t, "<html>not a feed</html>", string(fe.Body))
}
