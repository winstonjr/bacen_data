package domain

import (
	"fmt"
	"strconv"
	"time"
)

// Setting keys stored in the `settings` table.
const (
	SettingPollIntervalSec      = "poll_interval_sec"
	SettingRateLimitPerSec      = "rate_limit_per_sec"
	SettingHTTPTimeoutSec       = "http_timeout_sec"
	SettingMaxRetries           = "max_retries"
	SettingDiscoveryIntervalSec = "discovery_interval_sec"
)

// Settings are the runtime knobs of the sync job (spec §4.1).
type Settings struct {
	PollInterval      time.Duration
	RateLimitPerSec   float64
	HTTPTimeout       time.Duration
	MaxRetries        int
	DiscoveryInterval time.Duration
}

// DefaultSettings returns the spec defaults.
func DefaultSettings() Settings {
	return Settings{
		PollInterval:      900 * time.Second,
		RateLimitPerSec:   1,
		HTTPTimeout:       30 * time.Second,
		MaxRetries:        3,
		DiscoveryInterval: 86400 * time.Second,
	}
}

// DefaultSettingsMap is what gets seeded into an empty `settings` table.
func DefaultSettingsMap() map[string]string {
	return map[string]string{
		SettingPollIntervalSec:      "900",
		SettingRateLimitPerSec:      "1",
		SettingHTTPTimeoutSec:       "30",
		SettingMaxRetries:           "3",
		SettingDiscoveryIntervalSec: "86400",
	}
}

// ParseSettings overlays stored key/values on the defaults. Unknown keys are
// ignored; malformed or out-of-range values are reported and the default kept.
func ParseSettings(kv map[string]string) (Settings, error) {
	s := DefaultSettings()
	var firstErr error
	fail := func(k, v string) {
		if firstErr == nil {
			firstErr = fmt.Errorf("invalid setting %s=%q", k, v)
		}
	}
	secs := func(k string, dst *time.Duration) {
		if v, ok := kv[k]; ok {
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				fail(k, v)
				return
			}
			*dst = time.Duration(n) * time.Second
		}
	}
	secs(SettingPollIntervalSec, &s.PollInterval)
	secs(SettingHTTPTimeoutSec, &s.HTTPTimeout)
	secs(SettingDiscoveryIntervalSec, &s.DiscoveryInterval)
	if v, ok := kv[SettingRateLimitPerSec]; ok {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f <= 0 {
			fail(SettingRateLimitPerSec, v)
		} else {
			s.RateLimitPerSec = f
		}
	}
	if v, ok := kv[SettingMaxRetries]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			fail(SettingMaxRetries, v)
		} else {
			s.MaxRetries = n
		}
	}
	return s, firstErr
}

// EffectivePollInterval applies the per-feed override (S06).
func (s Settings) EffectivePollInterval(f Feed) time.Duration {
	if f.PollInterval > 0 {
		return f.PollInterval
	}
	return s.PollInterval
}

// PollDue reports whether a feed should be polled now.
func (s Settings) PollDue(f Feed, lastPolled, now time.Time) bool {
	if lastPolled.IsZero() {
		return true
	}
	return !now.Before(lastPolled.Add(s.EffectivePollInterval(f)))
}
