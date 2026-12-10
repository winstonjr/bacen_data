package main

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appservice "bacen/features/bacen_app/service"
	rssdomain "bacen/features/bacen_rss/domain"
)

type browser struct {
	t   *testing.T
	srv *httptest.Server
	c   *http.Client
}

func newBrowser(t *testing.T, a *app) *browser {
	srv := httptest.NewServer(a.mux)
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, srv: srv, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

func (b *browser) do(method, path string, form url.Values) (int, string, http.Header) {
	b.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, b.srv.URL+path, body)
	require.NoError(b.t, err)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := b.c.Do(req)
	require.NoError(b.t, err)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw), res.Header
}

var csrfRx = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// TestEndToEndAlertas: L1, L3, L4, L5, L6, L7, L8, L9, L16 through the real mux.
func TestEndToEndAlertas(t *testing.T) {
	appservice.BcryptCost = 4
	a, _, ctx := setup(t)
	fast := rssdomain.DefaultSettings()
	fast.RateLimitPerSec = 1000
	a.client.Configure(fast)
	require.NoError(t, a.cad.Bootstrap(ctx))
	_, err := a.db.Write.Exec(`UPDATE cad_settings SET value = '202603' WHERE key = 'ifdata_from'`)
	require.NoError(t, err)
	a.cadSched.Tick(ctx)
	a.appSched.Tick(ctx)

	b := newBrowser(t, a)
	// L5: public pages stay public.
	for _, p := range []string{"/app", "/app/feed", "/app/instituicoes"} {
		code, body, _ := b.do("GET", p, nil)
		assert.Equal(t, http.StatusOK, code, p)
		assert.Contains(t, body, `href="/app/entrar"`, p)
	}
	code, _, hdr := b.do("GET", "/app/alertas", nil)
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Contains(t, hdr.Get("Location"), "/app/entrar")

	// L21: signed out, "Acompanhar" leads to sign-in and back.
	code, body, _ := b.do("GET", "/app/instituicoes/65815966", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `href="/app/entrar?next=%2Fapp%2Finstituicoes%2F65815966"`)
	assert.Contains(t, body, "Entrar para acompanhar")
	assert.NotContains(t, body, `/acompanhar"`, "no follow form for visitors")

	// L1, L2: no company field (§12).
	code, body, _ = b.do("GET", "/bko/contas", nil)
	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, `name="company"`)
	code, body, _ = b.do("POST", "/bko/contas/criar", url.Values{"email": {"ana@example.com"}, "name": {"Ana"}})
	require.Equal(t, http.StatusOK, code, body)
	m := regexp.MustCompile(`/app/definir-senha\?token=([A-Za-z0-9_-]+)`).FindStringSubmatch(body)
	require.NotNil(t, m)
	token := m[1]
	code, body, _ = b.do("POST", "/bko/contas/criar", url.Values{"email": {"ana@example.com"}, "name": {""}})
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Contains(t, body, `data-error="email"`)
	assert.Contains(t, body, `data-error="name"`)

	// L3
	code, body, _ = b.do("GET", "/app/definir-senha?token="+token, nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `name="password"`)
	code, _, hdr = b.do("POST", "/app/definir-senha", url.Values{"token": {token}, "password": {"senha muito boa"}, "confirm": {"senha muito boa"}})
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/alertas", hdr.Get("Location"))
	assert.Contains(t, hdr.Get("Set-Cookie"), "HttpOnly")
	assert.Contains(t, hdr.Get("Set-Cookie"), "SameSite=Lax")
	_, body, _ = b.do("GET", "/app/definir-senha?token="+token, nil)
	assert.Contains(t, body, "não é mais válido")

	// L7: empty state, no company card or company suggestions.
	code, body, _ = b.do("GET", "/app/alertas", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Busque uma instituição para acompanhar")
	assert.Contains(t, body, `action="/app/instituicoes"`)
	assert.Contains(t, body, ">Ana<")
	for _, gone := range []string{"Sua empresa", "Minha empresa", "Meu conglomerado"} {
		assert.NotContains(t, body, gone)
	}
	csrf := csrfRx.FindStringSubmatch(body)
	require.NotNil(t, csrf)

	// L6
	follow := "/app/instituicoes/65815966/acompanhar"
	code, _, _ = b.do("POST", follow, url.Values{"tipo": {"instituicao"}})
	assert.Equal(t, http.StatusForbidden, code)
	assert.Zero(t, count(t, a.db.Read, `SELECT COUNT(*) FROM app_alerts`))

	// L8: "Acompanhar" › "Esta instituição" on the institution page.
	code, body, _ = b.do("GET", "/app/instituicoes/65815966", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `action="`+follow+`"`)
	assert.Contains(t, body, "Esta instituição")
	code, _, hdr = b.do("POST", follow, url.Values{"tipo": {"instituicao"}, "csrf": {csrf[1]}})
	assert.Equal(t, http.StatusSeeOther, code)
	id := str(t, a.db.Read, `SELECT alert_id FROM app_alerts`)
	assert.Equal(t, "/app/instituicoes/65815966?acompanhar=criado&alerta="+id, hdr.Get("Location"))
	_, body, _ = b.do("GET", hdr.Get("Location"), nil)
	assert.Contains(t, body, "Alerta criado.")
	assert.Contains(t, body, `href="/app/alertas/`+id+`"`)
	// L20: again → the same alert.
	code, _, hdr = b.do("POST", follow, url.Values{"tipo": {"instituicao"}, "csrf": {csrf[1]}})
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/instituicoes/65815966?acompanhar=existe&alerta="+id, hdr.Get("Location"))
	assert.Equal(t, 1, count(t, a.db.Read, `SELECT COUNT(*) FROM app_alerts`))
	_, body, _ = b.do("GET", hdr.Get("Location"), nil)
	assert.Contains(t, body, "Você já acompanha")
	// A kind the institution doesn't support, or an unknown one: 404.
	code, _, _ = b.do("POST", follow, url.Values{"tipo": {"outra"}, "csrf": {csrf[1]}})
	assert.Equal(t, http.StatusNotFound, code)

	code, body, _ = b.do("GET", "/app/alertas/"+id, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `value="TMB Sociedade de Crédito Direto S.A."`)
	form := url.Values{"csrf": {csrf[1]}, "id": {id}, "name": {"Minha empresa"}, "frequency": {"diario"}, "email": {"1"},
		"active": {"1"}, "inst": {"65815966"}, "inc_mencoes": {"1"}, "inc_dou": {"1"}}
	code, _, _ = b.do("POST", "/app/alertas/salvar", form)
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "diario|1", str(t, a.db.Read, `SELECT frequency || '|' || email FROM app_alerts`))
	form.Set("name", "")
	code, body, _ = b.do("POST", "/app/alertas/salvar", form)
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Contains(t, body, `data-error="name"`)

	// L9
	code, _, _ = b.do("GET", "/app/alertas/99999", nil)
	assert.Equal(t, http.StatusNotFound, code)

	// L4: sign out, then sign in again; wrong password message.
	code, _, _ = b.do("POST", "/app/sair", url.Values{"csrf": {csrf[1]}})
	assert.Equal(t, http.StatusSeeOther, code)
	code, _, _ = b.do("GET", "/app/alertas", nil)
	assert.Equal(t, http.StatusSeeOther, code)
	code, body, _ = b.do("POST", "/app/entrar", url.Values{"email": {"ana@example.com"}, "password": {"errada errada"}})
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.Contains(t, body, "E-mail ou senha incorretos")
	code, _, hdr = b.do("POST", "/app/entrar", url.Values{"email": {"ana@example.com"}, "password": {"senha muito boa"}, "next": {"//evil.example"}})
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/alertas", hdr.Get("Location"), "open redirects are refused")

	// L21: signing in from "Entrar para acompanhar" goes back to the page and
	// creates nothing.
	_, body, _ = b.do("GET", "/app/alertas", nil)
	csrf = csrfRx.FindStringSubmatch(body)
	require.NotNil(t, csrf)
	code, _, _ = b.do("POST", "/app/sair", url.Values{"csrf": {csrf[1]}})
	assert.Equal(t, http.StatusSeeOther, code)
	code, _, hdr = b.do("POST", "/app/entrar", url.Values{"email": {"ana@example.com"}, "password": {"senha muito boa"}, "next": {"/app/instituicoes/65815966"}})
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/instituicoes/65815966", hdr.Get("Location"))
	assert.Equal(t, 1, count(t, a.db.Read, `SELECT COUNT(*) FROM app_alerts`))

	// L16: deactivation ends the session.
	accID := str(t, a.db.Read, `SELECT account_id FROM app_accounts`)
	code, _, _ = b.do("POST", "/bko/contas/"+accID+"/ativa", url.Values{"active": {"0"}})
	assert.Equal(t, http.StatusOK, code)
	code, _, _ = b.do("GET", "/app/alertas", nil)
	assert.Equal(t, http.StatusSeeOther, code)
	code, _, _ = b.do("GET", "/bko/contas", nil)
	assert.Equal(t, http.StatusOK, code)
}
