package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettings_D1(t *testing.T) {
	s, err := ParseSettings(DefaultSettingsMap())
	require.NoError(t, err)
	assert.Equal(t, DefaultSettings(), s)
	assert.Equal(t, "2020-01", s.FromMonth)
	assert.Equal(t, 5*time.Second, s.Gap)
	assert.Equal(t, 15*time.Minute, s.BlockCooldown)
	s, err = ParseSettings(map[string]string{SettingFromMonth: "2020-13", SettingGapSeconds: "0", SettingEnabled: "0"})
	assert.Error(t, err)
	assert.Equal(t, "2020-01", s.FromMonth)
	assert.Equal(t, 5*time.Second, s.Gap)
	assert.False(t, s.Enabled)
	s, _ = ParseSettings(map[string]string{SettingParserVersion: "7"})
	assert.Equal(t, 7, s.EffectiveParserVersion())
}

func TestCalendar(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, BRT) // Monday
	ms := Months("2020-01", now)
	assert.Equal(t, "2020-01", ms[0])
	assert.Equal(t, "2026-12", ms[len(ms)-1])
	assert.Len(t, ms, 84)

	// D11: last 5 business days up to Monday 07/12 start on Tuesday 01/12.
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, BRT), BusinessDaysBack(now, 5))

	rs := SearchRanges(time.Date(2026, 12, 29, 0, 0, 0, 0, BRT), time.Date(2027, 1, 4, 0, 0, 0, 0, BRT))
	require.Len(t, rs, 2)
	assert.Equal(t, 2026, rs[0].Year)
	assert.Equal(t, "29/12", rs[0].FromDDMM())
	assert.Equal(t, "31/12", rs[0].ToDDMM())
	assert.Equal(t, "01/01", rs[1].FromDDMM())
	assert.Equal(t, "04/01", rs[1].ToDDMM())

	a, b, err := MonthBounds("2024-02")
	require.NoError(t, err)
	assert.Equal(t, 29, b.Day())
	assert.Equal(t, 1, a.Day())
}

func TestQueue_D10(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, BRT)
	months := []string{"2020-01", "2020-02", "2020-03"}
	states := map[string]MonthState{
		"2020-01": {Status: MonthDone},
		"2020-02": {Status: MonthPending, NextAttemptAt: now.Add(time.Hour)},
	}
	assert.Equal(t, []string{"2020-03"}, MonthsToSearch(months, states, now))
	assert.Equal(t, []string{"2020-02", "2020-03"}, MonthsToSearch(months, states, now.Add(2*time.Hour)))
	assert.False(t, BackfillDone(months, states))
	states["2020-02"] = MonthState{Status: MonthDone}
	states["2020-03"] = MonthState{Status: MonthDone}
	assert.True(t, BackfillDone(months, states))
	assert.Equal(t, now.Add(4*time.Hour), NextAttempt(3, now, 168))
	assert.Equal(t, now.Add(168*time.Hour), NextAttempt(20, now, 168))
}

func TestSummary(t *testing.T) {
	var s RunSummary
	assert.Equal(t, RunOK, s.Status())
	s.AddDecisions([]Decision{{Assuntos: []Assunto{{Tipo: TipoCapital}}}, {Flags: []string{FlagParseError}}})
	assert.Equal(t, 2, s.Decisions)
	assert.Equal(t, 1, s.ParseErrors)
	assert.Equal(t, 1, s.ByTipo[TipoCapital])
	s.Warn(WarnBlocked)
	assert.Equal(t, RunPartial, s.Status())
	assert.Contains(t, s.JSON(), `"warnings":["blocked"]`)
}
