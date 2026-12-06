package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var now = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func listItem() ListItem {
	return ListItem{Name: "202610SOCIEDADES.zip", Size: 127182, Period: "202610",
		PublishedAt: time.Date(2026, 11, 6, 14, 1, 3, 0, time.UTC)}
}

func TestUnicadDue(t *testing.T) {
	it := listItem()
	stored := State{Status: StatusDone, PublishedAt: it.PublishedAt, Size: it.Size, ParserVersion: 1}
	cases := []struct {
		name   string
		st     *State
		pv     int
		reason Reason
		due    bool
	}{
		{"K03 never stored", nil, 1, ReasonNew, true},
		{"K04 unchanged", &stored, 1, "", false},
		{"K05/K06 republished date", ptr(with(stored, func(s *State) { s.PublishedAt = s.PublishedAt.Add(time.Hour) })), 1, ReasonChanged, true},
		{"size changed", ptr(with(stored, func(s *State) { s.Size++ })), 1, ReasonChanged, true},
		{"K24 error backing off", ptr(with(stored, func(s *State) { s.Status = StatusError; s.NextAttemptAt = now.Add(time.Hour) })), 1, "", false},
		{"error after backoff", ptr(with(stored, func(s *State) { s.Status = StatusError; s.NextAttemptAt = now })), 1, ReasonRetry, true},
		{"changed while backing off waits", ptr(with(stored, func(s *State) { s.Status = StatusError; s.NextAttemptAt = now.Add(time.Hour); s.Size = 1 })), 1, "", false},
		{"K24 never downloaded, backing off", &State{Status: StatusError, Attempts: 1, NextAttemptAt: now.Add(time.Hour)}, 1, "", false},
		{"never downloaded, backoff elapsed", &State{Status: StatusError, Attempts: 1, NextAttemptAt: now}, 1, ReasonRetry, true},
		{"K15 parse_error same parser", ptr(with(stored, func(s *State) { s.Status = StatusParseError })), 1, "", false},
		{"K16 parse_error older parser", ptr(with(stored, func(s *State) { s.Status = StatusParseError })), 2, ReasonReparse, true},
		{"done is not re-parsed", &stored, 2, "", false},
	}
	for _, c := range cases {
		item, due := UnicadDue(SourceUnicadSociedades, it, c.st, c.pv, now)
		assert.Equal(t, c.due, due, c.name)
		if due {
			assert.Equal(t, c.reason, item.Reason, c.name)
			assert.Equal(t, "202610", item.Period, c.name)
			require.NotNil(t, item.File, c.name)
			assert.Equal(t, it.Name, item.File.Name)
		}
	}
}

func with(s State, f func(*State)) State { f(&s); return s }
func ptr(s State) *State                 { return &s }

func TestIFDataDue_K17_K18_K19(t *testing.T) {
	quarters := QuartersBetween("202503", now) // 202503..202612
	states := map[string]State{
		"202503": {Status: StatusDone}, "202506": {Status: StatusDone}, "202509": {Status: StatusDone},
		"202512": {Status: StatusDone}, "202603": {Status: StatusDone}, "202606": {Status: StatusDone},
		"202609": {Status: StatusEmpty},
		"202612": {Status: StatusError, NextAttemptAt: now.Add(time.Hour)},
	}
	got := map[string]Reason{}
	for _, it := range IFDataDue(quarters, states, 2, now) {
		assert.Equal(t, SourceIFData, it.Source)
		got[it.Period] = it.Reason
	}
	assert.Equal(t, map[string]Reason{"202603": ReasonRecheck, "202606": ReasonRecheck, "202609": ReasonRetry}, got)

	all := IFDataDue(quarters, map[string]State{}, 2, now)
	assert.Len(t, all, 8)
	for _, it := range all {
		assert.Equal(t, ReasonNew, it.Reason)
	}
	assert.Len(t, IFDataDue(quarters, states, 10, now), 7, "recheck capped at the done quarters")
	assert.Len(t, IFDataDue(quarters, states, 0, now), 1)
}

func TestSortItems(t *testing.T) {
	items := []Item{
		{Source: SourceIFData, Period: "202503"},
		{Source: SourceUnicadBancos, Period: "202610"},
		{Source: SourceBaaS, Period: PeriodCurrent, Reason: ReasonSnapshot},
		{Source: SourceUnicadBancos, Period: "200709"},
		{Source: SourceIFData, Period: "202610"},
	}
	SortItems(items)
	var got []string
	for _, it := range items {
		got = append(got, it.Source+"/"+it.Period)
	}
	assert.Equal(t, []string{"olinda_baas/current", "ifdata_cadastro/202610", "unicad_bancos/202610", "ifdata_cadastro/202503", "unicad_bancos/200709"}, got)
}

func TestNextAttempt_K24(t *testing.T) {
	assert.Equal(t, now.Add(1*time.Hour), NextAttempt(1, now, 168))
	assert.Equal(t, now.Add(2*time.Hour), NextAttempt(2, now, 168))
	assert.Equal(t, now.Add(4*time.Hour), NextAttempt(3, now, 168), "3rd failure → 4 h")
	assert.Equal(t, now.Add(128*time.Hour), NextAttempt(8, now, 168))
	assert.Equal(t, now.Add(168*time.Hour), NextAttempt(9, now, 168))
	assert.Equal(t, now.Add(168*time.Hour), NextAttempt(100, now, 168))
	assert.Equal(t, now.Add(time.Hour), NextAttempt(0, now, 168))
}

func TestRunSummary(t *testing.T) {
	var s RunSummary
	assert.Equal(t, RunOK, s.RunStatus(), "nothing due")
	assert.JSONEq(t, `{"counts":{},"errors":[],"warnings":[]}`, s.JSON())
	s.Count(SourceIFData, "202606", StatusDone, "")
	s.Count(SourceIFData, "202609", StatusEmpty, "")
	assert.Equal(t, RunOK, s.RunStatus(), "K18 empty is not an error")
	s.Count(SourceUnicadSociedades, "200803", StatusParseError, "no spreadsheet")
	assert.Equal(t, RunPartial, s.RunStatus(), "K15")
	s.Warn(WarnInterrupted)
	s.Warn(WarnInterrupted)
	assert.Equal(t, []string{WarnInterrupted}, s.Warnings)
	assert.Equal(t, 3, s.Seen())
	assert.Len(t, s.Errors, 1)

	var f RunSummary
	f.Fail(SourceUnicadBancos, "list failed")
	assert.Equal(t, RunPartial, f.RunStatus(), "item failures never make a run error")

	var big RunSummary
	for i := 0; i < MaxSummaryErrors+5; i++ {
		big.Count(SourceIFData, "x", StatusError, "e")
	}
	assert.Len(t, big.Errors, MaxSummaryErrors)
	assert.Equal(t, 5, big.ErrorsTruncated)
}
