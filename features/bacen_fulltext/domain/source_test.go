package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedSources_Valid(t *testing.T) { // S01
	src := SeedSources()
	require.Len(t, src, 2)
	for _, s := range src {
		assert.NoError(t, s.Validate(), s.FeedSlug)
	}
	assert.Equal(t, "ft_atosecomunicados", src[0].DocTable)
	assert.Equal(t, "ft_normativos_files", src[1].FileTable)
	assert.True(t, src[1].Refresh)
	assert.False(t, src[0].Refresh)
}

func TestSource_ValidateRejectsUnsafeNames(t *testing.T) {
	base := SeedSources()[0]
	for name, mut := range map[string]func(*Source){
		"doc table injection": func(s *Source) { s.DocTable = "ft_x; DROP TABLE feeds" },
		"doc table prefix":    func(s *Source) { s.DocTable = "rss_noticias" },
		"file table upper":    func(s *Source) { s.FileTable = "ft_X" },
		"feed table prefix":   func(s *Source) { s.FeedTable = "ft_normativos" },
		"empty slug":          func(s *Source) { s.FeedSlug = "" },
		"tier rule":           func(s *Source) { s.TierRule = "fixed:9" },
		"tier rule garbage":   func(s *Source) { s.TierRule = "whatever" },
	} {
		s := base
		mut(&s)
		assert.Error(t, s.Validate(), name)
	}
}

func TestParseSettings_DefaultsAndOverrides(t *testing.T) { // S02, S05, S22e
	s, err := ParseSettings(DefaultSettingsMap())
	require.NoError(t, err)
	assert.Equal(t, DefaultSettings(), s)

	s, err = ParseSettings(map[string]string{
		SettingEnabled: "0", SettingBatchSize: "10", SettingPriorityDepartments: " deorf , ,secre",
		SettingChangeCheckMinutes: "5", SettingRefreshDays: "30", "unknown": "x",
	})
	require.NoError(t, err)
	assert.False(t, s.Enabled)
	assert.Equal(t, 10, s.BatchSize)
	assert.Equal(t, []string{"DEORF", "SECRE"}, s.PriorityDepartments)
	assert.Equal(t, 5*time.Minute, s.ChangeCheckInterval)
	assert.Equal(t, 30, s.RefreshDays)
}

func TestParseSettings_InvalidKeepsDefault(t *testing.T) {
	s, err := ParseSettings(map[string]string{SettingBatchSize: "0", SettingChangePageSize: "2", SettingEnabled: "maybe"})
	assert.Error(t, err)
	d := DefaultSettings()
	assert.Equal(t, d.BatchSize, s.BatchSize)
	assert.Equal(t, d.ChangePageSize, s.ChangePageSize, "page size must hold a full match run")
	assert.True(t, s.Enabled)
}

func TestChangeCheckDue(t *testing.T) { // S22e
	s := DefaultSettings()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	assert.True(t, s.ChangeCheckDue(time.Time{}, now))
	assert.False(t, s.ChangeCheckDue(now.Add(-59*time.Minute), now))
	assert.True(t, s.ChangeCheckDue(now.Add(-60*time.Minute), now))
}

func TestTier(t *testing.T) { // S04, S16
	atos, norm := SeedSources()[0], SeedSources()[1]
	prio := DefaultSettings().PrioritySet()
	assert.Equal(t, TierPriority, Tier(atos, DocRef{Dept: "DEORF"}, prio))
	assert.Equal(t, TierRest, Tier(atos, DocRef{Dept: "DEMAB"}, prio))
	assert.Equal(t, TierRest, Tier(atos, DocRef{}, prio), "Atom rows have no department")
	assert.Equal(t, TierFixed, Tier(norm, DocRef{Dept: "DEORF"}, prio))
	assert.Equal(t, TierChanged, Tier(norm, DocRef{Changed: true}, prio))
	assert.Equal(t, TierChanged, Tier(atos, DocRef{Dept: "DEMAB", Changed: true}, prio))
}

func TestNextAttempt(t *testing.T) { // S23
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	for attempts, want := range map[int]time.Duration{
		0: time.Hour, 1: time.Hour, 2: 2 * time.Hour, 3: 4 * time.Hour, 8: 128 * time.Hour,
		9: 168 * time.Hour, 40: 168 * time.Hour, 1000: 168 * time.Hour,
	} {
		assert.Equal(t, now.Add(want), NextAttempt(attempts, now, 168), "attempts=%d", attempts)
	}
	assert.Equal(t, now.Add(time.Hour), NextAttempt(5, now, 0), "cap is at least 1h")
}
