package discovery_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"bacen/features/bacen_rss/adapter/output/discovery"
	"bacen/features/bacen_rss/domain"
)

func TestIndexFixtureMatchesSeedRegistry(t *testing.T) { // S30, S31 baseline
	body, err := os.ReadFile("../testdata/discovery/rss_index.json")
	require.NoError(t, err)
	got, err := discovery.ParseIndex(body)
	require.NoError(t, err)
	require.Len(t, got, 29)

	seed := map[string]domain.Feed{}
	for _, f := range domain.SeedFeeds() {
		seed[f.URL] = f
	}
	for _, g := range got {
		f, ok := seed[g.URL]
		if assert.True(t, ok, "index feed %s not in seed", g.URL) {
			assert.Equal(t, f.Category, g.Category, g.URL)
		}
		assert.NotEmpty(t, g.Name)
	}
}

func TestParseIndexErrors(t *testing.T) {
	_, err := discovery.ParseIndex([]byte(`not json`))
	assert.Error(t, err)
	_, err = discovery.ParseIndex([]byte(`{"conteudo":"<p>no table</p>"}`))
	assert.Error(t, err)
}
