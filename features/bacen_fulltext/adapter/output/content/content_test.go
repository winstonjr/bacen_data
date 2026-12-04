package content_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/adapter/output/content"
	"bacen/features/bacen_fulltext/adapter/output/internal/httptestutil"
	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

// fixtures maps endpoint|tipo|numero to a captured response.
var fixtures = map[string]string{
	"exibeoutrasnormas|Comunicado|46447":         "comunicado_46447.json",
	"exibeoutrasnormas|Ato do Presidente|699":    "ato_do_presidente_699.json",
	"exibeoutrasnormas|Decisão Conjunta|20":      "decisao_conjunta_20.json",
	"exibenormativo|Resolução BCB|609":           "resolucao_bcb_609.json",
	"exibenormativo|Carta Circular|2038":         "carta_circular_2038.json",
	"exibenormativo|Instrução Normativa BCB|789": "instrucao_normativa_bcb_789.json",
}

// fakeBCB serves the fixtures; unknown documents get the empty conteudo that
// BCB returns from the wrong endpoint. /broken answers 500, /garbage HTML.
func fakeBCB(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ep := strings.TrimPrefix(r.URL.Path, "/")
		switch {
		case strings.HasPrefix(r.URL.Path, "/broken/"):
			http.Error(w, "upstream error", http.StatusInternalServerError)
			return
		case strings.HasPrefix(r.URL.Path, "/garbage/"):
			_, _ = w.Write([]byte("<html>maintenance</html>"))
			return
		}
		file, ok := fixtures[ep+"|"+r.URL.Query().Get("p1")+"|"+r.URL.Query().Get("p2")]
		if !ok {
			file = "empty_conteudo.json"
		}
		b, err := os.ReadFile("../testdata/content/" + file)
		require.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetch_S07_EndpointAndParams(t *testing.T) {
	srv := fakeBCB(t)
	g := &httptestutil.Getter{}
	c := content.NewWithBase(g, srv.URL+"/")

	doc, err := c.Fetch(context.Background(), domain.EndpointOutrasNormas, "Comunicado", "46447")
	require.NoError(t, err)
	require.NotNil(t, doc)
	assert.Equal(t, int64(136856), doc.ID)
	assert.Equal(t, srv.URL+"/exibeoutrasnormas?p1=Comunicado&p2=46447", g.Last())
	assert.Equal(t, "application/json", g.Accepts[0])

	doc, err = c.Fetch(context.Background(), domain.EndpointNormativo, "Resolução BCB", "609")
	require.NoError(t, err)
	assert.Equal(t, int64(53057), doc.ID)
	assert.Equal(t, srv.URL+"/exibenormativo?p1=Resolu%C3%A7%C3%A3o%20BCB&p2=609", g.Last(), "spaces as %20, UTF-8 escaped")
}

func TestFetch_EveryFixtureType(t *testing.T) {
	srv := fakeBCB(t)
	c := content.NewWithBase(&httptestutil.Getter{}, srv.URL)
	for key := range fixtures {
		parts := strings.Split(key, "|")
		doc, err := c.Fetch(context.Background(), domain.Endpoint(parts[0]), parts[1], parts[2])
		require.NoError(t, err, key)
		require.NotNil(t, doc, key)
		assert.Equal(t, parts[1], doc.Tipo, key)
		ep, known := domain.EndpointFor(doc.Tipo)
		assert.True(t, known)
		assert.Equal(t, domain.Endpoint(parts[0]), ep, key)
	}
}

func TestFetch_S10_S12_EmptyConteudo(t *testing.T) {
	srv := fakeBCB(t)
	c := content.NewWithBase(&httptestutil.Getter{}, srv.URL)
	doc, err := c.Fetch(context.Background(), domain.EndpointNormativo, "Comunicado", "46447")
	require.NoError(t, err)
	assert.Nil(t, doc, "wrong endpoint answers 200 with an empty conteudo")
}

func TestFetch_Errors(t *testing.T) {
	srv := fakeBCB(t)
	ctx := context.Background()

	c := content.NewWithBase(&httptestutil.Getter{}, srv.URL+"/broken")
	_, err := c.Fetch(ctx, domain.EndpointNormativo, "Resolução BCB", "609")
	var fe *output.FetchError
	require.True(t, errors.As(err, &fe))
	assert.Equal(t, 500, fe.Status)
	assert.Contains(t, string(fe.Body), "upstream error")

	c = content.NewWithBase(&httptestutil.Getter{}, srv.URL+"/garbage")
	_, err = c.Fetch(ctx, domain.EndpointNormativo, "Resolução BCB", "609")
	require.True(t, errors.As(err, &fe))
	assert.Equal(t, 200, fe.Status)
	assert.Contains(t, string(fe.Body), "maintenance")

	_, err = c.Fetch(ctx, domain.Endpoint("exibe; rm"), "x", "1")
	assert.Error(t, err)
}
