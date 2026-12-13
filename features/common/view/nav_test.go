package view

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNav_MarksOnlyTheActiveSection(t *testing.T) {
	items := Nav(SectionFullText)
	assert.Equal(t, []string{"/bko", "/bko/feeds", "/bko/fulltext", "/bko/cadastro"}, []string{items[0].Href, items[1].Href, items[2].Href, items[3].Href})
	assert.False(t, items[1].Active)
	assert.True(t, items[2].Active)
	assert.False(t, items[3].Active)
}

func TestNav_Cadastro(t *testing.T) {
	items := Nav(SectionCadastro)
	assert.True(t, items[3].Active)
	assert.Equal(t, "Cadastro", items[3].Label)
}

func TestNav_ReturnsACopy(t *testing.T) {
	Nav(SectionFeeds)[1].Label = "changed"
	assert.Equal(t, "Feeds", Nav(SectionFeeds)[1].Label)
}

func TestNav_UnknownSectionHasNoActiveEntry(t *testing.T) {
	for _, it := range Nav("nope") {
		assert.False(t, it.Active)
	}
}

func TestNav_DOU(t *testing.T) {
	items := Nav(SectionDOU)
	assert.GreaterOrEqual(t, len(items), 6)
	assert.Equal(t, "/bko/dou", items[4].Href)
	assert.True(t, items[4].Active)
	assert.False(t, items[3].Active)
}

func TestNav_AppFeeds(t *testing.T) {
	items := Nav(SectionAppFeeds)
	assert.Equal(t, "/bko/feeds-personalizados", items[5].Href)
	assert.True(t, items[5].Active)
}

func TestNav_Refined(t *testing.T) {
	items := Nav(SectionRefined)
	assert.Equal(t, "/bko/refined", items[6].Href)
	assert.True(t, items[6].Active)
}

func TestNav_Accounts(t *testing.T) {
	var found bool
	for _, it := range Nav(SectionAccounts) {
		if it.Href == "/bko/contas" {
			found = it.Active
		}
	}
	assert.True(t, found)
}

func TestNav_PainelIsFirst(t *testing.T) {
	items := Nav(SectionPainel)
	assert.Equal(t, "/bko", items[0].Href)
	assert.Equal(t, "Painel", items[0].Label)
	assert.True(t, items[0].Active)
}
