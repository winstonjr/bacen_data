package domain

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fixtures = "../adapter/output/testdata/"

func TestDecodeIFData_Fixture(t *testing.T) {
	b, err := os.ReadFile(fixtures + "ifdata_cadastro_202606.json")
	require.NoError(t, err)
	rows, err := DecodeIFData(b)
	require.NoError(t, err)
	require.Len(t, rows, 16)
	var tmb *IFDataRow
	situacoes := map[string]bool{}
	for i := range rows {
		situacoes[rows[i].Situacao] = true
		assert.Len(t, rows[i].Hash, 64)
		if rows[i].CodInst == "65815966" {
			tmb = &rows[i]
		}
	}
	require.NotNil(t, tmb)
	assert.Equal(t, "TMB SOCIEDADE DE CRÉDITO DIRETO S.A.", tmb.NomeInstituicao)
	assert.Equal(t, "Sociedade de Crédito Direto", tmb.SegmentoTb)
	assert.Equal(t, "S5", tmb.Sr)
	assert.Equal(t, "I", tmb.Situacao)
	assert.Equal(t, 180001, *tmb.DataInicioAtividade, "unknown start date kept raw")
	assert.Equal(t, "65815966", tmb.CNPJRaiz())
	assert.Equal(t, map[string]bool{"A": true, "I": true, "F": true, "LO": true, "LE": true}, situacoes)
}

func TestDecodeIFData_Empty_K18(t *testing.T) {
	b, err := os.ReadFile(fixtures + "ifdata_cadastro_empty.json")
	require.NoError(t, err)
	rows, err := DecodeIFData(b)
	require.NoError(t, err)
	assert.Empty(t, rows)
	_, err = DecodeIFData([]byte(`{"error":"x"}`))
	assert.Error(t, err, "missing value array is not an empty quarter")
	_, err = DecodeIFData([]byte(`{"value":[{"Data":"202606"}]}`))
	assert.Error(t, err)
}

func TestCanonicalHash_IgnoresOrderAndSpacing_K20(t *testing.T) {
	a, err := CanonicalHash([]byte(`{"CodInst":"65815966","Situacao":"I","Sr":"S5"}`))
	require.NoError(t, err)
	b, err := CanonicalHash([]byte(`{ "Sr":"S5",  "Situacao":"I", "CodInst":"65815966" }`))
	require.NoError(t, err)
	c, err := CanonicalHash([]byte(`{"CodInst":"65815966","Situacao":"A","Sr":"S5"}`))
	require.NoError(t, err)
	assert.Equal(t, a, b)
	assert.NotEqual(t, a, c)
}

func TestDecodeSnapshot_BaaS_K22(t *testing.T) {
	b, err := os.ReadFile(fixtures + "baas.json")
	require.NoError(t, err)
	rows, err := DecodeSnapshot(SourceBaaS, b)
	require.NoError(t, err)
	require.Len(t, rows, 10)
	keys := map[string]bool{}
	for _, r := range rows {
		keys[r.Key] = true
		assert.Len(t, r.CNPJRaiz, 8)
		assert.Len(t, r.Hash, 64)
	}
	assert.Len(t, keys, 10, "keys are unique")
}

func TestDecodeSnapshot_Dominios(t *testing.T) {
	b, err := os.ReadFile(fixtures + "dominios.json")
	require.NoError(t, err)
	rows, err := DecodeSnapshot(SourceDominios, b)
	require.NoError(t, err)
	require.Len(t, rows, 9)
	noDomain := 0
	for _, r := range rows {
		if r.Key == r.CNPJRaiz+"|" {
			noDomain++
		}
	}
	assert.Equal(t, 3, noDomain, "'Sem domínio verificado' rows are keyed by CNPJ alone")
}

func TestDecodeSnapshot_Errors(t *testing.T) {
	_, err := DecodeSnapshot("nope", []byte(`{"value":[]}`))
	assert.Error(t, err)
	_, err = DecodeSnapshot(SourceDominios, []byte(`{"value":[{"CNPJ":"","DOMINIO":"bb.com.br"}]}`))
	assert.ErrorContains(t, err, "empty key")
	_, err = DecodeSnapshot(SourceBaaS, []byte(`{"value":[{"CnpjInstituicaoFinanceira":"1","CnpjTomadorDeServicos":"2","DataInicioVinculo":""}]}`))
	assert.ErrorContains(t, err, "empty key")
	_, err = DecodeSnapshot(SourceDominios, []byte(`{"value":[{"CNPJ":"1","DOMINIO":"a"},{"CNPJ":"1","DOMINIO":"a"}]}`))
	assert.ErrorContains(t, err, "duplicate")
	_, err = DecodeSnapshot(SourceBaaS, []byte(`{}`))
	assert.Error(t, err)
}
