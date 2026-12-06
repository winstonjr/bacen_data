package govbr_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/adapter/output/govbr"
	"bacen/features/bacen_cadastro/adapter/output/internal/httptestutil"
	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

func TestCTrabPage(t *testing.T) {
	page, err := os.ReadFile("../../../parse/testdata/ctrab_live.html")
	require.NoError(t, err)
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write(page)
	}))
	defer srv.Close()
	g := &httptestutil.Getter{}
	c := govbr.NewWithURL(g, srv.URL+"/instituicoes-habilitadas")
	body, u, err := c.CTrabPage(context.Background())
	require.NoError(t, err)
	assert.Equal(t, page, body)
	assert.Equal(t, srv.URL+"/instituicoes-habilitadas", u)
	assert.Equal(t, []string{"text/html"}, g.Accepts)

	status = http.StatusServiceUnavailable
	_, _, err = c.CTrabPage(context.Background())
	var fe *output.FetchError
	require.ErrorAs(t, err, &fe)
	assert.Equal(t, 503, fe.Status)

	_, _, err = govbr.NewWithURL(g, "file:///etc/passwd").CTrabPage(context.Background())
	assert.ErrorContains(t, err, "invalid page URL")
	assert.Equal(t, domain.CTrabURL, func() string { _, u, _ := govbr.New(failGetter{}).CTrabPage(context.Background()); return u }())
}

type failGetter struct{}

func (failGetter) Get(context.Context, string, string) ([]byte, int, error) {
	return nil, 0, assert.AnError
}
