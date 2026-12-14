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
