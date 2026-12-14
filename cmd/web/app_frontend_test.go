package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	rssdomain "bacen/features/bacen_rss/domain"
)

// TestEndToEndApp runs the raw features on their fixtures, then the bacen_app
// indexer, and reads the /app pages and the custom feed back office through
// the real mux (bacen_app G1).
func TestEndToEndApp(t *testing.T) {
	a, fake, ctx := setup(t)
	fast := rssdomain.DefaultSettings()
	fast.RateLimitPerSec = 1000
	a.client.Configure(fast)

	// bacen_rss + bacen_fulltext: Resolução BCB 613 and Comunicado 46.447.
	settleRSS(t, a, ctx)
	addFeedRow(t, a, "rss_atosecomunicados", "136856", "Comunicado", "46447", "DEPIN", time.Date(2026, 12, 4, 21, 30, 0, 0, time.UTC))
	normKeys, atosKeys := keysOf(t, a, "rss_normativos"), keysOf(t, a, "rss_atosecomunicados")
	lists := map[string][]string{"normativos": normKeys, "atosecomunicados": atosKeys}
	fake.changeList.Store(&lists)
	for i := 0; i < 5; i++ {
		a.ftSched.Tick(ctx)
	}
	// bacen_cadastro: Unicad 2026-10, IF.data, BaaS.
	require.NoError(t, a.cad.Bootstrap(ctx))
	_, err := a.db.Write.Exec(`UPDATE cad_settings SET value = '202603' WHERE key = 'ifdata_from'`)
	require.NoError(t, err)
	a.cadSched.Tick(ctx)
	// bacen_dou: 04/12/2026 p.150.
	require.NoError(t, a.dou.Bootstrap(ctx))
	_, err = a.db.Write.Exec(`UPDATE dou_settings SET value = '2026-12' WHERE key = 'from_month'`)
	require.NoError(t, err)
	a.douSched.Tick(ctx)

	// bacen_refined classifies; bacen_app reads ref_eventos.
	a.refSched.Tick(ctx)
	// bacen_app: the first run builds both indexes (A19).
	a.appSched.Tick(ctx)
	r := a.db.Read
	assert.Positive(t, count(t, r, `SELECT COUNT(*) FROM app_docs WHERE feed = 'normativos'`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM app_index_state WHERE version = 1`))

	// A1, A23: shell, menu and phone-width CSS.
	home := get(t, a, "/app")
	for _, want := range []string{`name="viewport"`, `/static/css/app.css`, `action="/app/busca"`, `href="/app/feed"`,
		`href="/app/instituicoes"`, `href="/app/normas"`, "Decisões do BCB", "Mudanças no cadastro"} {
		assert.Contains(t, home, want)
	}
	css := get(t, a, "/static/css/app.css")
	assert.Contains(t, css, "@media (max-width: 760px)")

	// A21: Normas and the reader.
	normas := get(t, a, "/app/normas?tipo="+url.QueryEscape("Resolução BCB")+"&vigentes=1")
	assert.Contains(t, normas, "Resolução BCB nº 613")
	reader := get(t, a, "/app/documentos/normativos/53066")
	assert.Contains(t, reader, "Resolução BCB nº 613")
	assert.Contains(t, reader, "Página no BCB")

	// A4: search by type and number.
	search := get(t, a, "/app/busca?q="+url.QueryEscape("Resolução BCB 613"))
	assert.Contains(t, search, "Resolução BCB nº 613")

	// A2: a CNPJ opens the institution.
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/busca?q=65.815.966%2F0001-56", nil))
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/app/instituicoes/65815966", rec.Header().Get("Location"))
	inst := get(t, a, "/app/instituicoes/65815966")
	assert.Contains(t, inst, "TMB Sociedade de Crédito Direto S.A.")
	assert.Contains(t, inst, "65.815.966")

	// A18: unknown institution.
	rec = httptest.NewRecorder()
	a.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/instituicoes/99999999", nil))
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Contains(t, rec.Body.String(), `href="/app/instituicoes"`)

	// A25: BCB decisions in the feed.
	dou := get(t, a, "/app/feed?tipo=dou&decisao=capital")
	assert.Contains(t, dou, "Aumento de capital")
	assert.Contains(t, dou, "R$ 1.040.000.000,00")
	assert.Contains(t, dou, "pesquisa.in.gov.br")
	// A37, A41: change and percentage, highlighted above 100%.
	assert.Contains(t, dou, `<span class="capital-change destaque">+R$ 1.214.266.048,00 (+116,76%)</span>`)

	// A31: event filter (the DOU fixture decision is a capital increase).
	ev := get(t, a, "/app/feed?evento=aumento_capital")
	assert.Contains(t, ev, "Todos os eventos")
	assert.Contains(t, ev, "R$ 1.040.000.000,00")
	assert.NotContains(t, get(t, a, "/app/feed?evento=intervencao"), "R$ 1.040.000.000,00")

	// A16: institutions list.
	list := get(t, a, "/app/instituicoes")
	assert.Contains(t, list, "em funcionamento")

	// A13, A14, A12: back office.
	form := url.Values{"name": {"Parceiros"}, "slug": {"parceiros"}, "inst": {"65815966"}, "inc_mencoes": {"1"},
		"inc_dou": {"1"}, "acao": {"publicar"}}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/bko/feeds-personalizados/salvar", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	a.mux.ServeHTTP(rec, req)
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	assert.Contains(t, get(t, a, "/app"), `href="/app/feed/parceiros"`)
	assert.Contains(t, get(t, a, "/app/feed/parceiros"), "Parceiros")

	bad := url.Values{"name": {"X"}, "slug": {"Todos!"}, "acao": {"rascunho"}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/bko/feeds-personalizados/salvar", strings.NewReader(bad.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	a.mux.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), `data-error="slug"`)
	assert.Contains(t, rec.Body.String(), `data-error="include"`)
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM app_custom_feeds`))

	rec = httptest.NewRecorder()
	a.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/feed/nao-existe", nil))
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Contains(t, get(t, a, "/bko/feeds-personalizados"), "/app/feed/parceiros")
}

// TestAppBoundaries (A24): bacen_app reads only the views of spec §3 and
// writes only app_* tables.
func TestAppBoundaries(t *testing.T) {
	allowedReads := map[string]bool{"ft_documentos": true, "rss_publicacoes": true, "cad_instituicao": true,
		"cad_nome_historico": true, "cad_credito_trabalhador_current": true, "cad_eventos": true, "cad_baas_current": true,
		"cad_unicad_conglomerados_current": true, "cad_unicad_sedes_current": true, "cad_ifdata_current": true,
		"dou_eventos": true, "ref_eventos": true, "sqlite_master": true}
	from := regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+([a-z_][a-z0-9_]*)`)
	write := regexp.MustCompile(`(?i)\b(?:INSERT\s+(?:OR\s+\w+\s+)?INTO|UPDATE|DELETE\s+FROM|CREATE\s+(?:VIRTUAL\s+|UNIQUE\s+)?(?:TABLE|INDEX|VIEW))\s+([a-z_][a-z0-9_]*)`)
	root := "../../features/bacen_app"
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || strings.HasSuffix(p, "_test.go") ||
			!(strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".sql")) || strings.Contains(p, "/view/") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := regexp.MustCompile(`(?m)//.*$`).ReplaceAllString(string(b), "")
		for _, m := range write.FindAllStringSubmatch(src, -1) {
			name := strings.ToLower(m[1])
			if name == "if" || name == "set" || name == "app_custom_feeds_current" {
				continue
			}
			assert.True(t, strings.HasPrefix(name, "app_"), "%s writes %s", p, name)
		}
		if !strings.Contains(p, "/store/") {
			return nil
		}
		for _, m := range from.FindAllStringSubmatch(src, -1) {
			name := strings.ToLower(m[1])
			if strings.HasPrefix(name, "app_") || allowedReads[name] || len(name) <= 2 || name == "last" || name == "c" {
				continue
			}
			assert.Fail(t, "bacen_app reads a table outside its contract", "%s reads %s", p, name)
		}
		return nil
	})
	require.NoError(t, err)
}
