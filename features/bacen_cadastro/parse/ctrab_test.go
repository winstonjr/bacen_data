package parse

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_cadastro/domain"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	if strings.HasSuffix(name, ".gz") {
		r, err := gzip.NewReader(bytes.NewReader(b))
		require.NoError(t, err)
		b, err = io.ReadAll(r)
		require.NoError(t, err)
	}
	return b
}

func byCNPJ(p domain.CTrabPage) map[string]domain.CTrabRow {
	m := map[string]domain.CTrabRow{}
	for _, r := range p.Rows {
		m[r.CNPJ] = r
	}
	return m
}

func TestCTrab_Live_T1(t *testing.T) {
	p, err := CTrab(readFixture(t, "ctrab_live.html"), domain.OriginLive)
	require.NoError(t, err)
	assert.Equal(t, domain.CTrabLayoutV2, p.Layout)
	assert.Equal(t, "2026-12-01", p.PageUpdated)
	require.Len(t, p.Rows, 10)
	m := byCNPJ(p)
	r := m["54647259000158"]
	assert.Equal(t, "54647259", r.CNPJRaiz)
	assert.Equal(t, "321 Sociedade de Credito Direto S/A", r.Nome)
	assert.Equal(t, "2025-03-20", r.DataHabilitacao)
	assert.Equal(t, "www.321bank.com.br", r.Site)
	assert.Contains(t, r.Canal, "0800-321-0321")
	assert.Empty(t, r.Flags)

	xp := m["33264668000286"] // branch CNPJ
	assert.Equal(t, "33264668", xp.CNPJRaiz)
	besa := m["15124464001159"]
	assert.Empty(t, besa.Canal)
	assert.Empty(t, besa.Site)
	assert.Equal(t, "2025-06-24", m["88325113000108"].DataHabilitacao)
	for _, r := range p.Rows {
		assert.Len(t, r.CNPJ, 14)
		assert.NotContains(t, r.Canal, "  ")
	}
}

func TestCTrab_WaybackV2Gzip(t *testing.T) {
	p, err := CTrab(readFixture(t, "ctrab_wb_v2.html.gz"), domain.OriginWayback)
	require.NoError(t, err)
	assert.Equal(t, domain.CTrabLayoutV2, p.Layout)
	assert.Equal(t, "2026-11-12", p.PageUpdated, "text wins over the swapped <time datetime>")
	assert.Len(t, p.Rows, 8)
	m := byCNPJ(p)
	assert.Equal(t, "2025-03-27", m["88325113000108"].DataHabilitacao, "Minuano before the date change")
	_, pine := m["62144175000120"]
	assert.False(t, pine, "Pine was added after this capture")
}

func TestCTrab_WaybackV1_T12(t *testing.T) {
	b := readFixture(t, "ctrab_wb_v1.html")
	p, err := CTrab(b, domain.OriginWayback)
	require.NoError(t, err)
	assert.Equal(t, domain.CTrabLayoutV1, p.Layout)
	require.Len(t, p.Rows, 8)
	assert.Equal(t, "321 SOCIEDADE DE CRÉDITO DIRETO S.A.", p.Rows[0].Nome)
	for _, r := range p.Rows {
		assert.Empty(t, r.CNPJ)
		assert.Empty(t, r.CNPJRaiz)
	}

	// T14: the old layout is never accepted from the live page.
	_, err = CTrab(b, domain.OriginLive)
	assert.ErrorContains(t, err, "unexpected header")
}

func TestCTrab_ChangedHeader_T2(t *testing.T) {
	b := strings.Replace(string(readFixture(t, "ctrab_live.html")), "Data da habilitação", "Data de habilitação", 1)
	_, err := CTrab([]byte(b), domain.OriginLive)
	assert.ErrorContains(t, err, "unexpected header")
	_, err = CTrab([]byte("<html><body><p>manutenção</p></body></html>"), domain.OriginLive)
	assert.ErrorContains(t, err, "no table")
}

func TestCTrab_BadCells_T3(t *testing.T) {
	b := string(readFixture(t, "ctrab_live.html"))
	b = strings.Replace(b, "54.647.259/0001-58", "54.647.259/0001-59", 1)
	b = strings.Replace(b, "25/04/2025", "31/02/2025", 1) // AL5
	p, err := CTrab([]byte(b), domain.OriginLive)
	require.NoError(t, err)
	m := byCNPJ(p)
	bad := m["54647259000159"]
	assert.Equal(t, []string{domain.FlagCNPJInvalid}, bad.Flags)
	assert.Empty(t, bad.CNPJRaiz)
	al5 := m["27214112000100"]
	assert.Equal(t, []string{domain.FlagDateInvalid}, al5.Flags)
	assert.Empty(t, al5.DataHabilitacao)
	assert.Equal(t, "31/02/2025", al5.DataRaw)

	dup := strings.Replace(string(readFixture(t, "ctrab_live.html")), "27.214.112/0001-00", "54.647.259/0001-58", 1)
	_, err = CTrab([]byte(dup), domain.OriginLive)
	assert.ErrorContains(t, err, "duplicate CNPJ")
}

func TestPageUpdated(t *testing.T) {
	assert.Equal(t, "2026-03-05", pageUpdated("Última atualização: 5 de março de 2026"))
	assert.Equal(t, "2026-03-05", pageUpdated("Última atualização 5 de Marco de 2026"))
	assert.Equal(t, "", pageUpdated("Última atualização: 5 de brumário de 2026"))
	assert.Equal(t, "", pageUpdated("nada"))
}

// TestCTrabFullPages parses full captured pages (not in the repo):
// BACEN_CT_PAGES=<dir> with page.html, wb_20250425201308.html and wb_20261125041728.html.
func TestCTrabFullPages(t *testing.T) {
	dir := os.Getenv("BACEN_CT_PAGES")
	if dir == "" {
		t.Skip("BACEN_CT_PAGES not set")
	}
	for name, want := range map[string]struct {
		origin, layout string
		rows           int
	}{
		"page.html":              {domain.OriginLive, domain.CTrabLayoutV2, 163},
		"wb_20250425201308.html": {domain.OriginWayback, domain.CTrabLayoutV1, 66},
		"wb_20261125041728.html": {domain.OriginWayback, domain.CTrabLayoutV2, 156},
	} {
		b, err := os.ReadFile(dir + "/" + name)
		require.NoError(t, err)
		if bytes.HasPrefix(b, []byte{0x1f, 0x8b}) {
			r, err := gzip.NewReader(bytes.NewReader(b))
			require.NoError(t, err)
			b, _ = io.ReadAll(r)
		}
		p, err := CTrab(b, want.origin)
		require.NoError(t, err, name)
		assert.Equal(t, want.layout, p.Layout, name)
		assert.Len(t, p.Rows, want.rows, name)
		flagged := 0
		for _, r := range p.Rows {
			if len(r.Flags) > 0 {
				flagged++
			}
		}
		t.Logf("%s: %d rows, page_updated=%q, flagged=%d", name, len(p.Rows), p.PageUpdated, flagged)
	}
}
