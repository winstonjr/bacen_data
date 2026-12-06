package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Keys of the ft_settings table (spec §5.1).
const (
	SettingEnabled             = "enabled"
	SettingBatchSize           = "batch_size"
	SettingTickSec             = "tick_sec"
	SettingMinTextChars        = "min_text_chars"
	SettingPriorityDepartments = "priority_departments"
	SettingChangeCheckMinutes  = "change_check_minutes"
	SettingChangePageSize      = "change_page_size"
	SettingChangeMaxPages      = "change_max_pages"
	SettingRefreshDays         = "refresh_days"
	SettingRetryMaxHours       = "retry_max_hours"
)

// Settings are the runtime knobs of the full-text job.
type Settings struct {
	Enabled             bool
	BatchSize           int
	Tick                time.Duration
	MinTextChars        int
	PriorityDepartments []string
	ChangeCheckInterval time.Duration
	ChangePageSize      int
	ChangeMaxPages      int
	RefreshDays         int // 0 = blind refresh off
	RetryMaxHours       int
}

// DefaultSettings returns the spec defaults.
func DefaultSettings() Settings {
	return Settings{
		Enabled:             true,
		BatchSize:           50,
		Tick:                30 * time.Second,
		MinTextChars:        40,
		PriorityDepartments: []string{"DEORF", "SECRE", "DELIQ", "DERAD", "DEPAD"},
		ChangeCheckInterval: 60 * time.Minute,
		ChangePageSize:      50,
		ChangeMaxPages:      20,
		RefreshDays:         0,
		RetryMaxHours:       168,
	}
}

// DefaultSettingsMap is what gets seeded into an empty ft_settings table.
func DefaultSettingsMap() map[string]string {
	d := DefaultSettings()
	return map[string]string{
		SettingEnabled:             "1",
		SettingBatchSize:           strconv.Itoa(d.BatchSize),
		SettingTickSec:             strconv.Itoa(int(d.Tick / time.Second)),
		SettingMinTextChars:        strconv.Itoa(d.MinTextChars),
		SettingPriorityDepartments: strings.Join(d.PriorityDepartments, ","),
		SettingChangeCheckMinutes:  strconv.Itoa(int(d.ChangeCheckInterval / time.Minute)),
		SettingChangePageSize:      strconv.Itoa(d.ChangePageSize),
		SettingChangeMaxPages:      strconv.Itoa(d.ChangeMaxPages),
		SettingRefreshDays:         strconv.Itoa(d.RefreshDays),
		SettingRetryMaxHours:       strconv.Itoa(d.RetryMaxHours),
	}
}

// ParseSettings overlays stored key/values on the defaults. Unknown keys are
// ignored; malformed or out-of-range values keep the default and are reported
// (the first one) in the error.
func ParseSettings(kv map[string]string) (Settings, error) {
	s := DefaultSettings()
	var firstErr error
	fail := func(k, v string) {
		if firstErr == nil {
			firstErr = fmt.Errorf("invalid setting %s=%q", k, v)
		}
	}
	intIn := func(k string, lo int, dst *int) {
		v, ok := kv[k]
		if !ok {
			return
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < lo {
			fail(k, v)
			return
		}
		*dst = n
	}

	if v, ok := kv[SettingEnabled]; ok {
		switch strings.TrimSpace(v) {
		case "1", "true":
			s.Enabled = true
		case "0", "false":
			s.Enabled = false
		default:
			fail(SettingEnabled, v)
		}
	}
	intIn(SettingBatchSize, 1, &s.BatchSize)
	tick := int(s.Tick / time.Second)
	intIn(SettingTickSec, 1, &tick)
	s.Tick = time.Duration(tick) * time.Second
	intIn(SettingMinTextChars, 0, &s.MinTextChars)
	if v, ok := kv[SettingPriorityDepartments]; ok {
		s.PriorityDepartments = splitDepartments(v)
	}
	mins := int(s.ChangeCheckInterval / time.Minute)
	intIn(SettingChangeCheckMinutes, 1, &mins)
	s.ChangeCheckInterval = time.Duration(mins) * time.Minute
	intIn(SettingChangePageSize, MatchRun, &s.ChangePageSize)
	intIn(SettingChangeMaxPages, 1, &s.ChangeMaxPages)
	intIn(SettingRefreshDays, 0, &s.RefreshDays)
	intIn(SettingRetryMaxHours, 1, &s.RetryMaxHours)
	return s, firstErr
}

func splitDepartments(v string) []string {
	var out []string
	for _, d := range strings.Split(v, ",") {
		if d = strings.ToUpper(strings.TrimSpace(d)); d != "" {
			out = append(out, d)
		}
	}
	return out
}

// PrioritySet returns the priority departments as a set.
func (s Settings) PrioritySet() map[string]bool {
	m := make(map[string]bool, len(s.PriorityDepartments))
	for _, d := range s.PriorityDepartments {
		m[d] = true
	}
	return m
}

// ChangeCheckDue reports whether the change check should run now (S22e).
// A zero lastChecked means it never ran.
func (s Settings) ChangeCheckDue(lastChecked, now time.Time) bool {
	return lastChecked.IsZero() || !now.Before(lastChecked.Add(s.ChangeCheckInterval))
}
