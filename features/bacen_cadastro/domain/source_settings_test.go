package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedSources_K01(t *testing.T) {
	src := SeedSources()
	require.Len(t, src, 9)
	kinds := map[Kind]int{}
	names := map[string]bool{}
	for _, s := range src {
		kinds[s.Kind]++
		names[s.Name] = true
		assert.True(t, s.Active)
		assert.Equal(t, s.Kind == KindUnicadFile, s.Pasta != "", s.Name)
	}
	assert.Equal(t, map[Kind]int{KindOlindaQuarter: 1, KindUnicadFile: 5, KindOlindaSnapshot: 2, KindHTMLSnapshot: 1}, kinds)
	assert.Len(t, names, 9)
	assert.True(t, Source{Name: SourceUnicadConglomerado}.IsConglomerados())
	assert.False(t, Source{Name: SourceUnicadBancos}.IsConglomerados())
}

func TestSettings_DefaultsRoundTrip(t *testing.T) {
	s, err := ParseSettings(DefaultSettingsMap())
	require.NoError(t, err)
	assert.Equal(t, DefaultSettings(), s)
	assert.Equal(t, 200, s.BatchSize) // K07
	assert.Equal(t, 24*time.Hour, s.CheckInterval)
	assert.Equal(t, "200003", s.IFDataFrom)
	assert.Equal(t, 2, s.IFDataRecheck)
	assert.True(t, s.CTWayback)
}

func TestSettings_CTWayback_T15(t *testing.T) {
	s, err := ParseSettings(map[string]string{SettingCTWayback: "0"})
	require.NoError(t, err)
	assert.False(t, s.CTWayback)
	_, err = ParseSettings(map[string]string{SettingCTWayback: "maybe"})
	assert.Error(t, err)
}

func TestSettings_Disabled_K02(t *testing.T) {
	s, err := ParseSettings(map[string]string{SettingEnabled: "0"})
	require.NoError(t, err)
	assert.False(t, s.Enabled)
}

func TestSettings_InvalidKeepsDefault(t *testing.T) {
	for k, v := range map[string]string{
		SettingEnabled: "maybe", SettingBatchSize: "0", SettingCheckMinutes: "x",
		SettingIFDataFrom: "200002", SettingIFDataRecheck: "-1", SettingParserVersion: "0",
	} {
		s, err := ParseSettings(map[string]string{k: v})
		assert.Error(t, err, k)
		assert.Equal(t, DefaultSettings(), s, k)
	}
	s, err := ParseSettings(map[string]string{SettingIFDataFrom: " 202503 ", SettingIFDataRecheck: "0", "unknown": "1"})
	require.NoError(t, err)
	assert.Equal(t, "202503", s.IFDataFrom)
	assert.Equal(t, 0, s.IFDataRecheck)
}

func TestSettings_CheckDue(t *testing.T) {
	s := DefaultSettings()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	assert.True(t, s.CheckDue(time.Time{}, now), "never finished")
	assert.False(t, s.CheckDue(now.Add(-23*time.Hour), now))
	assert.True(t, s.CheckDue(now.Add(-24*time.Hour), now))
}
