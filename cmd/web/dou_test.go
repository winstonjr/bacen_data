package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rssdomain "bacen/features/bacen_rss/domain"
)

const douData = "../../features/bacen_dou/testdata"

// dou serves the DOU search portal: every search finds 04/12/2026 p.150,
// whose PDF is the real fixture; any other page is missing.
func (f *bcbFake) dou(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	switch {
	case p == "/imprensa/core/start.action":
		b, err := os.ReadFile(filepath.Join(douData, "portal_start.html"))
		require.NoError(f.t, err)
		http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "e2e"})
		_, _ = w.Write(b)
	case strings.HasPrefix(p, "/imprensa/core/consulta.action"):
		_, _ = fmt.Fprint(w, `<html><body><h4>Resultado da Pesquisa</h4><ul class="pagination">1 itens encontrados, exibindo 1 a 10.</ul>
<a class="titulo_jornal"target='_blank' href='../jsp/visualiza/index.jsp?jornal=530&amp;pagina=150&amp;data=04/12/2026'> Diário Oficial da União - Seção 3 Edição nr 228 de 04/12/2026 - Pág. 150 </a></body></html>`)
	case p == "/imprensa/servlet/INPDFViewer":
		if r.URL.Query().Get("pagina") != "150" {
			http.NotFound(w, r)
			return true
		}
		b, err := os.ReadFile(filepath.Join(douData, "dou3_20261204_p150.pdf"))
		require.NoError(f.t, err)
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write(b)
	default:
		return false
	}
	return true
}

// TestEndToEndDOU: D1, D2, D3, D15, D16 through the real app, PDFium included.
func TestEndToEndDOU(t *testing.T) {
	a, _, ctx := setup(t)
	fast := rssdomain.DefaultSettings()
	fast.RateLimitPerSec = 1000
	a.client.Configure(fast)
	require.NoError(t, a.dou.Bootstrap(ctx))
	_, err := a.db.Write.Exec(`UPDATE dou_settings SET value = '2026-12' WHERE key = 'from_month'`)
	require.NoError(t, err)

	a.douSched.Tick(ctx)
	r := a.db.Read
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM dou_pages WHERE relevant = 1`))
	assert.Equal(t, 3, count(t, r, `SELECT COUNT(*) FROM dou_decisoes_current`))
	assert.Equal(t, "capital|1040000000.0|2254266048.0|228", str(t, r,
		`SELECT tipo||'|'||capital_de||'|'||capital_para||'|'||edicao FROM dou_eventos WHERE cnpj_raiz = '92874270'`))
	assert.Equal(t, 0, count(t, r, `SELECT COUNT(*) FROM dou_runs WHERE status NOT IN ('ok')`))
	assert.Positive(t, count(t, r, `SELECT COUNT(*) FROM dou_months WHERE status = 'done'`))

	page := get(t, a, "/bko/dou")
	for _, want := range []string{"DOU Seção 3", `href="/bko/dou"`, "Última publicação lida: 04/12/2026", "2026"} {
		assert.Contains(t, page, want)
	}
	lookup := get(t, a, "/bko/dou/lookup?cnpj=92.874.270")
	for _, want := range []string{"317296", "Banco Digimais S.A.", "R$ 1.040.000.000,00 → R$ 2.254.266.048,00"} {
		assert.Contains(t, lookup, want)
	}
}
