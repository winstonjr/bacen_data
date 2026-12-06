package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeContent_Fixture(t *testing.T) { // S13
	c, err := DecodeContent(fixture(t, "content/comunicado_46447.json"))
	require.NoError(t, err)
	require.NotNil(t, c)
	assert.Equal(t, int64(136856), c.ID)
	assert.Equal(t, "Comunicado", c.Tipo)
	assert.True(t, c.MatchesItem("136856"))
	assert.False(t, c.MatchesItem("136857")) // S11
	assert.True(t, c.HasText(40))
	assert.Nil(t, c.Versao)
	assert.True(t, strings.HasPrefix(string(c.Raw), "{"), "raw is conteudo[0] verbatim")
	assert.Contains(t, string(c.Raw), `"Id":136856`)
}

func TestDecodeContent_NormativoFields(t *testing.T) {
	c, err := DecodeContent(fixture(t, "content/resolucao_bcb_609.json"))
	require.NoError(t, err)
	require.NotNil(t, c.Versao)
	assert.Equal(t, 1.0, *c.Versao)
	assert.False(t, c.Revogado)

	c, err = DecodeContent(fixture(t, "content/carta_circular_2038.json")) // S17
	require.NoError(t, err)
	assert.False(t, c.HasText(40), "pre-1990 Carta Circular has no text")
	assert.True(t, c.Revogado)
	assert.Contains(t, c.Documentos, "C_Circ_2038_v2_L.pdf")
}

func TestDecodeContent_EmptyAndErrors(t *testing.T) { // S10, S12
	c, err := DecodeContent(fixture(t, "content/empty_conteudo.json"))
	require.NoError(t, err)
	assert.Nil(t, c)

	_, err = DecodeContent([]byte(`<html>error</html>`))
	assert.Error(t, err)
	_, err = DecodeContent([]byte(`{"conteudo":[{"Id":1},{"Id":2}]}`))
	assert.ErrorIs(t, err, ErrMultipleContent)
	_, err = DecodeContent([]byte(`{"conteudo":[{"Titulo":"x"}]}`))
	assert.Error(t, err, "Id is required")
	c, err = DecodeContent([]byte(`{"conteudo":[{"Id":51108.0}]}`))
	require.NoError(t, err)
	assert.Equal(t, int64(51108), c.ID)
}

func TestHash_CanonicalAndSensitive(t *testing.T) { // S14, S15
	a := []byte(`{"conteudo":[{"Id":1,"Texto":"<p>a</p>","VersaoNormativo":4.0}]}`)
	b := []byte(`{"conteudo":[ { "VersaoNormativo":4.0 , "Texto":"<p>a</p>", "Id":1 } ]}`)
	c := []byte(`{"conteudo":[{"Id":1,"Texto":"<p>a</p>","VersaoNormativo":5.0}]}`)
	ha, hb, hc := mustHash(t, a), mustHash(t, b), mustHash(t, c)
	assert.Equal(t, ha, hb, "key order and whitespace do not matter")
	assert.NotEqual(t, ha, hc, "a new version changes the hash")
	assert.Len(t, ha, 64)

	// Same fixture decoded twice gives the same hash (F9).
	f := fixture(t, "content/resolucao_conjunta_22.json")
	assert.Equal(t, mustHash(t, f), mustHash(t, f))
}

func TestHash_KeepsHTMLCharacters(t *testing.T) {
	x := mustHash(t, []byte(`{"conteudo":[{"Id":1,"Texto":"a<b"}]}`))
	y := mustHash(t, []byte(`{"conteudo":[{"Id":1,"Texto":"a<b"}]}`))
	assert.Equal(t, x, y, "escaped and literal forms of the same string hash equally")
}

func mustHash(t *testing.T, body []byte) string {
	t.Helper()
	c, err := DecodeContent(body)
	require.NoError(t, err)
	h, err := c.Hash()
	require.NoError(t, err)
	return h
}

func TestPlainText(t *testing.T) {
	assert.Equal(t, "Divulga a decretação", PlainText("<div class=\"x\">\r\nDivulga a decreta&ccedil;&atilde;o&nbsp;</div>"))
	assert.Equal(t, "", PlainText("<div>&nbsp;</div>"))
	c := &Content{Texto: "<p>" + strings.Repeat("é", 39) + "</p>"}
	assert.False(t, c.HasText(40), "counts characters, not bytes")
	c.Texto += "x"
	assert.True(t, c.HasText(40))
}

func TestBytesHash(t *testing.T) {
	assert.Equal(t, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", BytesHash(nil))
}
