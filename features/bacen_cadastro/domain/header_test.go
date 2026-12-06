package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func names(cols []Column) map[string]string {
	m := map[string]string{}
	for _, c := range cols {
		m[c.Raw] = c.Name
	}
	return m
}

func TestNormalizeHeader(t *testing.T) {
	for in, want := range map[string]string{
		"NOME INSTITUIÇÃO   ": "NOMEINSTITUICAO",
		"NOMEINSTITUIÇÃO":     "NOMEINSTITUICAO",
		"Sítio na Internet":   "SITIONAINTERNET",
		"E-MAIL":              "EMAIL",
		"DT. INICIO":          "DTINICIO",
		"CÓD COMPE BCO":       "CODCOMPEBCO",
		"":                    "",
	} {
		assert.Equal(t, want, NormalizeHeader(in), in)
	}
}

func TestDetectHeader(t *testing.T) {
	l, ok := DetectHeader([]string{"", "CNPJ      ", "NOME INSTITUIÇÃO"})
	assert.True(t, ok)
	assert.Equal(t, LayoutSedes, l)
	for _, first := range []string{"NOME DO CONGLOMERADO          ", "NOME CONGLOMERADO"} {
		l, ok = DetectHeader([]string{first, "CLASSE"})
		assert.True(t, ok, first)
		assert.Equal(t, LayoutConglomerados, l)
	}
	for _, row := range [][]string{nil, {"", " "}, {"Posição: 30.10.2026"}, {"00.066.670", "CNPJ"}} {
		_, ok = DetectHeader(row)
		assert.False(t, ok, row)
	}
}

func TestMapHeader_ModernSociedades_K08(t *testing.T) {
	h := strings.Split("CNPJ      |NOME INSTITUIÇÃO   |SEGMENTO |ENDEREÇO|COMPLEMENTO|BAIRRO|CEP|CIDADE|UF|DDD  |FONE|E-MAIL|SITIO NA INTERNET|MUNICIPIO IBGE", "|")
	cols, err := MapHeader(LayoutSedes, h)
	require.NoError(t, err)
	n := names(cols)
	assert.Equal(t, ColNome, n["NOME INSTITUIÇÃO"])
	assert.Equal(t, ColMunicipio, n["CIDADE"])
	assert.Equal(t, ColEmail, n["E-MAIL"])
	assert.Equal(t, ColSite, n["SITIO NA INTERNET"])
	assert.Equal(t, ColMunicipioIBGE, n["MUNICIPIO IBGE"])
	assert.Equal(t, 13, cols[13].Index)
}

func TestMapHeader_EnderecoEletronicoByContext(t *testing.T) {
	// Next to SÍTIO NA INTERNET it is the e-mail (2008–2019 files)…
	cols, err := MapHeader(LayoutSedes, strings.Split("CNPJ|NOME INSTITUIÇÃO|ENDEREÇO ELETRÔNICO|SÍTIO NA INTERNET", "|"))
	require.NoError(t, err)
	assert.Equal(t, ColEmail, names(cols)["ENDEREÇO ELETRÔNICO"])
	// …next to EMAIL it is the website (2007 files).
	cols, err = MapHeader(LayoutSedes, strings.Split("CNPJ|NOME INSTITUIÇÃO|EMAIL|ENDEREÇO ELETRONICO", "|"))
	require.NoError(t, err)
	assert.Equal(t, ColSite, names(cols)["ENDEREÇO ELETRONICO"])
	assert.Equal(t, ColEmail, names(cols)["EMAIL"])
}

func TestMapHeader_OldVariants(t *testing.T) {
	cols, err := MapHeader(LayoutSedes, strings.Split("CNPJ|NOMEINSTITUIÇÃO|SEGMENTOS|TIPO COOPERATIVA|CLASSE COOPER|CART COMERCIAL|CÓD COMPE BCO|SÍTIONAINTERNET|END PAGINA INTERNET X", "|"))
	require.NoError(t, err)
	n := names(cols)
	assert.Equal(t, ColNome, n["NOMEINSTITUIÇÃO"])
	assert.Equal(t, ColSegmento, n["SEGMENTOS"])
	assert.Equal(t, ColTipoCooperativa, n["TIPO COOPERATIVA"])
	assert.Equal(t, ColClasse, n["CLASSE COOPER"])
	assert.Equal(t, ColCarteiraComercial, n["CART COMERCIAL"])
	assert.Equal(t, ColCodCompensacao, n["CÓD COMPE BCO"])
	assert.Equal(t, ColSite, n["SÍTIONAINTERNET"])
	assert.Equal(t, "", n["END PAGINA INTERNET X"], "unknown column kept for extra_json (K14)")
}

func TestMapHeader_ConglomeradoAliases_K10(t *testing.T) {
	for _, h := range []string{
		"NOME DO CONGLOMERADO|CLASSE DO CONGLOMERADO|CNPJ PARTIC|NOME PARTICIPANTE|TIPO PARTICIPACAO|DT. INICIO|UF",
		"NOME DO CONGLOMERADO|CLASSE DO CONGLOMERADO|CNPJ PARTICIPANTE|NOME DO PARTICIPANTE|TIPO PARTICIPAÇÃO|DATA INÍCIO|UF",
		"NOME CONGLOMERADO|CLASSE|CNPJ|NOME INSTITUIÇÃO PARTICIPANTE|TIPO PARTICIPAÇÃO|DATA INÍCIO|ESTADO",
	} {
		cols, err := MapHeader(LayoutConglomerados, strings.Split(h, "|"))
		require.NoError(t, err, h)
		got := []string{}
		for _, c := range cols {
			got = append(got, c.Name)
		}
		assert.Equal(t, []string{ColConglomerado, ColClasse, ColCNPJ, ColParticipante, ColTipoParticipacao, ColDataInicio, ColUF}, got, h)
	}
}

func TestMapHeader_Errors(t *testing.T) {
	_, err := MapHeader(LayoutSedes, []string{"CNPJ", "SEGMENTO"})
	assert.ErrorContains(t, err, "nome")
	_, err = MapHeader(LayoutSedes, []string{"CNPJ", "NOME", "FONE", "TELEFONE"})
	assert.ErrorContains(t, err, "twice")
	_, err = MapHeader(LayoutConglomerados, []string{"NOME CONGLOMERADO", "CNPJ"})
	assert.ErrorContains(t, err, "participante")
}
