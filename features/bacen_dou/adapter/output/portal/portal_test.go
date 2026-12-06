package portal_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_dou/adapter/output/portal"
	"bacen/features/bacen_dou/domain"
	"bacen/features/bacen_dou/port/output"
)

type doer struct{}

func (doer) Do(ctx context.Context, req *http.Request) (int, http.Header, []byte, error) {
	resp, err := http.DefaultClient.Do(req.WithContext(ctx))
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b, err
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/" + name)
	require.NoError(t, err)
	return b
}

type fake struct {
	t        *testing.T
	mu       sync.Mutex
	forms    []string
	cookies  []string
	starts   int
	expireAt int // search number that answers with the start page
	searches int
	block    string // "edge" | "f5"
}

func (f *fake) handler() http.Handler {
	start := fixture(f.t, "portal_start.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/imprensa/core/start.action":
			f.starts++
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "s1"})
			_, _ = w.Write(start)
		case strings.HasPrefix(r.URL.Path, "/imprensa/core/consulta.action"):
			f.searches++
			_ = r.ParseForm()
			f.forms = append(f.forms, r.PostForm.Get("edicao.txtPesquisa")+"|"+r.PostForm.Get("edicao.dtInicio")+"|"+
				r.PostForm.Get("edicao.dtFim")+"|"+r.PostForm.Get("edicao.ano")+"|"+r.PostForm.Get("edicao.paginaAtual")+"|"+
				r.PostForm.Get("edicao.jornal"))
			f.cookies = append(f.cookies, r.Header.Get("Cookie"))
			switch {
			case f.block == "edge":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write(fixture(f.t, "portal_rejected_edge.html"))
			case f.block == "f5":
				_, _ = w.Write(fixture(f.t, "portal_rejected_f5.html"))
			case f.searches == f.expireAt:
				_, _ = w.Write(start)
			case r.PostForm.Get("edicao.ano") == "2020":
				_, _ = w.Write(fixture(f.t, "portal_result_none.html"))
			case r.PostForm.Get("edicao.paginaAtual") == "2":
				_, _ = w.Write(fixture(f.t, "portal_result_p2.html"))
			default:
				_, _ = w.Write(fixture(f.t, "portal_result_p1.html"))
			}
		case r.URL.Path == "/imprensa/servlet/INPDFViewer":
			assert.Contains(f.t, r.Header.Get("Referer"), "/imprensa/jsp/visualiza/index.jsp?jornal=530&pagina="+r.URL.Query().Get("pagina")+"&data=04/12/2026")
			if r.URL.Query().Get("pagina") == "150" {
				w.Header().Set("Content-Type", "application/pdf")
				_, _ = w.Write(fixture(f.t, "dou3_20261204_p150.pdf"))
				return
			}
			_, _ = w.Write([]byte("<html>erro</html>"))
		default:
			http.NotFound(w, r)
		}
	})
}

func setup(t *testing.T) (*portal.Client, *fake) {
	f := &fake{t: t, expireAt: -1}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return portal.NewWithBase(doer{}, srv.URL+"/imprensa").WithoutWait(), f
}

var nov = domain.SearchRange{Year: 2026, From: time.Date(2026, 11, 1, 0, 0, 0, 0, domain.BRT), To: time.Date(2026, 11, 30, 0, 0, 0, 0, domain.BRT)}

func TestSearchAndPaging_D2(t *testing.T) {
	c, f := setup(t)
	ctx := context.Background()
	p1, err := c.Search(ctx, "departamento de organização do sistema financeiro", nov, 1)
	require.NoError(t, err)
	assert.Equal(t, 17, p1.Total)
	require.Len(t, p1.Hits, 10)
	assert.Equal(t, output.SearchHit{Data: time.Date(2026, 11, 27, 0, 0, 0, 0, domain.BRT), Jornal: "530", Pagina: 250,
		Title: "Diário Oficial da União - Seção 3 Edição nr 223 de 27/11/2026 - Pág. 250"}, p1.Hits[0])
	p2, err := c.Search(ctx, "departamento de organização do sistema financeiro", nov, 2)
	require.NoError(t, err)
	assert.Len(t, p2.Hits, 7)
	assert.Equal(t, 1, f.starts, "one session for both pages")
	assert.Equal(t, "departamento de organização do sistema financeiro|01/11|30/11|2026|2|"+portal.Secao3, f.forms[1])
	assert.Contains(t, f.cookies[1], "JSESSIONID=s1")

	none, err := c.Search(ctx, "x", domain.SearchRange{Year: 2020, From: time.Date(2020, 1, 1, 0, 0, 0, 0, domain.BRT), To: time.Date(2020, 1, 31, 0, 0, 0, 0, domain.BRT)}, 1)
	require.NoError(t, err)
	assert.Zero(t, none.Total)
	assert.Empty(t, none.Hits)
}

func TestNoDoubleQuotes_D12(t *testing.T) {
	c, f := setup(t)
	_, err := c.Search(context.Background(), `"capital"`, nov, 1)
	assert.Error(t, err)
	assert.Zero(t, f.searches, "never sent")
}

func TestFirewall_D12(t *testing.T) {
	for _, kind := range []string{"edge", "f5"} {
		c, f := setup(t)
		f.block = kind
		_, err := c.Search(context.Background(), "capital", nov, 1)
		assert.ErrorIs(t, err, output.ErrBlocked, kind)
	}
}

func TestExpiredSession_D13(t *testing.T) {
	c, f := setup(t)
	f.expireAt = 1
	res, err := c.Search(context.Background(), "capital", nov, 1)
	require.NoError(t, err)
	assert.Equal(t, 17, res.Total)
	assert.Equal(t, 2, f.starts, "a new session was opened")
	assert.Equal(t, 2, f.searches, "and the search retried once")
}

func TestPage(t *testing.T) {
	c, _ := setup(t)
	k := domain.PageKey{Data: "2026-12-04", Jornal: "530", Pagina: 150}
	b, err := c.Page(context.Background(), k)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(b), "%PDF"))
	_, err = c.Page(context.Background(), domain.PageKey{Data: "2026-12-04", Jornal: "530", Pagina: 151})
	var fe *output.FetchError
	assert.True(t, errors.As(err, &fe))
	assert.Equal(t, "https://pesquisa.in.gov.br/imprensa/jsp/visualiza/index.jsp?jornal=530&pagina=150&data=04/12/2026",
		portal.ViewerURL(portal.Base, k))
}

func TestGapBetweenRequests_D12(t *testing.T) {
	f := &fake{t: t, expireAt: -1}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	c := portal.NewWithBase(doer{}, srv.URL+"/imprensa")
	c.SetGap(150 * time.Millisecond)
	start := time.Now()
	_, err := c.Search(context.Background(), "capital", nov, 1) // start + search
	require.NoError(t, err)
	_, err = c.Search(context.Background(), "capital", nov, 2)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond, "3 requests, 2 gaps")
}
