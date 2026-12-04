package domain

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testdata = "../adapter/output/testdata"

func fixture(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testdata, rel))
	require.NoError(t, err)
	return b
}

func TestEndpointFor(t *testing.T) { // S07
	for tipo, want := range map[string]Endpoint{
		"Comunicado":        EndpointOutrasNormas,
		"Ato do Presidente": EndpointOutrasNormas,
		"Decisão Conjunta":  EndpointOutrasNormas,
		"Resolução BCB":     EndpointNormativo,
		"Carta Circular":    EndpointNormativo,
	} {
		ep, known := EndpointFor(tipo)
		assert.True(t, known, tipo)
		assert.Equal(t, want, ep, tipo)
	}
	ep, known := EndpointFor("Resolução Nova") // S10
	assert.False(t, known)
	assert.Equal(t, EndpointNormativo, ep)
	assert.Equal(t, EndpointOutrasNormas, ep.Other())
	assert.Equal(t, EndpointNormativo, EndpointOutrasNormas.Other())
	assert.Len(t, KnownTypes(), 17)
}

// Every fixture document was captured from the endpoint the map names.
func TestEndpointFor_MatchesFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(testdata, "content", "*.json"))
	require.NoError(t, err)
	for _, f := range files {
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		c, err := DecodeContent(b)
		require.NoError(t, err, f)
		if c == nil {
			continue
		}
		_, known := EndpointFor(c.Tipo)
		assert.True(t, known, "%s: type %q not mapped", f, c.Tipo)
	}
}

func TestNumeroFromOWS(t *testing.T) { // S08
	for in, want := range map[string]string{
		"46335.0000000000": "46335", "609.000000000000": "609", "20": "20", " 000604 ": "604", "0.0": "0",
	} {
		got, err := NumeroFromOWS(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	for _, bad := range []string{"", "46335.5", "12a", "-3", "1e3"} {
		_, err := NumeroFromOWS(bad)
		assert.Error(t, err, bad)
	}
}

func TestFromAtomLink(t *testing.T) { // S09
	tipo, num, err := FromAtomLink("https://www.bcb.gov.br//estabilidadefinanceira/exibenormativo?tipo=Resolu%C3%A7%C3%A3o%20BCB&numero=613")
	require.NoError(t, err)
	assert.Equal(t, "Resolução BCB", tipo)
	assert.Equal(t, "613", num)

	tipo, num, err = FromAtomLink("https://www.bcb.gov.br//estabilidadefinanceira/exibenormativo?tipo=Comunicado&numero=46.442")
	require.NoError(t, err)
	assert.Equal(t, "Comunicado", tipo)
	assert.Equal(t, "46442", num)

	for _, bad := range []string{"", "https://www.bcb.gov.br/x", "https://x/?tipo=Comunicado", "https://x/?numero=1", "https://x/?tipo=A&numero=abc"} {
		_, _, err := FromAtomLink(bad)
		assert.Error(t, err, bad)
	}
}

func TestRefFromFeedRow(t *testing.T) {
	pub := time.Date(2026, 11, 23, 13, 7, 1, 0, time.UTC)
	ref, err := RefFromFeedRow("atosecomunicados", FeedRow{
		ItemKey: "136740", ContentHash: "h1", RawFormat: RawFormatJSON, PublishedAt: pub,
		Raw: `{"TipodoNormativoOWSCHCS":"Comunicado","NumeroOWSNMBR":"46335.0000000000","ResponsavelOWSText":"deorf"}`,
	})
	require.NoError(t, err)
	assert.Equal(t, DocRef{FeedSlug: "atosecomunicados", ItemKey: "136740", SourceHash: "h1",
		Tipo: "Comunicado", Numero: "46335", Dept: "DEORF", PublishedAt: pub}, ref)

	ref, err = RefFromFeedRow("normativos", FeedRow{ // Atom row (S09)
		ItemKey: "53066", RawFormat: RawFormatAtom, Raw: "<entry/>",
		Link: "https://www.bcb.gov.br//estabilidadefinanceira/exibenormativo?tipo=Resolu%C3%A7%C3%A3o%20BCB&numero=613",
	})
	require.NoError(t, err)
	assert.Equal(t, "Resolução BCB", ref.Tipo)
	assert.Equal(t, "613", ref.Numero)
	assert.Empty(t, ref.Dept)

	_, err = RefFromFeedRow("normativos", FeedRow{ItemKey: "1", RawFormat: RawFormatJSON, Raw: `{}`})
	assert.ErrorIs(t, err, ErrNoReference)
	_, err = RefFromFeedRow("normativos", FeedRow{ItemKey: "1", RawFormat: RawFormatJSON, Raw: `not json`})
	assert.Error(t, err)
}

func TestStatusRetryable(t *testing.T) {
	assert.True(t, StatusNotFound.Retryable())
	assert.True(t, StatusError.Retryable())
	assert.True(t, StatusIDMismatch.Retryable())
	assert.False(t, StatusDone.Retryable())
	assert.False(t, StatusPDFOnly.Retryable())
}
