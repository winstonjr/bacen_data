// Package domain holds the pure rules of bacen_dou: settings, the calendar of
// months and business days, the parser of BCB decisions on DOU Seção 3 pages
// and what is due (spec docs/specs/bacen_dou.md).
package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Keys of the dou_settings table (spec §4.4).
const (
	SettingEnabled       = "enabled"
	SettingFromMonth     = "from_month"
	SettingCheckDays     = "check_days"
	SettingGapSeconds    = "gap_seconds"
	SettingBatchPages    = "batch_pages"
	SettingRetryMaxHours = "retry_max_hours"
	SettingParserVersion = "parser_version"
	SettingTickSeconds   = "tick_seconds"
	SettingCheckHours    = "check_hours"
	SettingBlockCooldown = "block_cooldown_minutes"
)

// Settings are the runtime knobs of the DOU job.
type Settings struct {
	Enabled       bool
	FromMonth     string // yyyy-mm, first month collected (decision D-D2: 2020-01)
	CheckDays     int    // business days re-searched by the daily check
	Gap           time.Duration
	BatchPages    int // pages fetched per tick
	RetryMaxHours int
	ParserVersion int
	Tick          time.Duration
	CheckEvery    time.Duration // time between two daily checks once the backfill is done
	BlockCooldown time.Duration // pause of the whole job after a firewall answer
}

// DefaultSettings returns the spec defaults.
func DefaultSettings() Settings {
	return Settings{Enabled: true, FromMonth: "2020-01", CheckDays: 5, Gap: 5 * time.Second, BatchPages: 100,
		RetryMaxHours: 168, ParserVersion: ParserVersion, Tick: 60 * time.Second, CheckEvery: 12 * time.Hour,
		BlockCooldown: 15 * time.Minute}
}

// DefaultSettingsMap is what gets seeded into dou_settings (missing keys only).
func DefaultSettingsMap() map[string]string {
	d := DefaultSettings()
	return map[string]string{
		SettingEnabled: "1", SettingFromMonth: d.FromMonth, SettingCheckDays: strconv.Itoa(d.CheckDays),
		SettingGapSeconds: strconv.Itoa(int(d.Gap / time.Second)), SettingBatchPages: strconv.Itoa(d.BatchPages),
		SettingRetryMaxHours: strconv.Itoa(d.RetryMaxHours), SettingParserVersion: strconv.Itoa(d.ParserVersion),
		SettingTickSeconds:   strconv.Itoa(int(d.Tick / time.Second)),
		SettingCheckHours:    strconv.Itoa(int(d.CheckEvery / time.Hour)),
		SettingBlockCooldown: strconv.Itoa(int(d.BlockCooldown / time.Minute)),
	}
}

// ParseSettings overlays stored values on the defaults; invalid values keep the
// default and the first one is reported.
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
	if v, ok := kv[SettingFromMonth]; ok {
		if _, err := time.Parse("2006-01", strings.TrimSpace(v)); err == nil {
			s.FromMonth = strings.TrimSpace(v)
		} else {
			fail(SettingFromMonth, v)
		}
	}
	intIn(SettingCheckDays, 1, &s.CheckDays)
	gap := int(s.Gap / time.Second)
	intIn(SettingGapSeconds, 1, &gap)
	s.Gap = time.Duration(gap) * time.Second
	intIn(SettingBatchPages, 1, &s.BatchPages)
	intIn(SettingRetryMaxHours, 1, &s.RetryMaxHours)
	intIn(SettingParserVersion, 1, &s.ParserVersion)
	tick := int(s.Tick / time.Second)
	intIn(SettingTickSeconds, 1, &tick)
	s.Tick = time.Duration(tick) * time.Second
	hours := int(s.CheckEvery / time.Hour)
	intIn(SettingCheckHours, 1, &hours)
	s.CheckEvery = time.Duration(hours) * time.Hour
	cool := int(s.BlockCooldown / time.Minute)
	intIn(SettingBlockCooldown, 1, &cool)
	s.BlockCooldown = time.Duration(cool) * time.Minute
	return s, firstErr
}

// EffectiveParserVersion is the code's version or a higher operator setting
// that forces a re-parse of stored pages (D8).
func (s Settings) EffectiveParserVersion() int { return max(ParserVersion, s.ParserVersion) }
