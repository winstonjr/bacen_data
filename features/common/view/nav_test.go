package view

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNav_MarksOnlyTheActiveSection(t *testing.T) {
	items := Nav(SectionFullText)
	assert.Equal(t, []string{"/feeds", "/fulltext"}, []string{items[0].Href, items[1].Href})
	assert.False(t, items[0].Active)
	assert.True(t, items[1].Active)
}

func TestNav_ReturnsACopy(t *testing.T) {
	Nav(SectionFeeds)[0].Label = "changed"
	assert.Equal(t, "Feeds", Nav(SectionFeeds)[0].Label)
}

func TestNav_UnknownSectionHasNoActiveEntry(t *testing.T) {
	for _, it := range Nav("nope") {
		assert.False(t, it.Active)
	}
}
