package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Keys of the cad_settings table (spec §5.1).
const (
	SettingEnabled       = "enabled"
	SettingCheckMinutes  = "check_minutes"
	SettingTickSeconds   = "tick_seconds"
	SettingBatchSize     = "batch_size"
	SettingIFDataFrom    = "ifdata_from"
	SettingIFDataRecheck = "ifdata_recheck"
	SettingParserVersion = "parser_version"
	SettingRetryMaxHours = "retry_max_hours"
	SettingCTWayback     = "ct_wayback_backfill"
)

// Settings are the runtime knobs of the cadastro job.
type Settings struct {
	Enabled       bool
	CheckInterval time.Duration
	Tick          time.Duration
	BatchSize     int
	IFDataFrom    string // first IF.data quarter, YYYYMM
	IFDataRecheck int    // how many of the latest done quarters are re-read each check
	ParserVersion int
	RetryMaxHours int
	CTWayback     bool // seed Crédito do Trabalhador history from the Wayback Machine (T11, T15)
}

// DefaultSettings returns the spec defaults.
func DefaultSettings() Settings {
	return Settings{
		Enabled:       true,
		CheckInterval: 24 * time.Hour,
		Tick:          60 * time.Second,
		BatchSize:     200,
		IFDataFrom:    "200003",
		IFDataRecheck: 2,
		ParserVersion: 1,
		RetryMaxHours: 168,
		CTWayback:     true,
	}
}

// DefaultSettingsMap is what gets seeded into an empty cad_settings table.
func DefaultSettingsMap() map[string]string {
	d := DefaultSettings()
	return map[string]string{
		SettingEnabled:       "1",
		SettingCheckMinutes:  strconv.Itoa(int(d.CheckInterval / time.Minute)),
		SettingTickSeconds:   strconv.Itoa(int(d.Tick / time.Second)),
		SettingBatchSize:     strconv.Itoa(d.BatchSize),
		SettingIFDataFrom:    d.IFDataFrom,
		SettingIFDataRecheck: strconv.Itoa(d.IFDataRecheck),
		SettingParserVersion: strconv.Itoa(d.ParserVersion),
		SettingRetryMaxHours: strconv.Itoa(d.RetryMaxHours),
		SettingCTWayback:     "1",
	}
}

// ParseSettings overlays stored key/values on the defaults. Unknown keys are
// ignored; malformed or out-of-range values keep the default and the first one
// is reported in the error.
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
	boolean := func(k string, dst *bool) {
		v, ok := kv[k]
		if !ok {
			return
		}
		switch strings.TrimSpace(v) {
		case "1", "true":
			*dst = true
		case "0", "false":
			*dst = false
		default:
			fail(k, v)
		}
	}
	boolean(SettingEnabled, &s.Enabled)
	boolean(SettingCTWayback, &s.CTWayback)
	mins := int(s.CheckInterval / time.Minute)
	intIn(SettingCheckMinutes, 1, &mins)
	s.CheckInterval = time.Duration(mins) * time.Minute
	secs := int(s.Tick / time.Second)
	intIn(SettingTickSeconds, 1, &secs)
	s.Tick = time.Duration(secs) * time.Second
	intIn(SettingBatchSize, 1, &s.BatchSize)
	if v, ok := kv[SettingIFDataFrom]; ok {
		if q := strings.TrimSpace(v); IsQuarter(q) {
			s.IFDataFrom = q
		} else {
			fail(SettingIFDataFrom, v)
		}
	}
	intIn(SettingIFDataRecheck, 0, &s.IFDataRecheck)
	intIn(SettingParserVersion, 1, &s.ParserVersion)
	intIn(SettingRetryMaxHours, 1, &s.RetryMaxHours)
	return s, firstErr
}

// CheckDue reports whether a check should run: it never finished, or the
// interval has elapsed since the last finished one.
func (s Settings) CheckDue(lastFinished, now time.Time) bool {
	return lastFinished.IsZero() || !now.Before(lastFinished.Add(s.CheckInterval))
}
