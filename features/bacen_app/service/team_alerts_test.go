package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

// bmp is an alert on mentions of 34.337.707 (the fixtures have two).
func bmp(name string, teamID int64, email bool) domain.Alert {
	return domain.Alert{Name: name, Frequency: domain.FreqImediato, Email: email, Active: true, TeamID: teamID,
		Rules: domain.Rules{Institutions: []domain.InstRule{{Raiz: "34337707"}}, Include: domain.Include{Mentions: true}}}
}

func (a *alertEnv) save(v *input.Viewer, al domain.Alert) int64 {
	a.t.Helper()
	id, errs, err := a.svc.SaveAlert(a.ctx, v, al)
	require.NoError(a.t, err)
	require.Empty(a.t, errs)
	return id
}

// comunicado indexes a new comunicado citing 34.337.707, published at `at`.
func (a *alertEnv) comunicado(id string, at time.Time) {
	a.t.Helper()
	_, err := a.db.Write.ExecContext(a.ctx, `INSERT INTO t_ft_documentos VALUES ('atosecomunicados', ?, 'Comunicado', ?,
'Comunicado', ?, 'Novo.', '<p>CNPJ 34.337.707.</p>', 'https://bcb/x', 0, 0, 0, NULL, ?)`, id, id, at.UTC().Format(time.RFC3339), "h"+id)
	require.NoError(a.t, err)
	_, err = a.svc.Index(a.ctx)
	require.NoError(a.t, err)
	// Index invalidates the registry; reload it now so no background refresh
	// outlives the test.
	require.NoError(a.t, a.svc.WarmRegistry(a.ctx))
}

func (a *alertEnv) run() input.AlertRun {
	a.t.Helper()
	run, err := a.svc.RunAlerts(a.ctx)
	require.NoError(a.t, err)
	return run
}

// at moves the clock and reloads the registry at once, so no background
// refresh outlives the test (RegistryTTL is an hour).
func (a *alertEnv) at(t time.Time) {
	a.t.Helper()
	a.clk.set(t)
	require.NoError(a.t, a.svc.WarmRegistry(a.ctx))
}

func (a *alertEnv) unread(session string) int { return a.reload(session).Unread }

// E7, E8, E9, E10, E11, E12.
func TestTeamAlerts(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	_, biaS := a.signUp("bia@example.com")
	_, caioS := a.signUp("caio@example.com")
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	a.add(tm.ID, "bia@example.com", domain.RoleMembro)
	ana, bia, caio := a.reload(anaS), a.reload(biaS), a.reload(caioS)

	// E7: one evaluation, notifications for every member.
	id := a.save(ana, bmp("BMP", tm.ID, true))
	run := a.run()
	assert.Equal(t, 1, run.Alerts)
	assert.Equal(t, 2, run.NewHits)
	assert.Equal(t, 2, a.unread(anaS))
	assert.Equal(t, 2, a.unread(biaS))
	page, err := a.svc.AlertsPage(a.ctx, bia, 1, "")
	require.NoError(t, err)
	require.Len(t, page.Alerts, 1)
	assert.Equal(t, tm.ID, page.Alerts[0].TeamID)
	assert.Equal(t, 2, page.Alerts[0].Unread)
	require.Len(t, page.Hits, 2)
	assert.True(t, page.Hits[0].Team)

	// E9: only Ana opted in to e-mail.
	assert.Equal(t, 1, run.Queued)
	assert.Equal(t, 1, a.count(`SELECT COUNT(*) FROM app_email_outbox WHERE account_id = ?`, ana.AccountID))
	assert.Zero(t, a.count(`SELECT COUNT(*) FROM app_email_outbox WHERE account_id = ?`, bia.AccountID))

	// E8: read state is per member.
	require.NoError(t, a.svc.MarkRead(a.ctx, bia, page.Hits[0].ID))
	assert.Equal(t, 1, a.unread(biaS))
	assert.Equal(t, 2, a.unread(anaS))
	require.NoError(t, a.svc.MarkAllRead(a.ctx, ana))
	assert.Zero(t, a.unread(anaS))
	assert.Equal(t, 1, a.unread(biaS))

	// E11: outside the team, nothing is visible or writable.
	_, ok, err := a.svc.AlertForm(a.ctx, caio, id)
	require.NoError(t, err)
	assert.False(t, ok)
	_, _, err = a.svc.SaveAlert(a.ctx, caio, domain.Alert{ID: id, Name: "x", Frequency: domain.FreqImediato,
		Rules: domain.Rules{Include: domain.Include{Mentions: true}}})
	assert.ErrorIs(t, err, domain.ErrAlertNotFound)
	assert.ErrorIs(t, a.svc.DeleteAlert(a.ctx, caio, id), domain.ErrAlertNotFound)
	_, err = a.svc.DuplicateAlert(a.ctx, caio, id)
	assert.ErrorIs(t, err, domain.ErrAlertNotFound)
	require.NoError(t, a.svc.MarkRead(a.ctx, caio, page.Hits[1].ID))
	require.NoError(t, a.svc.MarkAllRead(a.ctx, caio))
	assert.Zero(t, a.count(`SELECT COUNT(*) FROM app_alert_deliveries WHERE account_id = ?`, caio.AccountID))
	cp, err := a.svc.AlertsPage(a.ctx, caio, 1, "")
	require.NoError(t, err)
	assert.Empty(t, cp.Alerts)
	assert.Empty(t, cp.Hits)
	assert.Zero(t, a.unread(caioS))

	// E10: any member edits for the whole team; e-mail stays per member.
	f, ok, err := a.svc.AlertForm(a.ctx, bia, id)
	require.NoError(t, err)
	require.True(t, ok)
	assert.False(t, f.Alert.Email, "Bia did not opt in")
	f.Alert.Frequency = domain.FreqDiario
	a.save(bia, f.Alert)
	f, _, _ = a.svc.AlertForm(a.ctx, ana, id)
	assert.Equal(t, domain.FreqDiario, f.Alert.Frequency)
	assert.True(t, f.Alert.Email, "Bia's save kept Ana's opt-in")
	assert.Equal(t, ana.AccountID, f.Alert.AccountID, "the creator stays")
	assert.ErrorIs(t, a.svc.DeleteAlert(a.ctx, bia, id), domain.ErrCannotDelete)

	// E12: a new member starts at zero, then gets new notifications.
	a.at(a.clk.Now().Add(24 * time.Hour))
	_, daviS := a.signUp("davi@example.com")
	a.add(tm.ID, "davi@example.com", domain.RoleMembro)
	assert.Zero(t, a.unread(daviS))
	a.at(a.clk.Now().Add(time.Hour))
	a.comunicado("200020", a.clk.Now().Add(-time.Hour))
	assert.Equal(t, 1, a.run().NewHits)
	assert.Equal(t, 1, a.unread(daviS))
	assert.Equal(t, 2, a.unread(biaS))

	// E10: the creator deletes it for everyone.
	require.NoError(t, a.svc.DeleteAlert(a.ctx, ana, id))
	page, err = a.svc.AlertsPage(a.ctx, bia, 1, "")
	require.NoError(t, err)
	assert.Empty(t, page.Alerts)
	assert.Zero(t, a.unread(biaS))
}

// An admin may delete a team alert another member created (E-D3).
func TestTeamAlertAdminDeletes(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	_, biaS := a.signUp("bia@example.com")
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	a.add(tm.ID, "bia@example.com", domain.RoleMembro)
	id := a.save(a.reload(biaS), bmp("BMP", tm.ID, false))
	require.NoError(t, a.svc.DeleteAlert(a.ctx, a.reload(anaS), id))

	// A team id the viewer is not in is ignored: the alert is personal.
	other := a.team("Gestora Exemplo")
	id = a.save(a.reload(biaS), bmp("Outra", other.ID, false))
	f, _, err := a.svc.AlertForm(a.ctx, a.reload(biaS), id)
	require.NoError(t, err)
	assert.Zero(t, f.Alert.TeamID)
}

// E13, and "Acompanhar" stays personal (L-D8 per owner).
func TestShareAlert(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	_, biaS := a.signUp("bia@example.com")
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	ana := a.reload(anaS)

	id := a.save(ana, bmp("Concorrentes", 0, true))
	assert.Equal(t, 2, a.run().NewHits)
	page, err := a.svc.AlertsPage(a.ctx, ana, 1, "")
	require.NoError(t, err)
	require.NoError(t, a.svc.MarkRead(a.ctx, ana, page.Hits[0].ID))

	a.at(a.clk.Now().Add(time.Hour))
	a.add(tm.ID, "bia@example.com", domain.RoleMembro)
	bia := a.reload(biaS)
	assert.ErrorIs(t, a.svc.ShareAlert(a.ctx, bia, id), domain.ErrAlertNotFound, "only the creator shares")
	require.NoError(t, a.svc.ShareAlert(a.ctx, ana, id))

	f, ok, err := a.svc.AlertForm(a.ctx, ana, id)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, tm.ID, f.Alert.TeamID)
	assert.True(t, f.Alert.Email, "Ana's e-mail became her opt-in")
	assert.Equal(t, 1, a.unread(anaS), "the creator keeps her history (E-D13)")
	assert.Zero(t, a.unread(biaS), "Bia joined after these")
	assert.ErrorIs(t, a.svc.ShareAlert(a.ctx, ana, id), domain.ErrAlertNotFound, "no way back")

	a.comunicado("200030", a.clk.Now())
	assert.Equal(t, 1, a.run().NewHits)
	assert.Equal(t, 2, a.unread(anaS))
	assert.Equal(t, 1, a.unread(biaS))

	// "Duplicar como pessoal": a personal copy with no notifications.
	cp, err := a.svc.DuplicateAlert(a.ctx, bia, id)
	require.NoError(t, err)
	f, _, err = a.svc.AlertForm(a.ctx, bia, cp)
	require.NoError(t, err)
	assert.Zero(t, f.Alert.TeamID)
	assert.Equal(t, "Concorrentes (pessoal)", f.Alert.Name)
	assert.Equal(t, bia.AccountID, f.Alert.AccountID)
	_, err = a.svc.DuplicateAlert(a.ctx, bia, cp)
	assert.ErrorIs(t, err, domain.ErrAlertNotFound, "only team alerts are duplicated")
	page, err = a.svc.AlertsPage(a.ctx, bia, 1, "")
	require.NoError(t, err)
	for _, al := range page.Alerts {
		if al.ID == cp {
			assert.Zero(t, al.Unread)
		}
	}

	// "Acompanhar" makes a personal alert even when the team has the same one.
	fid, existing, err := a.svc.Follow(a.ctx, ana, "34337707", domain.FollowInstituicao)
	require.NoError(t, err)
	assert.False(t, existing)
	f, _, _ = a.svc.AlertForm(a.ctx, ana, fid)
	assert.Zero(t, f.Alert.TeamID)
}

// E14.
func TestLeaveTeamAlerts(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	bia0, biaS := a.signUp("bia@example.com")
	_, err := a.db.Write.ExecContext(a.ctx, `UPDATE app_accounts SET name = 'Bia' WHERE account_id = ?`, bia0.AccountID)
	require.NoError(t, err)
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	a.add(tm.ID, "bia@example.com", domain.RoleMembro)
	bia := a.reload(biaS)

	id := a.save(bia, bmp("BMP", tm.ID, true))
	a.run()
	page, err := a.svc.AlertsPage(a.ctx, bia, 1, "")
	require.NoError(t, err)
	require.NoError(t, a.svc.MarkRead(a.ctx, bia, page.Hits[0].ID))
	mailed := a.count(`SELECT COUNT(*) FROM app_email_outbox WHERE account_id = ?`, bia.AccountID)
	assert.Equal(t, 1, mailed)

	require.NoError(t, a.svc.RemoveTeamMember(a.ctx, a.reload(anaS), bia.AccountID))
	bia = a.reload(biaS)
	_, ok, err := a.svc.AlertForm(a.ctx, bia, id)
	require.NoError(t, err)
	assert.False(t, ok)
	page, err = a.svc.AlertsPage(a.ctx, bia, 1, "")
	require.NoError(t, err)
	assert.Empty(t, page.Alerts)
	assert.Zero(t, bia.Unread)
	assert.Zero(t, a.count(`SELECT COUNT(*) FROM app_alert_email_optin WHERE account_id = ?`, bia.AccountID))
	assert.Zero(t, a.count(`SELECT COUNT(*) FROM app_alert_deliveries WHERE account_id = ?`, bia.AccountID))

	a.comunicado("200040", a.clk.Now())
	assert.Equal(t, 1, a.run().NewHits)
	assert.Equal(t, mailed, a.count(`SELECT COUNT(*) FROM app_email_outbox WHERE account_id = ?`, bia.AccountID))

	f, ok, err := a.svc.AlertForm(a.ctx, a.reload(anaS), id)
	require.NoError(t, err)
	require.True(t, ok, "the alert stays with the team")
	assert.Equal(t, "Bia", f.Alert.CreatedBy)
}

// E21 (alert part): an inactive team's alerts are skipped and not backfilled.
func TestDeactivatedTeamAlerts(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	personal := a.save(a.reload(anaS), bmp("Meu BMP", 0, false))
	a.save(a.reload(anaS), bmp("BMP", tm.ID, false))
	assert.Equal(t, 2, a.run().Alerts)

	require.NoError(t, a.svc.SetTeamActive(a.ctx, tm.ID, false))
	assert.Equal(t, 1, a.run().Alerts, "only the personal alert")
	page, err := a.svc.AlertsPage(a.ctx, a.reload(anaS), 1, "")
	require.NoError(t, err)
	require.Len(t, page.Alerts, 1)
	assert.Equal(t, personal, page.Alerts[0].ID)

	// Published while inactive, then reactivated more than a day later.
	a.at(a.clk.Now().Add(24 * time.Hour))
	a.comunicado("200050", a.clk.Now())
	a.at(a.clk.Now().Add(3 * 24 * time.Hour))
	require.NoError(t, a.svc.SetTeamActive(a.ctx, tm.ID, true))
	assert.Equal(t, 2, a.run().Alerts)
	assert.Zero(t, a.count(`SELECT COUNT(*) FROM app_alert_hits h JOIN app_alerts al ON al.alert_id = h.alert_id
WHERE al.team_id IS NOT NULL AND h.item_key LIKE '%200050%'`), "no backfill (E-D14)")
	assert.Equal(t, 1, a.count(`SELECT COUNT(*) FROM app_alert_hits WHERE alert_id = ? AND item_key LIKE '%200050%'`, personal))

	a.comunicado("200051", a.clk.Now())
	assert.Equal(t, 2, a.run().NewHits, "both alerts see the new one")
}

// E9 for digests: a daily team alert goes to each opted-in member once, in
// that member's own digest.
func TestTeamAlertDigest(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	_, biaS := a.signUp("bia@example.com")
	_, caioS := a.signUp("caio@example.com")
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	a.add(tm.ID, "bia@example.com", domain.RoleMembro)
	a.add(tm.ID, "caio@example.com", domain.RoleMembro)
	al := bmp("BMP diário", tm.ID, true)
	al.Frequency = domain.FreqDiario
	id := a.save(a.reload(anaS), al)
	f, _, err := a.svc.AlertForm(a.ctx, a.reload(biaS), id)
	require.NoError(t, err)
	f.Alert.Email = true
	a.save(a.reload(biaS), f.Alert) // Bia opts in; Caio doesn't

	run := a.run() // 01/12 12:00 Brasília: hits, no digest before tomorrow 08:00
	assert.Equal(t, 2, run.NewHits)
	assert.Zero(t, run.Queued)
	a.at(time.Date(2026, 12, 2, 11, 5, 0, 0, time.UTC))
	assert.Equal(t, 2, a.run().Queued)
	for _, s := range []string{anaS, biaS} {
		assert.Equal(t, 1, a.count(`SELECT COUNT(*) FROM app_email_outbox WHERE kind = 'diario' AND account_id = ?`, a.reload(s).AccountID))
	}
	assert.Zero(t, a.count(`SELECT COUNT(*) FROM app_email_outbox WHERE account_id = ?`, a.reload(caioS).AccountID))
	a.at(time.Date(2026, 12, 3, 11, 5, 0, 0, time.UTC))
	assert.Zero(t, a.run().Queued, "nothing new: not resent")
}

// E19, E20: tags, the chip row and the ?tag= filter.
func TestAlertTags(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	_, biaS := a.signUp("bia@example.com")
	_, caioS := a.signUp("caio@example.com")
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	a.add(tm.ID, "bia@example.com", domain.RoleMembro)
	ana, bia, caio := a.reload(anaS), a.reload(biaS), a.reload(caioS)

	team := bmp("BMP", tm.ID, false)
	team.Tags = []string{"Cliente A", " cliente  a "}
	teamID := a.save(ana, team)
	personal := bmp("Concorrentes", 0, false)
	personal.Rules.Institutions = []domain.InstRule{{Raiz: "41592532"}}
	personal.Tags = []string{"cliente a", "Rival"}
	persID := a.save(ana, personal)
	other := bmp("Sem etiqueta", 0, false)
	a.save(ana, other)
	a.run()

	page, err := a.svc.AlertsPage(a.ctx, ana, 1, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"Cliente A", "Rival"}, page.Tags, "one chip per tag, first spelling")
	f, _, err := a.svc.AlertForm(a.ctx, ana, teamID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Cliente A"}, f.Alert.Tags)
	assert.Equal(t, []string{"Cliente A", "Rival"}, f.TagsInUse)

	// Ana's filter: both alerts, and only their notifications.
	page, err = a.svc.AlertsPage(a.ctx, ana, 1, "cliente a")
	require.NoError(t, err)
	var ids []int64
	for _, al := range page.Alerts {
		ids = append(ids, al.ID)
	}
	assert.ElementsMatch(t, []int64{teamID, persID}, ids)
	require.NotEmpty(t, page.Hits)
	for _, h := range page.Hits {
		assert.Contains(t, []int64{teamID, persID}, h.AlertID)
	}
	all, err := a.svc.AlertsPage(a.ctx, ana, 1, "")
	require.NoError(t, err)
	assert.Greater(t, len(all.Hits), len(page.Hits), "the untagged alert's notifications are filtered out")

	// Bia sees the team's tag on BMP, not Ana's personal alert or its tags.
	page, err = a.svc.AlertsPage(a.ctx, bia, 1, "Cliente A")
	require.NoError(t, err)
	require.Len(t, page.Alerts, 1)
	assert.Equal(t, teamID, page.Alerts[0].ID)
	assert.Equal(t, []string{"Cliente A"}, page.Tags)
	page, err = a.svc.AlertsPage(a.ctx, bia, 1, "Rival")
	require.NoError(t, err)
	assert.Empty(t, page.Alerts)
	assert.Empty(t, page.Hits)

	// Any member edits a team alert's tags, for the whole team.
	f, _, _ = a.svc.AlertForm(a.ctx, bia, teamID)
	f.Alert.Tags = []string{"Cliente A", "Prioridade"}
	a.save(bia, f.Alert)
	f, _, _ = a.svc.AlertForm(a.ctx, ana, teamID)
	assert.Equal(t, []string{"Cliente A", "Prioridade"}, f.Alert.Tags)

	// Outside the team: no chips, nothing under the team's tag.
	page, err = a.svc.AlertsPage(a.ctx, caio, 1, "Cliente A")
	require.NoError(t, err)
	assert.Empty(t, page.Tags)
	assert.Empty(t, page.Alerts)
	assert.Empty(t, page.Hits)

	// E20: invalid tags are refused and nothing is saved; unknown tags are empty.
	for _, tags := range [][]string{{"a", "b", "c", "d", "e", "f"}, {strings.Repeat("x", 41)}, {"a,b"}} {
		bad := bmp("Inválido", 0, false)
		bad.Tags = tags
		_, errs, err := a.svc.SaveAlert(a.ctx, ana, bad)
		require.NoError(t, err)
		assert.Contains(t, errs, "tags", tags)
	}
	assert.Zero(t, a.count(`SELECT COUNT(*) FROM app_alerts WHERE name = 'Inválido'`))
	page, err = a.svc.AlertsPage(a.ctx, ana, 1, "inexistente")
	require.NoError(t, err)
	assert.Empty(t, page.Alerts)
	assert.Empty(t, page.Hits)
}
