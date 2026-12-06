package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDocumentos(t *testing.T) {
	got := ParseDocumentos("C_Circ_2038_v1_O.pdf;173#;C_Circ_2038_v2_L.pdf;174#;")
	assert.Equal(t, []PDFFile{
		{Name: "C_Circ_2038_v1_O.pdf", Version: 1, Variant: "O"},
		{Name: "C_Circ_2038_v2_L.pdf", Version: 2, Variant: "L"},
	}, got)
	assert.Empty(t, ParseDocumentos(""))
	assert.Equal(t, []PDFFile{{Name: "Anexo.PDF"}}, ParseDocumentos("Anexo.PDF;1#;planilha.xls;2#;Anexo.PDF;3#;"))
}

func TestSelectPDF(t *testing.T) { // S18
	for docs, want := range map[string]string{
		"X_v1_O.pdf;1#;X_v2_L.pdf;2#;":                             "X_v2_L.pdf",
		"X_v1_O.pdf;1#;X_v2_L.pdf;2#;X_v2_P.pdf;3#;X_v3_P.pdf;4#;": "X_v3_P.pdf",
		"X_v1_O.pdf;1#;": "X_v1_O.pdf",
		"X_v2_P.pdf;1#;X_v2_L.pdf;2#;X_v2_O.pdf;3#;":            "X_v2_L.pdf",
		"X_v2_P.pdf;1#;X_v2_O.pdf;3#;":                          "X_v2_O.pdf",
		"Res_Conj_0001_v9_P.pdf;1#;Res_Conj_0001_v10_L.pdf;2#;": "Res_Conj_0001_v10_L.pdf",
	} {
		f, ok := SelectPDF(ParseDocumentos(docs))
		require.True(t, ok, docs)
		assert.Equal(t, want, f.Name, docs)
	}
	_, ok := SelectPDF(nil)
	assert.False(t, ok)
}

func TestSelectPDF_Fixture(t *testing.T) { // S17
	c, err := DecodeContent(fixture(t, "content/carta_circular_2038.json"))
	require.NoError(t, err)
	f, ok := SelectPDF(ParseDocumentos(c.Documentos))
	require.True(t, ok)
	assert.Equal(t, PDFFile{Name: "C_Circ_2038_v2_L.pdf", Version: 2, Variant: "L"}, f)
}

func TestIsPDF(t *testing.T) { // S20
	assert.True(t, IsPDF(fixture(t, "pdf/C_Circ_2038_v2_L.pdf")))
	assert.False(t, IsPDF([]byte("<!DOCTYPE html><html>")))
	assert.False(t, IsPDF(nil))
}
