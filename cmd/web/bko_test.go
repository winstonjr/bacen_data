package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appservice "bacen/features/bacen_app/service"
	rssdomain "bacen/features/bacen_rss/domain"
)

// guardedBrowser is a browser on what the server really serves (the mux
// behind the /bko guard), not the bare feature routes.
func guardedBrowser(t *testing.T, a *app) *browser {
	srv := httptest.NewServer(a.handler)
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, srv: srv, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

// doHX sends a request with extra headers (HTMX, CSRF).
func (b *browser) doHX(method, path string, form url.Values, hdr map[string]string) (int, string, http.Header) {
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
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := b.c.Do(req)
	require.NoError(b.t, err)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw), res.Header
}

// signIn sets the password through a one-time link and returns the CSRF
// token of the new session.
func (b *browser) setPassword(link string) {
	b.t.Helper()
	_, tok, ok := strings.Cut(link, "token=")
	require.True(b.t, ok, link)
	code, _, _ := b.do("POST", "/app/definir-senha", url.Values{"token": {tok}, "password": {"senha muito boa"}, "confirm": {"senha muito boa"}})
	require.Equal(b.t, http.StatusSeeOther, code)
}

func (b *browser) csrf(page string) string {
	b.t.Helper()
	_, body, _ := b.do("GET", page, nil)
	m := csrfRx.FindStringSubmatch(body)
	require.NotNil(b.t, m, "no CSRF field on "+page)
	return m[1]
}

var bkoRouteRx = regexp.MustCompile(`"(GET|POST) (/bko[^"]*)"`)

// bkoRoutes lists every /bko route pattern registered in the source, so a
// new route is covered by K2 without editing this test.
func bkoRoutes(t *testing.T) [][2]string {
	t.Helper()
	seen := map[string]bool{}
	var out [][2]string
	err := filepath.WalkDir("../../features", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || strings.HasSuffix(p, "_templ.go") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range bkoRouteRx.FindAllStringSubmatch(string(src), -1) {
			path := strings.NewReplacer("{id}", "1", "{slug}", "parceiros", "{$}", "").Replace(m[2])
			if k := m[1] + " " + path; !seen[k] {
				seen[k] = true
				out = append(out, [2]string{m[1], path})
			}
		}
		return nil
	})
	require.NoError(t, err)
	sort.Slice(out, func(i, j int) bool { return out[i][0]+out[i][1] < out[j][0]+out[j][1] })
	return out
}

// TestBkoAccess: docs/specs/bko_acesso.md K1–K8 through the guarded handler.
func TestBkoAccess(t *testing.T) {
	appservice.BcryptCost = 4
	a, _, ctx := setup(t)
	fast := rssdomain.DefaultSettings()
	fast.RateLimitPerSec = 1000
	a.client.Configure(fast)
	require.NoError(t, a.cad.Bootstrap(ctx))
	a.cadSched.Tick(ctx)
	a.appSched.Tick(ctx)

	anon := guardedBrowser(t, a)

	// K6: no operator yet → every /bko page says how to create one.
	code, body, _ := anon.do("GET", "/bko/feeds", nil)
	assert.Equal(t, http.StatusForbidden, code)
	assert.Contains(t, body, "web_app bko-operador")

	// K6: the command creates the first operator and prints a link.
	var dbPath string
	require.NoError(t, a.db.Read.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&dbPath))
	var out bytes.Buffer
	cfg := config{DBPath: dbPath, BaseURL: "http://monitor.test", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	require.NoError(t, runBkoOperador(ctx, cfg, []string{"--email", "op@example.com", "--name", "Op", "--raiz", "65.815.966"}, &out))
	assert.Contains(t, out.String(), "Conta criada com acesso ao back-office")
	link := regexp.MustCompile(`http://monitor\.test(/app/definir-senha\?token=\S+)`).FindStringSubmatch(out.String())
	require.NotNil(t, link, out.String())
	err := runBkoOperador(ctx, cfg, []string{"--email", "nao-e-email"}, io.Discard)
	assert.Error(t, err)

	// K1, K2: anonymous requests never reach a /bko page.
	routes := bkoRoutes(t)
	require.GreaterOrEqual(t, len(routes), 20, "route sweep found too few /bko routes")
	t.Logf("route sweep: %d /bko routes", len(routes))
	for _, rt := range routes {
		method, path := rt[0], rt[1]
		var form url.Values
		if method == "POST" {
			form = url.Values{}
		}
		code, _, hdr := anon.do(method, path, form)
		if method == "GET" {
			assert.Equal(t, http.StatusSeeOther, code, path)
			assert.True(t, strings.HasPrefix(hdr.Get("Location"), "/app/entrar?next="), path)
		} else {
			assert.Equal(t, http.StatusUnauthorized, code, method+" "+path)
		}
		code, _, hdr = anon.doHX(method, path, form, map[string]string{"HX-Request": "true"})
		assert.Equal(t, http.StatusUnauthorized, code, "HTMX "+path)
		assert.True(t, strings.HasPrefix(hdr.Get("HX-Redirect"), "/app/entrar?next="), "HTMX "+path)
	}
	_, _, hdr := anon.do("GET", "/bko/cadastro", nil)
	assert.Equal(t, "/app/entrar?next=%2Fbko%2Fcadastro", hdr.Get("Location"))

	// K1: after setting the password and signing in, back to the page asked for.
	op := guardedBrowser(t, a)
	op.setPassword(link[1])
	code, _, hdr = op.do("POST", "/app/entrar", url.Values{"email": {"op@example.com"}, "password": {"senha muito boa"}, "next": {"/bko/cadastro"}})
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/bko/cadastro", hdr.Get("Location"))
	code, body, _ = op.do("GET", "/bko/cadastro", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Op", "top bar shows the operator")
	assert.Contains(t, body, `action="/app/sair"`)
	assert.Contains(t, body, "X-CSRF-Token", "hx-headers carries the token")

	// K8 setup: an account created by the operator.
	token := op.csrf("/bko/contas")
	code, body, _ = op.do("POST", "/bko/contas/criar", url.Values{"csrf": {token}, "email": {"ana@example.com"}, "name": {"Ana"}, "company": {"65.815.966"}})
	require.Equal(t, http.StatusOK, code)
	anaLink := regexp.MustCompile(`(/app/definir-senha\?token=[A-Za-z0-9_-]+)`).FindStringSubmatch(body)
	require.NotNil(t, anaLink)
	anaID := str(t, a.db.Read, `SELECT account_id FROM app_accounts WHERE email = 'ana@example.com'`)
	opID := str(t, a.db.Read, `SELECT account_id FROM app_accounts WHERE email = 'op@example.com'`)

	// K3: a signed-in user without the permission.
	ana := guardedBrowser(t, a)
	ana.setPassword(anaLink[1])
	code, body, _ = ana.do("GET", "/bko/feeds", nil)
	assert.Equal(t, http.StatusForbidden, code)
	assert.Contains(t, body, "Sem acesso ao back-office")
	assert.Contains(t, body, `href="/app"`)
	code, _, _ = ana.do("GET", "/app/alertas", nil)
	assert.Equal(t, http.StatusOK, code)

	// K4: CSRF on back-office actions.
	feed := url.Values{"name": {"Parceiros"}, "slug": {"parceiros"}, "inst": {"65815966"}, "inc_mencoes": {"1"}, "acao": {"publicar"}}
	code, _, _ = op.do("POST", "/bko/feeds-personalizados/salvar", feed)
	assert.Equal(t, http.StatusForbidden, code, "no token")
	bad := url.Values{"csrf": {ana.csrf("/app/alertas")}}
	for k, v := range feed {
		bad[k] = v
	}
	code, _, _ = op.do("POST", "/bko/feeds-personalizados/salvar", bad)
	assert.Equal(t, http.StatusForbidden, code, "another session's token")
	assert.Equal(t, 0, count(t, a.db.Read, `SELECT COUNT(*) FROM app_custom_feeds`))
	code, _, _ = op.doHX("POST", "/bko/feeds-personalizados/salvar", feed, map[string]string{"X-CSRF-Token": token})
	assert.Equal(t, http.StatusSeeOther, code, "header token")
	assert.Equal(t, 1, count(t, a.db.Read, `SELECT COUNT(*) FROM app_custom_feeds`))
	code, _, _ = op.do("POST", "/bko/feeds-personalizados/previa", url.Values{"csrf": {token}, "inc_mencoes": {"1"}, "inst": {"65815966"}})
	assert.Equal(t, http.StatusOK, code)

	// K5: grant, revoke, no self-revoke.
	code, _, _ = op.do("POST", "/bko/contas/"+anaID+"/bko", url.Values{"csrf": {token}, "bko": {"1"}})
	assert.Equal(t, http.StatusOK, code)
	code, _, _ = ana.do("GET", "/bko/feeds", nil)
	assert.Equal(t, http.StatusOK, code)
	code, _, _ = op.do("POST", "/bko/contas/"+anaID+"/bko", url.Values{"csrf": {token}, "bko": {"0"}})
	assert.Equal(t, http.StatusOK, code)
	code, _, _ = ana.do("GET", "/bko/feeds", nil)
	assert.Equal(t, http.StatusForbidden, code)
	code, body, _ = op.do("POST", "/bko/contas/"+opID+"/bko", url.Values{"csrf": {token}, "bko": {"0"}})
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Contains(t, body, "próprio acesso")
	assert.Equal(t, 1, count(t, a.db.Read, `SELECT bko FROM app_accounts WHERE account_id = ?`, opID))

	// K8: the audit log lists the changes, without personal data or secrets,
	// and not the preview.
	_, body, _ = op.do("GET", "/bko/contas", nil)
	assert.Contains(t, body, "POST /bko/contas/criar")
	assert.Contains(t, body, "POST /bko/feeds-personalizados/salvar")
	assert.Contains(t, body, "POST /bko/contas/{id}/bko")
	assert.Equal(t, 4, count(t, a.db.Read, `SELECT COUNT(*) FROM app_bko_audit`), "create, save, grant, revoke")
	assert.Equal(t, 0, count(t, a.db.Read, `SELECT COUNT(*) FROM app_bko_audit WHERE action LIKE '%previa%'`))
	assert.Equal(t, 0, count(t, a.db.Read, `SELECT COUNT(*) FROM app_bko_audit
WHERE object LIKE '%@%' OR object LIKE '%token%' OR object LIKE '%senha%'`))
	assert.Equal(t, 1, count(t, a.db.Read, `SELECT COUNT(*) FROM app_bko_audit WHERE action = 'POST /bko/contas/criar' AND object = ?`, anaID))
	assert.Equal(t, 1, count(t, a.db.Read, `SELECT COUNT(*) FROM app_bko_audit WHERE object = 'parceiros'`))

	// K7: a session from before the change (cookie Path=/app) moves to Path=/.
	old := guardedBrowser(t, a)
	session, ok, err := a.appSvc.SignIn(ctx, "op@example.com", "senha muito boa")
	require.NoError(t, err)
	require.True(t, ok)
	base, _ := url.Parse(old.srv.URL + "/app/")
	old.c.Jar.SetCookies(base, []*http.Cookie{{Name: "bacen_sessao", Value: session, Path: "/app"}})
	code, _, hdr = old.do("GET", "/bko/contas", nil)
	assert.Equal(t, http.StatusSeeOther, code, "the old cookie does not reach /bko")
	next := hdr.Get("Location")
	code, _, hdr = old.do("GET", next, nil)
	assert.Equal(t, http.StatusSeeOther, code, "already signed in")
	assert.Equal(t, "/bko/contas", hdr.Get("Location"))
	code, _, _ = old.do("GET", "/bko/contas", nil)
	assert.Equal(t, http.StatusOK, code, "the re-issued cookie reaches /bko")
	code, _, _ = old.do("GET", "/app/alertas", nil)
	assert.Equal(t, http.StatusOK, code)
	// "Sair" from /bko ends the session for both.
	code, _, _ = old.do("POST", "/app/sair", url.Values{"csrf": {old.csrf("/bko/contas")}})
	assert.Equal(t, http.StatusSeeOther, code)
	code, _, _ = old.do("GET", "/bko/contas", nil)
	assert.Equal(t, http.StatusSeeOther, code)
	code, _, _ = old.do("GET", "/app/alertas", nil)
	assert.Equal(t, http.StatusSeeOther, code)

	// Outside /bko the guard changes nothing.
	code, _, _ = anon.do("GET", "/app", nil)
	assert.Equal(t, http.StatusOK, code)
	code, _, _ = anon.do("GET", "/healthz", nil)
	assert.Equal(t, http.StatusOK, code)
}
