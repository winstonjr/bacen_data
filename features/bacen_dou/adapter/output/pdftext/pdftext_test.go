package pdftext_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_dou/adapter/output/pdftext"
)

func TestText_DOUPages(t *testing.T) {
	e := pdftext.New()
	t.Cleanup(func() { _ = e.Close() })
	for name, want := range map[string][]string{
		"dou3_20261204_p150.pdf": {"317296 - Banco Digimais S.A. (CNPJ 92.874.270)", "PROCESSO DECIDIDO PELA DIRETORIA COLEGIADA"},
		"dou3_20200131_p31.pdf":  {"(CNPJ 32.588.139)", "DEPARTAMENTO DE ORGANIZAÇÃO DO SISTEMA FINANCEIRO"},
	} {
		b, err := os.ReadFile("../../../testdata/" + name)
		require.NoError(t, err)
		txt, err := e.Text(b)
		require.NoError(t, err, name)
		flat := strings.Join(strings.Fields(txt), " ")
		for _, w := range want {
			assert.Contains(t, flat, w, name)
		}
	}
	_, err := e.Text([]byte("not a pdf"))
	assert.Error(t, err)
	_, err = e.Text(nil)
	assert.Error(t, err)
}
