package view

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_app/domain"
	"bacen/features/bacen_app/port/input"
)

// The decision-type and event checkbox lists must sit in a wrapping flex
// container: their labels don't break inside, and templ writes them with no
// space between them, so without flex-wrap browsers that honour the rule (Safari)
// lay them out on one line and cut them off.
func TestCheckboxListsWrap(t *testing.T) {
	var b strings.Builder
	require.NoError(t, BkoFeedEdit(FeedForm{}).Render(context.Background(), &b))
	bko := b.String()
	b.Reset()
	require.NoError(t, AlertEdit(input.AlertForm{}).Render(context.Background(), &b))
	alert := b.String()

	for _, id := range []string{"dou-tipos", "eventos"} {
		assert.Regexp(t, regexp.MustCompile(`id="`+id+`" class="flex flex-wrap`), bko, "bko %s", id)
		assert.Regexp(t, regexp.MustCompile(`id="`+id+`" class="checks"`), alert, "alertas %s", id)
	}
	assert.Equal(t, len(domain.DOUTipoOrder), strings.Count(bko, `name="dou_tipo"`))
	assert.Equal(t, len(domain.EventoFilterOrder), strings.Count(bko, `name="evento"`))
}

// The /app editors (alerts, team feeds) must call the /app picker routes:
// /bko answers 403 to anyone who isn't an operator.
func TestAppEditorsUseAppPicker(t *testing.T) {
	var b strings.Builder
	sh := input.Shell{Viewer: &input.Viewer{AccountID: 1, Team: domain.Membership{TeamID: 1, TeamName: "X"}}}
	rules := domain.Rules{Institutions: []domain.InstRule{{Raiz: "34337707"}}}
	require.NoError(t, AlertEdit(input.AlertForm{Shell: sh, Alert: domain.Alert{Rules: rules}}).Render(context.Background(), &b))
	require.NoError(t, TeamFeedEdit(input.TeamFeedForm{Shell: sh, Feed: domain.CustomFeed{Rules: rules}}).Render(context.Background(), &b))
	require.NoError(t, PickerResults("/app/alertas", []input.PickerResult{{Raiz: "34337707", Nome: "BMP"}}).Render(context.Background(), &b))
	page := b.String()
	assert.NotContains(t, page, "/bko/")
	assert.Contains(t, page, `/app/alertas/chip?raiz=34337707`)
	assert.Contains(t, page, `/app/alertas/vazio`)
	assert.Contains(t, page, `/app/alertas/instituicoes`)
}
