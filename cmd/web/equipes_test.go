package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appservice "bacen/features/bacen_app/service"
)

var setPasswordRx = regexp.MustCompile(`(/app/definir-senha\?token=[A-Za-z0-9_-]+)`)

// withOperator starts the app with a signed-in /bko operator.
func withOperator(t *testing.T) (*app, *browser) {
	t.Helper()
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
	return a, op
}

// TestTeams: docs/specs/bacen_app_equipes.md E1–E6 and E23 through the real
// handler (the /bko guard, CSRF and audit included).
func TestTeams(t *testing.T) {
	a, op := withOperator(t)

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

// teamMember creates an account in the team (by id, "" = none) and signs it in.
func teamMember(t *testing.T, a *app, op *browser, token, email, teamID, role string) *browser {
	t.Helper()
	code, body, _ := op.do("POST", "/bko/contas/criar", url.Values{"csrf": {token}, "email": {email}, "name": {email[:3]},
		"team": {teamID}, "role": {role}})
	require.Equal(t, http.StatusOK, code)
	m := setPasswordRx.FindStringSubmatch(body)
	require.NotNil(t, m)
	b := guardedBrowser(t, a)
	b.setPassword(m[1])
	return b
}

func newTeam(t *testing.T, a *app, op *browser, token, name string) string {
	t.Helper()
	code, _, _ := op.do("POST", "/bko/equipes/criar", url.Values{"csrf": {token}, "name": {name}})
	require.Equal(t, http.StatusSeeOther, code)
	return str(t, a.db.Read, `SELECT team_id FROM app_teams WHERE name = ?`, name)
}

// TestTeamAlertsIsolation: E7, E10, E11, E13 and §5 isolation through the
// real handlers, with two teams.
func TestTeamAlertsIsolation(t *testing.T) {
	a, op := withOperator(t)
	token := op.csrf("/bko/equipes")
	team1 := newTeam(t, a, op, token, "Escritório Exemplo")
	team2 := newTeam(t, a, op, token, "Gestora Exemplo")
	ana := teamMember(t, a, op, token, "ana@example.com", team1, "admin")
	bia := teamMember(t, a, op, token, "bia@example.com", team1, "membro")
	caio := teamMember(t, a, op, token, "caio@example.com", team2, "admin")
	davi := teamMember(t, a, op, token, "davi@example.com", "", "")

	// E7: "Dono" is offered to members only; Ana saves a team alert.
	_, body, _ := ana.do("GET", "/app/alertas/nova", nil)
	assert.Contains(t, body, `name="owner" value="equipe"`)
	assert.Contains(t, body, "Equipe Escritório Exemplo")
	_, body, _ = davi.do("GET", "/app/alertas/nova", nil)
	assert.NotContains(t, body, `name="owner"`)
	anaTok := ana.csrf("/app/alertas")
	alert := url.Values{"csrf": {anaTok}, "name": {"BMP"}, "frequency": {"imediato"}, "active": {"1"}, "inst": {"34337707"},
		"inc_mencoes": {"1"}, "owner": {"equipe"}}
	code, _, _ := ana.do("POST", "/app/alertas/salvar", alert)
	require.Equal(t, http.StatusSeeOther, code)
	id := str(t, a.db.Read, `SELECT alert_id FROM app_alerts WHERE name = 'BMP'`)
	assert.Equal(t, team1, str(t, a.db.Read, `SELECT team_id FROM app_alerts WHERE alert_id = ?`, id))
	_, err := a.db.Write.Exec(`INSERT INTO app_alert_hits (alert_id, item_key, kind, item_date, label, created_at)
VALUES (?, 'x:1', 'atos', '2026-12-01T00:00:00Z', 'Comunicado secreto', '2099-01-01T00:00:00Z')`, id)
	require.NoError(t, err)
	hit := str(t, a.db.Read, `SELECT hit_id FROM app_alert_hits WHERE item_key = 'x:1'`)

	// E10: Bia sees and edits it, but has no "Excluir" and the delete is 403.
	code, body, _ = bia.do("GET", "/app/alertas", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Alertas da equipe Escritório Exemplo")
	assert.Contains(t, body, "BMP")
	assert.Contains(t, body, "Comunicado secreto")
	assert.NotContains(t, body, "/app/alertas/"+id+"/excluir")
	biaTok := bia.csrf("/app/alertas")
	code, _, _ = bia.do("POST", "/app/alertas/"+id+"/excluir", url.Values{"csrf": {biaTok}})
	assert.Equal(t, http.StatusForbidden, code)
	edit := url.Values{}
	for k, v := range alert {
		edit[k] = v
	}
	edit.Set("csrf", biaTok)
	edit.Set("id", id)
	edit.Set("frequency", "diario")
	code, _, _ = bia.do("POST", "/app/alertas/salvar", edit)
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "diario", str(t, a.db.Read, `SELECT frequency FROM app_alerts WHERE alert_id = ?`, id))
	_, body, _ = bia.do("GET", "/app/alertas/"+id, nil)
	assert.Contains(t, body, "também por e-mail para mim")
	assert.Contains(t, body, "Duplicar como pessoal")
	assert.NotContains(t, body, "Compartilhar com a equipe")

	// E11 and §5: the other team and accounts without a team see nothing.
	for _, other := range []*browser{caio, davi} {
		tok := other.csrf("/app/alertas")
		code, _, _ = other.do("GET", "/app/alertas/"+id, nil)
		assert.Equal(t, http.StatusNotFound, code)
		edit.Set("csrf", tok)
		for _, post := range []struct {
			path string
			form url.Values
		}{
			{"/app/alertas/salvar", edit},
			{"/app/alertas/" + id + "/excluir", url.Values{"csrf": {tok}}},
			{"/app/alertas/" + id + "/duplicar", url.Values{"csrf": {tok}}},
			{"/app/alertas/" + id + "/compartilhar", url.Values{"csrf": {tok}}},
		} {
			code, _, _ = other.do("POST", post.path, post.form)
			assert.Equal(t, http.StatusNotFound, code, post.path)
		}
		code, _, _ = other.do("POST", "/app/alertas/notificacoes/"+hit+"/lida", url.Values{"csrf": {tok}})
		assert.Equal(t, http.StatusSeeOther, code)
		code, _, _ = other.do("POST", "/app/alertas/notificacoes/lidas", url.Values{"csrf": {tok}})
		assert.Equal(t, http.StatusSeeOther, code)
		_, body, _ = other.do("GET", "/app/alertas", nil)
		assert.NotContains(t, body, "BMP")
		assert.NotContains(t, body, "Comunicado secreto")
	}
	assert.Equal(t, "0", str(t, a.db.Read, `SELECT COUNT(*) FROM app_alert_deliveries`))
	assert.Equal(t, "diario", str(t, a.db.Read, `SELECT frequency FROM app_alerts WHERE alert_id = ?`, id))
	_, body, _ = caio.do("GET", "/app/alertas", nil)
	assert.Contains(t, body, "Alertas da equipe Gestora Exemplo")

	// E13: Ana shares a personal alert; Bia duplicates it as personal.
	alert.Set("name", "Concorrentes")
	alert.Set("owner", "eu")
	code, _, _ = ana.do("POST", "/app/alertas/salvar", alert)
	require.Equal(t, http.StatusSeeOther, code)
	mine := str(t, a.db.Read, `SELECT alert_id FROM app_alerts WHERE name = 'Concorrentes'`)
	_, body, _ = ana.do("GET", "/app/alertas/"+mine, nil)
	assert.Contains(t, body, "Compartilhar com a equipe")
	code, _, hdr := ana.do("POST", "/app/alertas/"+mine+"/compartilhar", url.Values{"csrf": {anaTok}})
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/alertas/"+mine+"?ok=compartilhado", hdr.Get("Location"))
	_, body, _ = ana.do("GET", hdr.Get("Location"), nil)
	assert.Contains(t, body, "Alerta compartilhado com a equipe")
	assert.NotContains(t, body, `action="/app/alertas/`+mine+`/compartilhar"`)
	code, _, hdr = bia.do("POST", "/app/alertas/"+mine+"/duplicar", url.Values{"csrf": {biaTok}})
	require.Equal(t, http.StatusSeeOther, code)
	_, body, _ = bia.do("GET", hdr.Get("Location"), nil)
	assert.Contains(t, body, "Concorrentes (pessoal)")
	assert.Contains(t, body, "Cópia pessoal criada")

	// E10: Ana, the creator, deletes the team alert for everyone.
	code, _, _ = ana.do("POST", "/app/alertas/"+id+"/excluir", url.Values{"csrf": {anaTok}})
	require.Equal(t, http.StatusSeeOther, code)
	_, body, _ = bia.do("GET", "/app/alertas", nil)
	assert.NotContains(t, body, ">BMP<")
}

// TestTeamFeedsE2E: E15–E17 through the real handlers, with two teams, plus
// the /app institution picker, which must not call /bko routes.
func TestTeamFeedsE2E(t *testing.T) {
	a, op := withOperator(t)
	token := op.csrf("/bko/equipes")
	team1 := newTeam(t, a, op, token, "Escritório Exemplo")
	team2 := newTeam(t, a, op, token, "Gestora Exemplo")
	ana := teamMember(t, a, op, token, "ana@example.com", team1, "admin")
	bia := teamMember(t, a, op, token, "bia@example.com", team1, "membro")
	caio := teamMember(t, a, op, token, "caio@example.com", team2, "admin")
	davi := teamMember(t, a, op, token, "davi@example.com", "", "")

	// E15: Bia publishes "carteira".
	code, body, _ := bia.do("GET", "/app/equipe", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `href="/app/equipe/feeds"`)
	code, body, _ = bia.do("GET", "/app/equipe/feeds/nova", nil)
	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, "/bko/", "the /app editor uses /app picker routes")
	feed := url.Values{"csrf": {bia.csrf("/app/alertas")}, "name": {"Carteira"}, "slug": {"carteira"}, "inst": {"34337707", "41592532"},
		"inc_mencoes": {"1"}, "acao": {"publicar"}}
	code, _, hdr := bia.do("POST", "/app/equipe/feeds/salvar", feed)
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/equipe/feeds/carteira?salvo=1", hdr.Get("Location"))
	assert.Equal(t, team1, str(t, a.db.Read, `SELECT team_id FROM app_custom_feeds WHERE slug = 'carteira'`))

	_, body, _ = ana.do("GET", "/app/feed", nil)
	assert.Contains(t, body, "Equipe Escritório Exemplo")
	assert.Contains(t, body, `href="/app/feed/equipe/carteira"`)
	code, body, _ = ana.do("GET", "/app/feed/equipe/carteira", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, "Carteira")
	for _, other := range []*browser{caio, davi} {
		_, body, _ = other.do("GET", "/app/feed", nil)
		assert.NotContains(t, body, "carteira")
		for _, path := range []string{"/app/feed/equipe/carteira", "/app/equipe/feeds/carteira"} {
			code, _, _ = other.do("GET", path, nil)
			assert.Equal(t, http.StatusNotFound, code, path)
		}
	}
	code, _, _ = davi.do("GET", "/app/equipe/feeds", nil)
	assert.Equal(t, http.StatusNotFound, code)
	feed.Set("csrf", davi.csrf("/app/alertas"))
	code, _, _ = davi.do("POST", "/app/equipe/feeds/salvar", feed)
	assert.Equal(t, http.StatusNotFound, code)
	anon := guardedBrowser(t, a)
	code, _, hdr = anon.do("GET", "/app/feed/equipe/carteira", nil)
	assert.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "/app/entrar?next=%2Fapp%2Ffeed%2Fequipe%2Fcarteira", hdr.Get("Location"))

	// E17: Ana saves a new version; Bia may no longer hide it, Ana may.
	feed.Set("csrf", ana.csrf("/app/alertas"))
	feed.Set("prev_slug", "carteira")
	feed.Set("keywords", "capital")
	code, _, _ = ana.do("POST", "/app/equipe/feeds/salvar", feed)
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "2", str(t, a.db.Read, `SELECT COUNT(*) FROM app_custom_feeds WHERE slug = 'carteira'`))
	_, body, _ = bia.do("GET", "/app/equipe/feeds/carteira", nil)
	assert.NotContains(t, body, `value="ocultar"`)
	hide := url.Values{"csrf": {bia.csrf("/app/alertas")}, "name": {"Carteira"}, "slug": {"carteira"}, "prev_slug": {"carteira"},
		"inst": {"34337707"}, "inc_mencoes": {"1"}, "acao": {"ocultar"}}
	code, _, _ = bia.do("POST", "/app/equipe/feeds/salvar", hide)
	assert.Equal(t, http.StatusForbidden, code)
	hide.Set("csrf", ana.csrf("/app/alertas"))
	code, _, _ = ana.do("POST", "/app/equipe/feeds/salvar", hide)
	require.Equal(t, http.StatusSeeOther, code)
	_, body, _ = bia.do("GET", "/app/feed", nil)
	assert.NotContains(t, body, "/app/feed/equipe/carteira")

	// The back office lists only global feeds; team feeds show on the team page.
	_, body, _ = op.do("GET", "/bko/feeds-personalizados", nil)
	assert.NotContains(t, body, "carteira")
	_, body, _ = op.do("GET", "/bko/equipes/"+team1, nil)
	assert.Contains(t, body, "/app/feed/equipe/carteira")

	// The /app picker works for a user who is not an operator.
	code, body, _ = davi.do("GET", "/app/alertas/chip?raiz=34337707", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `name="inst"`)
	assert.Contains(t, body, "/app/alertas/vazio")
	code, _, _ = davi.do("GET", "/app/alertas/vazio", nil)
	assert.Equal(t, http.StatusOK, code)
	code, body, _ = davi.do("GET", "/app/alertas/instituicoes?picker_q=bmp", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, "/bko/")
}

// TestAlertTagsE2E: E19, E20 through the real handlers, and team tags stay
// inside the team.
func TestAlertTagsE2E(t *testing.T) {
	a, op := withOperator(t)
	token := op.csrf("/bko/equipes")
	team1 := newTeam(t, a, op, token, "Escritório Exemplo")
	team2 := newTeam(t, a, op, token, "Gestora Exemplo")
	ana := teamMember(t, a, op, token, "ana@example.com", team1, "admin")
	bia := teamMember(t, a, op, token, "bia@example.com", team1, "membro")
	caio := teamMember(t, a, op, token, "caio@example.com", team2, "admin")

	_, body, _ := ana.do("GET", "/app/alertas/nova", nil)
	assert.Equal(t, 5, strings.Count(body, `name="tag"`))
	alert := url.Values{"csrf": {ana.csrf("/app/alertas")}, "name": {"BMP"}, "frequency": {"imediato"}, "active": {"1"},
		"inst": {"34337707"}, "inc_mencoes": {"1"}, "owner": {"equipe"}, "tag": {"Cliente A", "", "cliente a", "Ação"}}
	code, _, _ := ana.do("POST", "/app/alertas/salvar", alert)
	require.Equal(t, http.StatusSeeOther, code)
	assert.Equal(t, "2", str(t, a.db.Read, `SELECT COUNT(*) FROM app_alert_tags`))

	// E19: the chip row and the filter.
	code, body, _ = bia.do("GET", "/app/alertas", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `id="etiquetas"`)
	assert.Contains(t, body, `href="/app/alertas?tag=Cliente+A"`)
	code, body, _ = bia.do("GET", "/app/alertas?tag=A%C3%87%C3%83O", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, ">BMP<", "Unicode case-insensitive")
	_, body, _ = bia.do("GET", "/app/alertas/nova", nil)
	assert.Contains(t, body, `<option value="Cliente A">`, "suggested from the team's tags")

	// The other team sees no tag and nothing under it.
	_, body, _ = caio.do("GET", "/app/alertas", nil)
	assert.NotContains(t, body, "Cliente A")
	_, body, _ = caio.do("GET", "/app/alertas?tag=Cliente+A", nil)
	assert.NotContains(t, body, "BMP")
	_, body, _ = caio.do("GET", "/app/alertas/nova", nil)
	assert.NotContains(t, body, "Cliente A")

	// E20: errors next to the field; unknown tags answer 200 with empty lists.
	alert.Set("name", "Inválido")
	alert["tag"] = []string{"a,b"}
	code, body, _ = ana.do("POST", "/app/alertas/salvar", alert)
	assert.Equal(t, http.StatusUnprocessableEntity, code)
	assert.Contains(t, body, `data-error="tags"`)
	assert.Contains(t, body, `value="a,b"`, "the form keeps what was typed")
	assert.Equal(t, "0", str(t, a.db.Read, `SELECT COUNT(*) FROM app_alerts WHERE name = 'Inválido'`))
	code, body, _ = ana.do("GET", "/app/alertas?tag=inexistente", nil)
	assert.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, ">BMP<")
}
