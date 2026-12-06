package output_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Smoke test for the captured fixtures (plan task A1): every document type of
// spec F2 is covered, every file decodes, the PDF is a PDF, the change-feed
// pages carry ordered listItemIds, and nothing looks like a CPF (the
// repository is public).

type conteudo struct {
	Conteudo []struct {
		ID    int    `json:"Id"`
		Tipo  string `json:"Tipo"`
		Texto string `json:"Texto"`
	} `json:"conteudo"`
}

// Types from spec F2, both endpoints.
var specTypes = []string{
	"Comunicado", "Comunicado Conjunto", "Ato do Presidente", "Ato de Diretor",
	"Ato Normativo Conjunto", "Decisão Conjunta",
	"Resolução", "Resolução CMN", "Resolução BCB", "Resolução Conjunta",
	"Resolução Coremec", "Resolução Coseg", "Circular", "Carta Circular",
	"Instrução Normativa BCB", "Instrução Normativa Conjunta", "Portaria Conjunta",
}

func TestFixtures_ContentCoversEveryType(t *testing.T) {
	files, err := filepath.Glob("testdata/content/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	seen := map[string]bool{}
	empty := 0
	for _, f := range files {
		var c conteudo
		require.NoError(t, json.Unmarshal(read(t, f), &c), f)
		if len(c.Conteudo) == 0 {
			empty++
			continue
		}
		require.Len(t, c.Conteudo, 1, f)
		assert.NotZero(t, c.Conteudo[0].ID, f)
		seen[c.Conteudo[0].Tipo] = true
	}
	for _, tipo := range specTypes {
		assert.True(t, seen[tipo], "no fixture for type %q", tipo)
	}
	assert.Equal(t, 1, empty, "exactly one empty-conteudo fixture")
}

func TestFixtures_PDF(t *testing.T) {
	b := read(t, "testdata/pdf/C_Circ_2038_v2_L.pdf")
	assert.True(t, bytes.HasPrefix(b, []byte("%PDF-")))
}

func TestFixtures_ChangeFeedPages(t *testing.T) {
	for _, src := range []string{"atosecomunicados", "normativos"} {
		seen := map[string]bool{}
		for _, start := range []string{"0", "50"} {
			var page struct {
				TotalRows int
				Rows      []struct {
					ListItemID string `json:"listItemId"`
				}
			}
			require.NoError(t, json.Unmarshal(read(t, "testdata/changefeed/"+src+"_start"+start+".json"), &page))
			require.Len(t, page.Rows, 50, src)
			for _, r := range page.Rows {
				require.NotEmpty(t, r.ListItemID)
				assert.False(t, seen[r.ListItemID], "%s: %s repeated across pages", src, r.ListItemID)
				seen[r.ListItemID] = true
			}
		}
	}
}

func TestFixtures_NoPersonalIdentifiers(t *testing.T) {
	cpf := regexp.MustCompile(`[0-9*]{3}\.[0-9*]{3}\.[0-9*]{3}-[0-9]{2}`)
	err := filepath.WalkDir("testdata", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".json" {
			return err
		}
		assert.Empty(t, cpf.FindAll(read(t, p), -1), p)
		return nil
	})
	require.NoError(t, err)
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return b
}
