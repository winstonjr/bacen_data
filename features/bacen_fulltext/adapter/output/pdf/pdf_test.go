package pdf_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/adapter/output/internal/httptestutil"
	"bacen/features/bacen_fulltext/adapter/output/pdf"
	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

func fakeAttachments(t *testing.T) *httptest.Server {
	t.Helper()
	body, err := os.ReadFile("../testdata/pdf/C_Circ_2038_v2_L.pdf")
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/Lists/Normativos/Attachments/39798/C_Circ_2038_v2_L.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write(body)
		case "/Lists/Normativos/Attachments/39798/Anexo%20I.pdf":
			_, _ = w.Write([]byte("%PDF-1.4 anexo"))
		case "/Lists/Normativos/Attachments/1/error_page.pdf":
			_, _ = w.Write([]byte("<!DOCTYPE html><html>erro</html>")) // 200 with HTML (S20)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetch_S17(t *testing.T) {
	srv := fakeAttachments(t)
	g := &httptestutil.Getter{}
	f := pdf.NewWithBase(g, srv.URL+"/Lists/Normativos/Attachments/")
	body, u, err := f.Fetch(context.Background(), "39798", "C_Circ_2038_v2_L.pdf")
	require.NoError(t, err)
	assert.True(t, domain.IsPDF(body))
	assert.Equal(t, srv.URL+"/Lists/Normativos/Attachments/39798/C_Circ_2038_v2_L.pdf", u)
	assert.Equal(t, "application/pdf", g.Accepts[0])

	body, u, err = f.Fetch(context.Background(), "39798", "Anexo I.pdf")
	require.NoError(t, err)
	assert.Equal(t, srv.URL+"/Lists/Normativos/Attachments/39798/Anexo%20I.pdf", u)
	assert.True(t, domain.IsPDF(body))
}

func TestFetch_S20_HTMLBodyIsReturnedForTheServiceToReject(t *testing.T) {
	srv := fakeAttachments(t)
	f := pdf.NewWithBase(&httptestutil.Getter{}, srv.URL+"/Lists/Normativos/Attachments")
	body, _, err := f.Fetch(context.Background(), "1", "error_page.pdf")
	require.NoError(t, err)
	assert.False(t, domain.IsPDF(body))
}

func TestFetch_NotFound(t *testing.T) {
	srv := fakeAttachments(t)
	f := pdf.NewWithBase(&httptestutil.Getter{}, srv.URL+"/Lists/Normativos/Attachments")
	_, u, err := f.Fetch(context.Background(), "39798", "missing.pdf")
	var fe *output.FetchError
	require.True(t, errors.As(err, &fe))
	assert.Equal(t, 404, fe.Status)
	assert.Equal(t, u, fe.URL)
}

func TestURL_RejectsPathEscapes(t *testing.T) {
	f := pdf.New(&httptestutil.Getter{})
	u, err := f.URL("39798", "C_Circ_2038_v2_L.pdf")
	require.NoError(t, err)
	assert.Equal(t, "https://normativos.bcb.gov.br/Lists/Normativos/Attachments/39798/C_Circ_2038_v2_L.pdf", u)
	for _, bad := range [][2]string{
		{"", "a.pdf"}, {"39798/..", "a.pdf"}, {"abc", "a.pdf"},
		{"39798", ""}, {"39798", "../x.pdf"}, {"39798", "a/b.pdf"}, {"39798", `a\b.pdf`}, {"39798", "a.pdf?x=1"}, {"39798", ".."},
	} {
		_, err := f.URL(bad[0], bad[1])
		assert.Error(t, err, "%q", bad)
	}
}
