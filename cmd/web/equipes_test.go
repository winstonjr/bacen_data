package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appservice "bacen/features/bacen_app/service"
)

var setPasswordRx = regexp.MustCompile(`(/app/definir-senha\?token=[A-Za-z0-9_-]+)`)

// TestTeams: docs/specs/bacen_app_equipes.md E1–E6 and E23 through the real
// handler (the /bko guard, CSRF and audit included).
func TestTeams(t *testing.T) {
	appservice.BcryptCost = 4
	a, _, ctx := setup(t)

	var dbPath string
	require.NoError(t, a.db.Read.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&dbPath))
	var out bytes.Buffer
	cfg := config{DBPath: dbPath, BaseURL: "", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	require.NoError(t, runBkoOperador(ctx, cfg, []string{"--email", "op@example.com", "--name", "Op"}, &out))
	opLink := setPasswordRx.FindStringSubmatch(out.String())
	require.NotNil(t, opLink, out.String())
	op := guardedBrowser(t, a)
	op.setPassword(opLink[1])

	// E23: the new routes sit behind the guard.
	anon := guardedBrowser(t, a)
	code, _, _ := anon.do("GET", "/bko/equipes", nil)
	assert.Equal(t, http.StatusSeeOther, code)

	// E1: create the team; CSRF is required.
	code, _, _ = op.do("POST", "/bko/equipes/criar", url.Values{"name": {"Escritório Exemplo"}})
	assert.Equal(t, http.StatusForbidden, code, "no CSRF token")
	token := op.csrf("/bko/equipes")
	code, _, hdr := op.do("POST", "/bko/equipes/criar", url.Values{"csrf": {token}, "name": {"Escritório Exemplo"}})
	require.Equal(t, http.StatusSeeOther, code)
	teamPath := hdr.Get("Location")
	teamID := str(t, a.db.Read, `SELECT team_id FROM app_teams WHERE name = 'Escritório Exemplo'`)
	assert.Equal(t, "/bko/equipes/"+teamID+"?ok=criada", teamPath)

	// E2: a duplicate name is refused next to the field.
	code, body, _ := op.do("POST", "/bko/equipes/criar", url.Values{"csrf": {token}, "name": {"ESCRITÓRIO EXEMPLO"}})
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Contains(t, body, `data-error="name"`)

	// Accounts: Ana joins as admin when created; Bia and Caio are added later.
	links := map[string]string{}
	for _, acc := range []struct{ email, name, team, role string }{
		{"ana@example.com", "Ana", teamID, "admin"},
		{"bia@example.com", "Bia", "", ""},
		{"caio@example.com", "Caio", "", ""},
	} {
		code, body, _ = op.do("POST", "/bko/contas/criar", url.Values{"csrf": {token}, "email": {acc.email}, "name": {acc.name},
			"team": {acc.team}, "role": {acc.role}})
		require.Equal(t, http.StatusOK, code)
		m := setPasswordRx.FindStringSubmatch(body)
		require.NotNil(t, m)
		links[acc.email] = m[1]
	}
	assert.Contains(t, body, `<option value="`+teamID+`"`, "the new-account form offers the team")
	biaID := str(t, a.db.Read, `SELECT account_id FROM app_accounts WHERE email = 'bia@example.com'`)
	code, _, _ = op.do("POST", "/bko/equipes/"+teamID+"/membros", url.Values{"csrf": {token}, "email": {"bia@example.com"}, "role": {"membro"}})
	require.Equal(t, http.StatusSeeOther, code)

	// E3: one team per account.
	code, _, _ = op.do("POST", "/bko/equipes/criar", url.Values{"csrf": {token}, "name": {"Gestora Exemplo"}})
	require.Equal(t, http.StatusSeeOther, code)
	otherID := str(t, a.db.Read, `SELECT team_id FROM app_teams WHERE name = 'Gestora Exemplo'`)
	code, body, _ = op.do("POST", "/bko/equipes/"+otherID+"/membros", url.Values{"csrf": {token}, "email": {"bia@example.com"}, "role": {"membro"}})
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Contains(t, body, "Esta conta já é da equipe Escritório Exemplo")

	code, body, _ = op.do("GET", "/bko/equipes", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Escritório Exemplo")
	code, body, _ = op.do("GET", teamPath, nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Equipe criada.")
	assert.Contains(t, body, "bia@example.com", "the back office sees e-mails")

	// E1: the audit has the team and member changes, with ids and no e-mails.
	assert.Equal(t, "equipe "+teamID+" conta "+biaID,
		str(t, a.db.Read, `SELECT object FROM app_bko_audit WHERE action = 'POST /bko/equipes/{id}/membros'`))
	assert.Equal(t, teamID, str(t, a.db.Read, `SELECT object FROM app_bko_audit WHERE action = 'POST /bko/equipes/criar' ORDER BY audit_id LIMIT 1`))
	assert.Equal(t, "0", str(t, a.db.Read, `SELECT COUNT(*) FROM app_bko_audit WHERE object LIKE '%@%'`))

	// E4: members see the team without e-mails; others get 404 and no menu entry.
	ana := guardedBrowser(t, a)
	ana.setPassword(links["ana@example.com"])
	bia := guardedBrowser(t, a)
	bia.setPassword(links["bia@example.com"])
	caio := guardedBrowser(t, a)
	caio.setPassword(links["caio@example.com"])

	code, body, _ = bia.do("GET", "/app/equipe", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Equipe Escritório Exemplo")
	assert.Contains(t, body, "Ana")
	assert.NotContains(t, body, "@example.com")
	assert.Contains(t, body, `href="/app/equipe"`, "members have the menu entry")
	assert.NotContains(t, body, "/remover", "E6: a membro has no member controls")
	code, body, _ = caio.do("GET", "/app/equipe", nil)
	assert.Equal(t, http.StatusNotFound, code)
	_, body, _ = caio.do("GET", "/app/alertas", nil)
	assert.NotContains(t, body, `href="/app/equipe"`)
	code, _, _ = caio.do("POST", "/app/equipe/sair", url.Values{"csrf": {caio.csrf("/app/alertas")}})
	assert.Equal(t, http.StatusNotFound, code)

	// E6: the only admin can't leave.
	anaToken := ana.csrf("/app/equipe")
	code, body, _ = ana.do("POST", "/app/equipe/sair", url.Values{"csrf": {anaToken}})
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Contains(t, body, "A equipe precisa de pelo menos um administrador")
	code, _, _ = bia.do("POST", "/app/equipe/membros/"+biaID+"/papel", url.Values{"csrf": {bia.csrf("/app/equipe")}, "role": {"admin"}})
	assert.Equal(t, http.StatusUnprocessableEntity, code, "a membro can't promote themselves")

	// E5: the admin promotes and demotes Bia; both are in the team audit.
	code, _, hdr = ana.do("POST", "/app/equipe/membros/"+biaID+"/papel", url.Values{"csrf": {anaToken}, "role": {"admin"}})
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/equipe?ok=papel", hdr.Get("Location"))
	code, _, _ = ana.do("POST", "/app/equipe/membros/"+biaID+"/papel", url.Values{"csrf": {anaToken}, "role": {"membro"}})
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "2", str(t, a.db.Read, `SELECT COUNT(*) FROM app_team_audit WHERE team_id = ?`, teamID))

	// E5: Bia leaves and keeps their account.
	code, _, hdr = bia.do("POST", "/app/equipe/sair", url.Values{"csrf": {bia.csrf("/app/equipe")}})
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/alertas?ok=saiu", hdr.Get("Location"))
	code, _, _ = bia.do("GET", "/app/equipe", nil)
	assert.Equal(t, http.StatusNotFound, code)
	code, _, _ = bia.do("GET", "/app/alertas", nil)
	assert.Equal(t, http.StatusOK, code)
	_, body, _ = op.do("GET", teamPath, nil)
	assert.Contains(t, body, "sair da equipe", "the team page lists /app actions")

	// E21 (team part): deactivating hides the team from its members.
	code, _, _ = op.do("POST", "/bko/equipes/"+teamID+"/ativa", url.Values{"csrf": {token}, "active": {"0"}})
	require.Equal(t, http.StatusSeeOther, code)
	code, _, _ = ana.do("GET", "/app/equipe", nil)
	assert.Equal(t, http.StatusNotFound, code)
	code, _, _ = op.do("POST", "/bko/equipes/"+teamID+"/ativa", url.Values{"csrf": {token}, "active": {"1"}})
	require.Equal(t, http.StatusSeeOther, code)
	code, _, _ = ana.do("GET", "/app/equipe", nil)
	assert.Equal(t, http.StatusOK, code)
}
