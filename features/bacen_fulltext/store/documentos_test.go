package store_test

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_fulltext/domain"
	"bacen/features/bacen_fulltext/port/output"
)

func (e *env) viewSQL() string {
	e.t.Helper()
	var s string
	require.NoError(e.t, e.db.Read.QueryRowContext(e.ctx, `SELECT sql FROM sqlite_master WHERE type='view' AND name='ft_documentos'`).Scan(&s))
	return s
}

func TestDocumentosView_CurrentDocumentsOfEverySource(t *testing.T) { // A24
	e := newEnv(t)
	e.feedRow("rss_atosecomunicados", "136740", "h", "", now, true) // atom row: has a link
	e.lock()
	e.saveDoc(e.atos, "136740", "h", "<p>primeira versão do comunicado, longa o bastante</p>", 0, true)
	e.saveDoc(e.atos, "136740", "h", "<p>segunda versão do comunicado, longa o bastante</p>", 0, true)
	e.saveDoc(e.norm, "39798", "h", "", 0, false)
	pdf, err := os.ReadFile("../adapter/output/testdata/pdf/C_Circ_2038_v2_L.pdf")
	require.NoError(t, err)
	_, err = e.st.SaveFile(e.ctx, e.norm, ref(e.norm, "39798", "h"), domain.EndpointNormativo, output.FileVersion{
		File: domain.PDFFile{Name: "C_Circ_2038_v2_L.pdf", Version: 2, Variant: "L"},
		URL:  "https://normativos.bcb.gov.br/x.pdf", Bytes: pdf, Hash: sha(pdf), RunID: e.run, Now: now})
	require.NoError(t, err)

	sources := []domain.Source{e.atos, e.norm}
	require.NoError(t, e.st.RebuildDocumentosView(e.ctx, sources))
	first := e.viewSQL()

	type doc struct {
		Feed, ID, Tipo, Texto string
		Link, PDFURL          sql.NullString
		HasPDF                int
	}
	rows, err := e.db.Read.QueryContext(e.ctx, `SELECT feed, id, tipo, COALESCE(texto,''), link, has_pdf, pdf_url FROM ft_documentos ORDER BY feed`)
	require.NoError(t, err)
	defer rows.Close()
	var got []doc
	for rows.Next() {
		var d doc
		require.NoError(t, rows.Scan(&d.Feed, &d.ID, &d.Tipo, &d.Texto, &d.Link, &d.HasPDF, &d.PDFURL))
		got = append(got, d)
	}
	require.Len(t, got, 2)
	assert.Equal(t, "atosecomunicados", got[0].Feed)
	assert.Equal(t, "136740", got[0].ID)
	assert.Contains(t, got[0].Texto, "segunda versão", "only the current version")
	assert.Contains(t, got[0].Link.String, "exibenormativo?tipo=Comunicado&numero=136740")
	assert.Equal(t, 0, got[0].HasPDF)
	assert.Equal(t, "normativos", got[1].Feed)
	assert.False(t, got[1].Link.Valid, "no bacen_rss row: no link")
	assert.Equal(t, 1, got[1].HasPDF)
	assert.True(t, got[1].PDFURL.Valid, "the stored file's BCB address")
	assert.False(t, got[0].PDFURL.Valid)

	// Same sources: the view is left as it is; no source: an empty view.
	require.NoError(t, e.st.RebuildDocumentosView(e.ctx, sources))
	assert.Equal(t, first, e.viewSQL())
	require.NoError(t, e.st.RebuildDocumentosView(e.ctx, nil))
	assert.Equal(t, 0, e.count(`SELECT COUNT(*) FROM ft_documentos`))
}
