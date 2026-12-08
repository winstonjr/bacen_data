package main

import (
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

// TestEndToEndRefined: the raw features on their fixtures, then the
// classifier, the contract view and /bko/refined (bacen_refined R14, R15).
func TestEndToEndRefined(t *testing.T) {
	a, fake, ctx := setup(t)
	fast := rssdomain.DefaultSettings()
	fast.RateLimitPerSec = 1000
	a.client.Configure(fast)
	settleRSS(t, a, ctx)
	addFeedRow(t, a, "rss_atosecomunicados", "136856", "Comunicado", "46447", "DEPIN", time.Date(2026, 12, 4, 21, 30, 0, 0, time.UTC))
	lists := map[string][]string{"normativos": keysOf(t, a, "rss_normativos"), "atosecomunicados": keysOf(t, a, "rss_atosecomunicados")}
	fake.changeList.Store(&lists)
	for i := 0; i < 5; i++ {
		a.ftSched.Tick(ctx)
	}
	require.NoError(t, a.cad.Bootstrap(ctx))
	a.cadSched.Tick(ctx)
	require.NoError(t, a.dou.Bootstrap(ctx))
	_, err := a.db.Write.Exec(`UPDATE dou_settings SET value = '2026-12' WHERE key = 'from_month'`)
	require.NoError(t, err)
	a.douSched.Tick(ctx)

	a.refSched.Tick(ctx)
	r := a.db.Read
	docs := count(t, r, `SELECT COUNT(*) FROM ft_documentos WHERE feed = 'atosecomunicados'`)
	require.Positive(t, docs)
	assert.Equal(t, docs, count(t, r, `SELECT COUNT(*) FROM ref_documents`))
	assert.Equal(t, 1, count(t, r, `SELECT COUNT(*) FROM ref_state WHERE rules_version >= 1`))
	assert.Positive(t, count(t, r, `SELECT COUNT(*) FROM ref_eventos WHERE fonte = 'dou' AND evento = 'aumento_capital' AND cnpj_raiz = '92874270'`))

	page := get(t, a, "/bko/refined")
	for _, want := range []string{"versão das regras", "fila de revisão", `href="/bko/refined"`, "Eventos (refinado)"} {
		assert.Contains(t, page, want)
	}
	key := str(t, r, `SELECT doc_key FROM ref_documents LIMIT 1`)
	assert.Contains(t, get(t, a, "/bko/refined?doc="+key), `id="doc"`)
}

// TestRefinedBoundaries (R16): reads only its source views, writes only ref_*.
func TestRefinedBoundaries(t *testing.T) {
	allowed := map[string]bool{"ft_documentos": true, "cad_instituicao": true, "cad_nome_historico": true,
		"dou_eventos": true, "sqlite_master": true}
	from := regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+([a-z_][a-z0-9_]*)`)
	write := regexp.MustCompile(`(?i)\b(?:INSERT\s+(?:OR\s+\w+\s+)?INTO|UPDATE|DELETE\s+FROM|CREATE\s+(?:UNIQUE\s+)?(?:TABLE|INDEX|VIEW))\s+([a-z_][a-z0-9_]*)`)
	err := filepath.Walk("../../features/bacen_refined", func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || strings.HasSuffix(p, "_test.go") || strings.Contains(p, "/view/") ||
			!(strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".sql")) {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := regexp.MustCompile(`(?m)(//|--).*$`).ReplaceAllString(string(b), "")
		for _, m := range write.FindAllStringSubmatch(src, -1) {
			if n := strings.ToLower(m[1]); n != "set" {
				assert.True(t, strings.HasPrefix(n, "ref_"), "%s writes %s", p, n)
			}
		}
		if strings.Contains(p, "/store/") {
			for _, m := range from.FindAllStringSubmatch(src, -1) {
				n := strings.ToLower(m[1])
				if !strings.HasPrefix(n, "ref_") && !allowed[n] && len(n) > 2 && n != "last" {
					assert.Fail(t, "reads outside the contract", "%s reads %s", p, n)
				}
			}
		}
		return nil
	})
	require.NoError(t, err)
}
