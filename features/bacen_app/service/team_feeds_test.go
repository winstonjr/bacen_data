package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

func carteira(status string) domain.CustomFeed {
	return domain.CustomFeed{Name: "Carteira", Slug: "carteira", Status: status, Rules: domain.Rules{
		Institutions: []domain.InstRule{{Raiz: "34337707"}, {Raiz: "41592532"}}, Include: domain.Include{Mentions: true}}}
}

func (a *alertEnv) saveTeamFeed(v *input.Viewer, f domain.CustomFeed, prev string) domain.CustomFeed {
	a.t.Helper()
	saved, errs, err := a.svc.SaveTeamFeed(a.ctx, v, f, prev)
	require.NoError(a.t, err)
	require.Empty(a.t, errs)
	return saved
}

// shellOf is the menu the viewer sees.
func (a *alertEnv) shellOf(v *input.Viewer) input.Shell {
	a.t.Helper()
	sh, err := a.svc.Shell(input.WithViewer(a.ctx, v))
	require.NoError(a.t, err)
	return sh
}

func slugs(list []input.MenuFeed) []string {
	var out []string
	for _, f := range list {
		out = append(out, f.Slug)
	}
	return out
}

func (a *alertEnv) teamFeedPage(v *input.Viewer, slug string) (input.FeedPage, bool) {
	a.t.Helper()
	p, ok, err := a.svc.TeamFeed(input.WithViewer(a.ctx, v), v, slug, input.FeedQuery{})
	require.NoError(a.t, err)
	return p, ok
}

// E15, E16, E17, E18, E21 (feed part).
func TestTeamFeeds(t *testing.T) {
	a := newAlertEnv(t, false)
	a.publish(parceiros())
	_, anaS := a.signUp("ana@example.com")
	_, biaS := a.signUp("bia@example.com")
	caio, _ := a.signUp("caio@example.com")
	tm := a.team("Escritório Exemplo")
	a.add(tm.ID, "ana@example.com", domain.RoleAdmin)
	a.add(tm.ID, "bia@example.com", domain.RoleMembro)
	ana, bia := a.reload(anaS), a.reload(biaS)

	// E15: Bia publishes "carteira"; members see it, others don't.
	saved := a.saveTeamFeed(bia, carteira(domain.StatusPublicado), "")
	assert.Equal(t, tm.ID, saved.TeamID)
	assert.Equal(t, bia.AccountID, saved.CreatedBy)
	assert.Equal(t, []string{"carteira"}, slugs(a.shellOf(ana).TeamFeeds))
	assert.Equal(t, []string{"parceiros"}, slugs(a.shellOf(ana).Feeds))
	assert.Empty(t, a.shellOf(caio).TeamFeeds)
	p, ok := a.teamFeedPage(bia, "carteira")
	require.True(t, ok)
	assert.Equal(t, "/app/feed/equipe/carteira", p.Custom.Base)
	require.NotEmpty(t, p.Days)
	assert.NotEmpty(t, p.Days[0].Items[0].Reasons, "por que aparece")
	_, ok = a.teamFeedPage(caio, "carteira")
	assert.False(t, ok, "404 outside the team")
	_, ok, err := a.svc.TeamFeedForm(a.ctx, caio, "carteira")
	require.NoError(t, err)
	assert.False(t, ok)
	_, _, err = a.svc.SaveTeamFeed(a.ctx, caio, carteira(domain.StatusPublicado), "")
	assert.ErrorIs(t, err, domain.ErrNotInTeam)

	// E16: slugs are scoped to the team.
	a.saveTeamFeed(bia, domain.CustomFeed{Name: "Nossos parceiros", Slug: "parceiros", Status: domain.StatusRascunho,
		Rules: carteira("").Rules}, "")
	global, ok, err := a.svc.CustomFeed(a.ctx, "parceiros", input.FeedQuery{})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "Parceiros", global.Custom.Name)
	_, errs, err := a.svc.SaveTeamFeed(a.ctx, bia, domain.CustomFeed{Name: "De novo", Slug: "parceiros",
		Status: domain.StatusRascunho, Rules: carteira("").Rules}, "")
	require.NoError(t, err)
	assert.Contains(t, errs, "slug")
	_, errs, err = a.svc.SaveTeamFeed(a.ctx, bia, domain.CustomFeed{Name: "Nova", Slug: "nova",
		Status: domain.StatusRascunho, Rules: carteira("").Rules}, "")
	require.NoError(t, err)
	assert.Contains(t, errs, "slug", "reserved by the editor's routes")
	assert.Equal(t, []string{"carteira"}, slugs(a.shellOf(ana).TeamFeeds), "drafts stay in the editor")

	// E17: Ana edits (a new version); then only she or an admin may hide it.
	edited := carteira(domain.StatusPublicado)
	edited.Rules.Keywords = []string{"capital"}
	saved = a.saveTeamFeed(ana, edited, "carteira")
	assert.Equal(t, 2, saved.Version)
	list, ok, err := a.svc.TeamFeedsPage(a.ctx, bia)
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, list.Feeds, 2)
	for _, f := range list.Feeds {
		if f.Slug == "carteira" {
			assert.Equal(t, 2, f.Versions, "the previous version is kept")
		}
	}
	form, _, err := a.svc.TeamFeedForm(a.ctx, bia, "carteira")
	require.NoError(t, err)
	assert.False(t, form.CanHide, "Bia didn't create the current version and is no admin")
	_, _, err = a.svc.SaveTeamFeed(a.ctx, bia, carteira(domain.StatusOculto), "carteira")
	assert.ErrorIs(t, err, domain.ErrCannotHide)
	form, _, _ = a.svc.TeamFeedForm(a.ctx, ana, "carteira")
	assert.True(t, form.CanHide)
	a.saveTeamFeed(ana, carteira(domain.StatusOculto), "carteira")
	assert.Empty(t, a.shellOf(bia).TeamFeeds)
	_, ok = a.teamFeedPage(bia, "carteira")
	assert.False(t, ok)
	bko, err := a.svc.List(a.ctx)
	require.NoError(t, err)
	require.Len(t, bko, 1, "/bko/feeds-personalizados lists only global feeds")
	assert.Equal(t, "parceiros", bko[0].Slug)
	admin, _, err := a.svc.TeamAdmin(a.ctx, tm.ID)
	require.NoError(t, err)
	assert.Len(t, admin.Feeds, 2, "operators see team feeds on the team page")

	// E18: following a team feed makes a team alert.
	a.saveTeamFeed(bia, carteira(domain.StatusPublicado), "carteira")
	page, err := a.svc.AlertsPage(a.ctx, bia, 1, "")
	require.NoError(t, err)
	var keys []string
	for _, s := range page.Suggestions {
		keys = append(keys, s.Key)
	}
	assert.Equal(t, []string{"feed:parceiros", "equipe:carteira"}, keys)
	id, err := a.svc.CreateSuggested(a.ctx, bia, "equipe:carteira")
	require.NoError(t, err)
	f, ok, err := a.svc.AlertForm(a.ctx, ana, id)
	require.NoError(t, err)
	require.True(t, ok, "visible to Ana")
	assert.Equal(t, tm.ID, f.Alert.TeamID)
	assert.Equal(t, carteira("").Rules.Institutions, f.Alert.Rules.Institutions)
	_, err = a.svc.CreateSuggested(a.ctx, caio, "equipe:carteira")
	assert.Error(t, err)
	page, err = a.svc.AlertsPage(a.ctx, caio, 1, "")
	require.NoError(t, err)
	assert.Len(t, page.Suggestions, 1)

	// E21: a deactivated team's feeds disappear, then come back.
	require.NoError(t, a.svc.SetTeamActive(a.ctx, tm.ID, false))
	bia = a.reload(biaS)
	assert.Empty(t, a.shellOf(bia).TeamFeeds)
	_, ok = a.teamFeedPage(bia, "carteira")
	assert.False(t, ok)
	require.NoError(t, a.svc.SetTeamActive(a.ctx, tm.ID, true))
	bia = a.reload(biaS)
	assert.Equal(t, []string{"carteira"}, slugs(a.shellOf(bia).TeamFeeds))
}
