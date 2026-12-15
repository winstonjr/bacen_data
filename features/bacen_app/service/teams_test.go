package service_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

func (a *alertEnv) reload(session string) *input.Viewer {
	a.t.Helper()
	v, ok, err := a.svc.Viewer(a.ctx, session)
	require.NoError(a.t, err)
	require.True(a.t, ok)
	return v
}

func (a *alertEnv) team(name string) domain.Team {
	a.t.Helper()
	tm, errs, err := a.svc.CreateTeam(a.ctx, name)
	require.NoError(a.t, err)
	require.Empty(a.t, errs)
	return tm
}

func (a *alertEnv) add(teamID int64, email, role string) {
	a.t.Helper()
	_, errs, err := a.svc.AddMember(a.ctx, teamID, email, role)
	require.NoError(a.t, err)
	require.Empty(a.t, errs)
}

// E1, E2, E3, and the viewer's team across deactivation (E21).
func TestTeamsBackOffice(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	_, _ = a.signUp("bia@example.com")
	_, _ = a.signUp("caio@example.com")

	tm := a.team("  Escritório   Exemplo ")
	assert.Equal(t, "Escritório Exemplo", tm.Name)
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	a.add(tm.ID, " BIA@example.com", domain.RoleMembro)

	list, err := a.svc.ListTeams(a.ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, 2, list[0].Members)

	// E2: duplicate (case-insensitive) and empty names.
	_, errs, err := a.svc.CreateTeam(a.ctx, "escritório exemplo")
	require.NoError(t, err)
	assert.Contains(t, errs, "name")
	_, errs, err = a.svc.CreateTeam(a.ctx, " ")
	require.NoError(t, err)
	assert.Contains(t, errs, "name")
	list, _ = a.svc.ListTeams(a.ctx)
	assert.Len(t, list, 1)

	// E3: one team per account.
	other := a.team("Gestora Exemplo")
	_, errs, err = a.svc.AddMember(a.ctx, other.ID, "bia@example.com", domain.RoleMembro)
	require.NoError(t, err)
	assert.Equal(t, "Esta conta já é da equipe Escritório Exemplo", errs["email"])
	_, errs, err = a.svc.AddMember(a.ctx, other.ID, "ninguem@example.com", domain.RoleMembro)
	require.NoError(t, err)
	assert.Contains(t, errs, "email")
	_, errs, err = a.svc.AddMember(a.ctx, other.ID, "caio@example.com", "chefe")
	require.NoError(t, err)
	assert.Contains(t, errs, "role")

	// Renaming keeps names unique.
	errs, err = a.svc.RenameTeam(a.ctx, other.ID, "ESCRITÓRIO EXEMPLO")
	require.NoError(t, err)
	assert.Contains(t, errs, "name")

	// The viewer carries the team; deactivation hides it, reactivation brings it back.
	v := a.reload(anaS)
	assert.Equal(t, tm.ID, v.Team.TeamID)
	assert.True(t, v.Team.IsAdmin())
	require.NoError(t, a.svc.SetTeamActive(a.ctx, tm.ID, false))
	assert.Zero(t, a.reload(anaS).Team.TeamID)
	_, ok, err := a.svc.TeamPage(a.ctx, a.reload(anaS))
	require.NoError(t, err)
	assert.False(t, ok)
	a.clk.set(a.clk.Now().Add(48 * time.Hour))
	require.NoError(t, a.svc.SetTeamActive(a.ctx, tm.ID, true))
	assert.Equal(t, tm.ID, a.reload(anaS).Team.TeamID)
	page, ok, err := a.svc.TeamAdmin(a.ctx, tm.ID)
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, a.clk.Now().Equal(page.Team.ActiveSince), "E-D14: reactivation moves active_since")
}

// Accounts created in /bko/contas can join a team at once (§3.1).
func TestCreateAccountWithTeam(t *testing.T) {
	a := newAlertEnv(t, false)
	tm := a.team("Escritório Exemplo")
	acc, _, errs, err := a.svc.CreateAccount(a.ctx, "davi@example.com", "Davi", tm.ID, domain.RoleMembro)
	require.NoError(t, err)
	require.Empty(t, errs)
	page, _, err := a.svc.TeamAdmin(a.ctx, tm.ID)
	require.NoError(t, err)
	require.Len(t, page.Members, 1)
	assert.Equal(t, acc.ID, page.Members[0].AccountID)

	_, _, errs, err = a.svc.CreateAccount(a.ctx, "eva@example.com", "Eva", tm.ID, "x")
	require.NoError(t, err)
	assert.Contains(t, errs, "role")
	_, _, errs, err = a.svc.CreateAccount(a.ctx, "eva@example.com", "Eva", 999, domain.RoleMembro)
	require.NoError(t, err)
	assert.Contains(t, errs, "team")
}

// E4, E5, E6.
func TestMyTeam(t *testing.T) {
	a := newAlertEnv(t, false)
	_, anaS := a.signUp("ana@example.com")
	_, biaS := a.signUp("bia@example.com")
	_, caioS := a.signUp("caio@example.com")
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	a.add(tm.ID, "bia@example.com", domain.RoleMembro)
	a.add(tm.ID, "caio@example.com", domain.RoleMembro)
	ana, bia, caio := a.reload(anaS), a.reload(biaS), a.reload(caioS)

	// E4: members see the team, without e-mails; others get nothing.
	page, ok, err := a.svc.TeamPage(a.ctx, bia)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "Escritório Exemplo", page.Team.TeamName)
	require.Len(t, page.Members, 3)
	assert.Equal(t, domain.RoleAdmin, page.Members[0].Role)
	for _, m := range page.Members {
		assert.Empty(t, m.Email)
	}
	_, daviS := a.signUp("davi@example.com")
	_, ok, err = a.svc.TeamPage(a.ctx, a.reload(daviS))
	require.NoError(t, err)
	assert.False(t, ok)

	// E6: a member can't manage others; the only admin can't leave or step down.
	assert.ErrorIs(t, a.svc.RemoveTeamMember(a.ctx, bia, caio.AccountID), domain.ErrNotAdmin)
	assert.ErrorIs(t, a.svc.SetTeamRole(a.ctx, bia, bia.AccountID, domain.RoleAdmin), domain.ErrNotAdmin)
	assert.ErrorIs(t, a.svc.LeaveTeam(a.ctx, ana), domain.ErrLastAdmin)
	assert.ErrorIs(t, a.svc.SetTeamRole(a.ctx, ana, ana.AccountID, domain.RoleMembro), domain.ErrLastAdmin)

	// E5: the admin promotes, then removes Caio; two audit entries with ids only.
	require.NoError(t, a.svc.SetTeamRole(a.ctx, ana, caio.AccountID, domain.RoleAdmin))
	require.NoError(t, a.svc.RemoveTeamMember(a.ctx, ana, caio.AccountID))
	assert.Zero(t, a.reload(caioS).Team.TeamID)
	admin, _, err := a.svc.TeamAdmin(a.ctx, tm.ID)
	require.NoError(t, err)
	require.Len(t, admin.Audit, 2)
	assert.Equal(t, "conta "+strconv.FormatInt(caio.AccountID, 10), admin.Audit[0].Object)
	for _, e := range admin.Audit {
		assert.NotContains(t, e.Object, "@")
	}
	assert.ErrorIs(t, a.svc.RemoveTeamMember(a.ctx, ana, caio.AccountID), domain.ErrNotInTeam)

	// E5: Bia leaves and keeps their account.
	require.NoError(t, a.svc.LeaveTeam(a.ctx, bia))
	assert.Zero(t, a.reload(biaS).Team.TeamID)
	admin, _, _ = a.svc.TeamAdmin(a.ctx, tm.ID)
	assert.Len(t, admin.Members, 1)
	assert.Len(t, admin.Audit, 3)

	// The last person may leave.
	require.NoError(t, a.svc.LeaveTeam(a.ctx, a.reload(anaS)))
}
