package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/domain"
)

func (e *env) viewSQL(t *testing.T) string {
	t.Helper()
	var s string
	require.NoError(t, e.db.Read.QueryRow(`SELECT sql FROM sqlite_master WHERE type='view' AND name='rss_publicacoes'`).Scan(&s))
	return s
}

func TestPublicacoesViewExistsEmptyAfterMigrate(t *testing.T) { // A24
	e := newEnv(t)
	var n int
	require.NoError(t, e.db.Read.QueryRow(`SELECT COUNT(*) FROM rss_publicacoes`).Scan(&n))
	assert.Equal(t, 0, n)
}

func TestPublicacoesViewUnionsCurrentPublicationRows(t *testing.T) { // A24
	e := newEnv(t)
	_, err := e.st.SeedIfEmpty(e.ctx, domain.SeedFeeds(), now)
	require.NoError(t, err)
	not := e.feed(t, "noticias")
	atos := e.feed(t, "atosecomunicados")
	e.feed(t, "cambio") // snapshot: never in the view

	run := e.run(t, "noticias")
	_, err = e.st.ApplyBatch(e.ctx, not, domain.SourceRSS, run, false, now, []domain.Candidate{cand("1", "Fórum Pix", "<p>a</p>")})
	require.NoError(t, err)
	_, err = e.st.ApplyBatch(e.ctx, not, domain.SourceRSS, run, false, now, []domain.Candidate{cand("1", "Fórum Pix 2", "<p>b</p>")})
	require.NoError(t, err) // new version: the old one is deprecated
	_, err = e.st.ApplyBatch(e.ctx, atos, domain.SourceRSS, run, false, now, []domain.Candidate{cand("2", "Comunicado", "<p>c</p>")})
	require.NoError(t, err)

	require.NoError(t, e.st.RebuildPublicacoesView(e.ctx))
	first := e.viewSQL(t)
	assert.Contains(t, first, `"rss_noticias"`)
	assert.NotContains(t, first, "rss_atosecomunicados")
	assert.NotContains(t, first, "rss_cambio")

	rows, err := e.db.Read.Query(`SELECT feed, item_key, title, link, published_at, raw_format FROM rss_publicacoes`)
	require.NoError(t, err)
	defer rows.Close()
	var got [][6]string
	for rows.Next() {
		var r [6]string
		require.NoError(t, rows.Scan(&r[0], &r[1], &r[2], &r[3], &r[4], &r[5]))
		got = append(got, r)
	}
	require.Len(t, got, 1)
	assert.Equal(t, "noticias", got[0][0])
	assert.Equal(t, "1", got[0][1])
	assert.Equal(t, "Fórum Pix 2", got[0][2])
	assert.Equal(t, "atom_entry_xml", got[0][5])

	// Unchanged set of tables: the view is left as it is.
	require.NoError(t, e.st.RebuildPublicacoesView(e.ctx))
	assert.Equal(t, first, e.viewSQL(t))

	// A new publication table joins the view on the next rebuild.
	e.feed(t, "notasimprensa")
	require.NoError(t, e.st.RebuildPublicacoesView(e.ctx))
	assert.Contains(t, e.viewSQL(t), `"rss_notasimprensa"`)
}
