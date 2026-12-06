package wayback_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/adapter/output/internal/httptestutil"
	"bacen/features/bacen_cadastro/adapter/output/wayback"
	"bacen/features/bacen_cadastro/domain"
)

const cdx = `[["timestamp","statuscode"],
["20261125041728","200"],
["20250425201308","200"]]`

func server(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	gz, err := os.ReadFile("../../../parse/testdata/ctrab_wb_v2.html.gz")
	require.NoError(t, err)
	plain, err := os.ReadFile("../../../parse/testdata/ctrab_wb_v1.html")
	require.NoError(t, err)
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cdx/search/cdx":
			queries = append(queries, r.URL.RawQuery)
			if r.URL.Query().Get("url") == "empty" {
				return
			}
			_, _ = w.Write([]byte(cdx))
		case strings.HasPrefix(r.URL.Path, "/web/20261125041728id_/"):
			_, _ = w.Write(gz) // served gzip-encoded, no Content-Encoding
		case strings.HasPrefix(r.URL.Path, "/web/20250425201308id_/"):
			_, _ = w.Write(plain)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &queries
}

func TestCaptures_T11(t *testing.T) {
	srv, queries := server(t)
	c := wayback.NewWithBase(&httptestutil.Getter{}, srv.URL)
	ts, err := c.Captures(context.Background(), domain.CTrabURL)
	require.NoError(t, err)
	assert.Equal(t, []string{"20250425201308", "20261125041728"}, ts, "oldest first")
	q := (*queries)[0]
	assert.Contains(t, q, "collapse=digest")
	assert.Contains(t, q, "filter=statuscode%3A200")
	assert.Contains(t, q, "url=www.gov.br%2Ftrabalho-e-emprego")

	ts, err = c.Captures(context.Background(), "empty")
	require.NoError(t, err)
	assert.NotNil(t, ts)
	assert.Empty(t, ts)
}

func TestCapture_GzipAndPlain(t *testing.T) {
	srv, _ := server(t)
	c := wayback.NewWithBase(&httptestutil.Getter{}, srv.URL)
	body, u, err := c.Capture(context.Background(), "20261125041728", domain.CTrabURL)
	require.NoError(t, err)
	assert.Contains(t, string(body), "tabela-instituicoes", "decompressed")
	assert.Equal(t, srv.URL+"/web/20261125041728id_/"+domain.CTrabURL, u)
	body, _, err = c.Capture(context.Background(), "20250425201308", domain.CTrabURL)
	require.NoError(t, err)
	assert.Contains(t, string(body), "mceItemTable")

	_, _, err = c.Capture(context.Background(), "20990101000000", domain.CTrabURL)
	assert.ErrorContains(t, err, "404")
	_, _, err = c.Capture(context.Background(), "../../x", domain.CTrabURL)
	assert.ErrorContains(t, err, "bad timestamp")
}
