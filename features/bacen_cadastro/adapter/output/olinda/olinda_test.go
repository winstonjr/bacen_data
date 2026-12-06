package olinda_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/adapter/output/internal/httptestutil"
	"bacen/features/bacen_cadastro/adapter/output/olinda"
	"bacen/features/bacen_cadastro/domain"
	"bacen/features/bacen_cadastro/port/output"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../testdata/" + name)
	require.NoError(t, err)
	return b
}

// newServer serves fixtures by request path; status overrides the response code.
func newServer(t *testing.T, routes map[string][]byte, status int) (*olinda.Client, *httptestutil.Getter) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "json", r.URL.Query().Get("$format"))
		if status != 0 {
			http.Error(w, "boom", status)
			return
		}
		b, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(ts.Close)
	g := &httptestutil.Getter{}
	return olinda.NewWithBase(g, ts.URL), g
}

func TestQuarter_K17(t *testing.T) {
	c, g := newServer(t, map[string][]byte{
		"/IFDATA/versao/v1/odata/IfDataCadastro(AnoMes=202606)": fixture(t, "ifdata_cadastro_202606.json"),
	}, 0)
	rows, err := c.Quarter(context.Background(), "202606")
	require.NoError(t, err)
	require.Len(t, rows, 16)
	var tmb *domain.IFDataRow
	for i := range rows {
		if rows[i].CodInst == "65815966" {
			tmb = &rows[i]
		}
	}
	require.NotNil(t, tmb)
	assert.Equal(t, "I", tmb.Situacao)
	assert.Equal(t, "S5", tmb.Sr)
	assert.NotEmpty(t, tmb.Hash)
	assert.Contains(t, g.Last(), "IfDataCadastro(AnoMes=202606)?%24format=json")
}

func TestQuarter_EmptyIsNotAnError_K18(t *testing.T) {
	c, _ := newServer(t, map[string][]byte{
		"/IFDATA/versao/v1/odata/IfDataCadastro(AnoMes=202609)": fixture(t, "ifdata_cadastro_empty.json"),
	}, 0)
	rows, err := c.Quarter(context.Background(), "202609")
	require.NoError(t, err)
	assert.Empty(t, rows)
}

func TestQuarter_Errors(t *testing.T) {
	ctx := context.Background()
	c, _ := newServer(t, nil, 0)
	_, err := c.Quarter(ctx, "202605")
	assert.Error(t, err, "not a quarter: no request")

	c, _ = newServer(t, nil, http.StatusInternalServerError)
	_, err = c.Quarter(ctx, "202606")
	var fe *output.FetchError
	require.ErrorAs(t, err, &fe)
	assert.Equal(t, http.StatusInternalServerError, fe.Status)

	for name, body := range map[string]string{
		"html":          `<html>`,
		"no value":      `{"@odata.context":"x"}`,
		"other quarter": `{"value":[{"CodInst":"65815966","Data":"202603"}]}`,
		"no CodInst":    `{"value":[{"Data":"202606"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newServer(t, map[string][]byte{"/IFDATA/versao/v1/odata/IfDataCadastro(AnoMes=202606)": []byte(body)}, 0)
			_, err := c.Quarter(ctx, "202606")
			assert.ErrorAs(t, err, &fe)
		})
	}
}

func TestSnapshots_K22(t *testing.T) {
	c, _ := newServer(t, map[string][]byte{
		"/Instituicoes_em_funcionamento/versao/v1/odata/TomadoresDeServicosBaas()": fixture(t, "baas.json"),
		"/Instituicoes_em_funcionamento/versao/v1/odata/DominiosVerificados":       fixture(t, "dominios.json"),
	}, 0)
	baas, err := c.Snapshot(context.Background(), domain.SourceBaaS)
	require.NoError(t, err)
	assert.Len(t, baas, 10)
	for _, r := range baas {
		assert.Len(t, r.CNPJRaiz, 8)
		assert.Contains(t, r.Key, "|")
	}
	dom, err := c.Snapshot(context.Background(), domain.SourceDominios)
	require.NoError(t, err)
	assert.Len(t, dom, 9)

	_, err = c.Snapshot(context.Background(), "unknown")
	assert.Error(t, err)
}

func TestSnapshot_FailureIsAnError_K23(t *testing.T) {
	c, _ := newServer(t, nil, http.StatusInternalServerError)
	rows, err := c.Snapshot(context.Background(), domain.SourceBaaS)
	var fe *output.FetchError
	require.ErrorAs(t, err, &fe)
	assert.Nil(t, rows, "a failed snapshot returns no rows, so nothing can be marked removed")

	c, _ = newServer(t, map[string][]byte{
		"/Instituicoes_em_funcionamento/versao/v1/odata/TomadoresDeServicosBaas()": []byte(`{"value":[{"CnpjInstituicaoFinanceira":"1"}]}`),
	}, 0)
	_, err = c.Snapshot(context.Background(), domain.SourceBaaS)
	assert.ErrorAs(t, err, &fe, "a row without its key fields rejects the response")
}

func TestURLs(t *testing.T) {
	c := olinda.New(nil)
	u, err := c.QuarterURL("202606")
	require.NoError(t, err)
	assert.Equal(t, "https://olinda.bcb.gov.br/olinda/servico/IFDATA/versao/v1/odata/IfDataCadastro(AnoMes=202606)?%24format=json", u)
	u, err = c.SnapshotURL(domain.SourceDominios)
	require.NoError(t, err)
	assert.Equal(t, "https://olinda.bcb.gov.br/olinda/servico/Instituicoes_em_funcionamento/versao/v1/odata/DominiosVerificados?%24format=json", u)
}
