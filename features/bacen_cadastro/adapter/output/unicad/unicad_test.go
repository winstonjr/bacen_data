package unicad_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/adapter/output/internal/httptestutil"
	"bacen/features/bacen_cadastro/adapter/output/unicad"
	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

const (
	testdata = "../testdata/"
	guid     = "65fec4aa-6e59-417f-818d-03896b8f134b"
	prefix   = "/content/estabilidadefinanceira/relacao_instituicoes_funcionamento/"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(testdata + name)
	require.NoError(t, err)
	return b
}

// server replays the captured listing fixtures. listGUID is the GUID the
// listing endpoint accepts; conteudo is the content-entry body.
type server struct {
	t        *testing.T
	listGUID string
	conteudo []byte
	listHits atomic.Int32
	metaHits atomic.Int32
	listBody map[string][]byte // pasta → body override
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/servico/sitebcb/conteudosite":
		s.metaHits.Add(1)
		assert.Equal(s.t, "relacao_instituicoes_funcionamento", r.URL.Query().Get("identificador"))
		_, _ = w.Write(s.conteudo)
	case r.URL.Path == "/api/servico/sitebcb/Documentos/byListGuid":
		s.listHits.Add(1)
		q := r.URL.Query()
		assert.Equal(s.t, "estabilidadefinanceira", q.Get("tronco"))
		assert.Equal(s.t, "DataDocumento desc", q.Get("ordem"))
		if q.Get("guidLista") != s.listGUID {
			http.Error(w, "unknown list", http.StatusNotFound)
			return
		}
		pasta := q.Get("pasta")
		if b, ok := s.listBody[pasta]; ok {
			_, _ = w.Write(b)
			return
		}
		b, err := os.ReadFile(testdata + "list_" + pasta + ".json")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	case strings.HasPrefix(r.URL.Path, prefix):
		name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		b, err := os.ReadFile("../../../parse/testdata/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

func newServer(t *testing.T) (*server, *unicad.Client, *httptestutil.Getter) {
	t.Helper()
	s := &server{t: t, listGUID: guid, conteudo: fixture(t, "conteudosite.json"), listBody: map[string][]byte{}}
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	g := &httptestutil.Getter{}
	return s, unicad.NewWithBase(g, ts.URL), g
}

func TestList_EveryFolder_K03(t *testing.T) {
	_, c, _ := newServer(t)
	for _, src := range domain.SeedSources() {
		if src.Kind != domain.KindUnicadFile {
			continue
		}
		t.Run(src.Pasta, func(t *testing.T) {
			items, err := c.List(context.Background(), src.Pasta)
			require.NoError(t, err)
			require.Len(t, items, 3)
			for _, it := range items {
				assert.Contains(t, it.URL, prefix+src.Pasta+"/")
				assert.Positive(t, it.Size)
				assert.False(t, it.PublishedAt.IsZero())
				assert.Regexp(t, `^20\d{4}$`, it.Period)
				assert.True(t, strings.HasSuffix(it.Name, ".zip"))
			}
		})
	}
}

func TestList_Conglomerados(t *testing.T) {
	_, c, g := newServer(t)
	items, err := c.List(context.Background(), "Conglomerados")
	require.NoError(t, err)
	first := items[0]
	assert.Equal(t, "102026CONGLOMERADO.zip", first.Name)
	assert.Equal(t, "202610", first.Period, "DataDocumento 2026-10-01T03:00:00Z is October in Brasília")
	assert.Equal(t, int64(82991), first.Size)
	assert.True(t, first.PublishedAt.Equal(time.Date(2026, 11, 6, 14, 1, 3, 0, time.UTC)))
	assert.True(t, strings.HasSuffix(first.URL, prefix+"Conglomerados/102026CONGLOMERADO.zip"))
	assert.Contains(t, g.Last(), "pasta=Conglomerados")
	assert.Equal(t, "application/json", g.Accepts[len(g.Accepts)-1])
}

func TestList_ResolvesGUIDOnceAndAgainAfterRejection(t *testing.T) {
	s, c, _ := newServer(t)
	ctx := context.Background()
	_, err := c.List(ctx, "Consorcios-adm")
	require.NoError(t, err)
	_, err = c.List(ctx, "Cooperativas-de-credito")
	require.NoError(t, err)
	assert.Equal(t, int32(1), s.metaHits.Load(), "the GUID is resolved once")

	// BCB moves the list to a new GUID: the stale one gets a 404, the client
	// reads the content entry again and retries once.
	s.listGUID = "11111111-2222-3333-4444-555555555555"
	s.conteudo = []byte(`{"conteudo":[{"tronco":"estabilidadefinanceira","guidLista":"11111111-2222-3333-4444-555555555555"}]}`)
	items, err := c.List(ctx, "Consorcios-adm")
	require.NoError(t, err)
	assert.Len(t, items, 3)
	assert.Equal(t, int32(2), s.metaHits.Load())
}

func TestList_FallbackGUIDWhenContentEntryFails(t *testing.T) {
	s, c, _ := newServer(t)
	s.conteudo = []byte(`not json`)
	items, err := c.List(context.Background(), "Consorcios-adm")
	require.NoError(t, err)
	assert.Len(t, items, 3)
}

func TestList_RejectsMalformedListings(t *testing.T) {
	ok := `{"Url":"` + prefix + `Consorcios-adm/202610ADMCONSORCIO.zip","Nome":"202610ADMCONSORCIO.zip","Tamanho":"100","DataPublicacao":"2026-11-06T14:01:03Z","DataDocumento":"2026-10-01T03:00:00Z"}`
	for name, body := range map[string]string{
		"not json":        `<html>`,
		"no conteudo":     `{}`,
		"foreign URL":     `{"conteudo":[{"Url":"https://evil.example/x.zip","Tamanho":"1","DataPublicacao":"2026-11-06T14:01:03Z","DataDocumento":"2026-10-01T03:00:00Z"}]}`,
		"other folder":    `{"conteudo":[` + strings.Replace(ok, "Consorcios-adm/", "Conglomerados/", 1) + `]}`,
		"bad size":        `{"conteudo":[` + strings.Replace(ok, `"100"`, `"abc"`, 1) + `]}`,
		"bad publication": `{"conteudo":[` + strings.Replace(ok, "2026-11-06T14:01:03Z", "ontem", 1) + `]}`,
		"bad document":    `{"conteudo":[` + strings.Replace(ok, "2026-10-01T03:00:00Z", "", 1) + `]}`,
		"duplicate month": `{"conteudo":[` + ok + `,` + strings.Replace(ok, "202610ADMCONSORCIO", "202610ADMCONSORCIO_v2", 2) + `]}`,
	} {
		t.Run(name, func(t *testing.T) {
			s, c, _ := newServer(t)
			s.listBody["Consorcios-adm"] = []byte(body)
			_, err := c.List(context.Background(), "Consorcios-adm")
			require.Error(t, err)
			var fe *output.FetchError
			assert.ErrorAs(t, err, &fe)
			assert.Equal(t, int32(1), s.listHits.Load(), "a malformed 200 is not retried")
			assert.Equal(t, int32(1), s.metaHits.Load())
		})
	}
	s, c, _ := newServer(t)
	s.listBody["Consorcios-adm"] = []byte(`{"conteudo":[]}`)
	items, err := c.List(context.Background(), "Consorcios-adm")
	require.NoError(t, err, "an empty folder is a valid answer")
	assert.Empty(t, items)
	_, err = c.List(context.Background(), "")
	assert.Error(t, err)
}

func TestList_ServerErrorIsNotRetriedWithNewGUID(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/servico/sitebcb/Documentos/byListGuid" {
			hits.Add(1)
		}
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer ts.Close()
	c := unicad.NewWithBase(&httptestutil.Getter{}, ts.URL)
	_, err := c.List(context.Background(), "Consorcios-adm")
	var fe *output.FetchError
	require.ErrorAs(t, err, &fe)
	assert.Equal(t, http.StatusServiceUnavailable, fe.Status)
	assert.Equal(t, int32(1), hits.Load())
}

func TestDownload(t *testing.T) {
	_, c, g := newServer(t)
	items, err := c.List(context.Background(), "Consorcios-adm")
	require.NoError(t, err)
	b, err := c.Download(context.Background(), items[0].URL)
	require.NoError(t, err)
	assert.Equal(t, fixture(t, "../../../parse/testdata/202610ADMCONSORCIO.zip"), b)
	assert.Contains(t, g.Accepts[len(g.Accepts)-1], "application/zip")

	_, err = c.Download(context.Background(), strings.Replace(items[0].URL, "202610", "199901", 1))
	var fe *output.FetchError
	require.ErrorAs(t, err, &fe)
	assert.Equal(t, http.StatusNotFound, fe.Status)

	_, err = c.Download(context.Background(), "https://evil.example/x.zip")
	assert.Error(t, err)
}
