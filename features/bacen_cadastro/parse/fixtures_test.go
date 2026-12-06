package parse

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	xlsreader "github.com/sergrom/xls-reader"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The repository is public: fixture e-mails must have their local part masked
// (scripts/sanitize_cadastro_fixtures). A local part made only of x is masked.
var localPart = regexp.MustCompile(`([A-Za-z0-9._%+\-]+)@[A-Za-z0-9]`)

func assertMasked(t *testing.T, where, text string) {
	t.Helper()
	for _, m := range localPart.FindAllStringSubmatch(text, -1) {
		assert.Empty(t, strings.Trim(m[1], "xX"), "%s: unmasked e-mail local part %q", where, m[1])
	}
}

// sheetTexts returns every cell (xls) or XML part (xlsx) of the single spreadsheet in a ZIP.
func sheetTexts(t *testing.T, path string) []string {
	t.Helper()
	zb, err := os.ReadFile(path)
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(zb), int64(len(zb)))
	require.NoError(t, err)
	var texts []string
	sheets := 0
	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		if !strings.HasSuffix(name, ".xls") && !strings.HasSuffix(name, ".xlsx") {
			continue
		}
		sheets++
		rc, err := f.Open()
		require.NoError(t, err)
		b, err := io.ReadAll(rc)
		rc.Close()
		require.NoError(t, err)
		if strings.HasSuffix(name, ".xls") {
			wb, err := xlsreader.Parse(bytes.NewReader(b))
			require.NoError(t, err, path)
			for _, s := range wb.Sheets {
				for _, r := range s.Rows() {
					texts = append(texts, r...)
				}
			}
			continue
		}
		xr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		require.NoError(t, err, path)
		for _, x := range xr.File {
			rc, err := x.Open()
			require.NoError(t, err)
			xb, _ := io.ReadAll(rc)
			rc.Close()
			texts = append(texts, string(xb))
		}
	}
	require.Equal(t, 1, sheets, "%s: exactly one spreadsheet", path)
	return texts
}

func TestFixtures_SpreadsheetsReadableAndMasked(t *testing.T) {
	zips, _ := filepath.Glob("testdata/*.zip")
	require.Len(t, zips, 10)
	for _, z := range zips {
		texts := sheetTexts(t, z)
		assert.NotEmpty(t, texts, z)
		joined := strings.Join(texts, "\n")
		if !strings.Contains(z, "CONGLOMERADO") { // conglomerados files have no e-mail column
			assert.Contains(t, joined, "@", "%s: sedes fixture still carries (masked) e-mails", z)
		}
		assertMasked(t, z, joined)
	}
}

func TestFixtures_JSONValidAndWithoutEmails(t *testing.T) {
	files, _ := filepath.Glob("../adapter/output/testdata/*.json")
	require.Len(t, files, 10)
	for _, f := range files {
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		assert.True(t, json.Valid(b), f)
		assert.Empty(t, localPart.FindAllString(string(b), -1), "%s: no e-mails expected", f)
	}
}
